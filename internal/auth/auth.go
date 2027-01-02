package auth

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"anyremote/internal/devicechain"
	"anyremote/internal/devname"
)

// Identity represents a device's persistent Ed25519 cryptographic identity.
type Identity struct {
	DeviceID   string             `json:"device_id"`
	DeviceName string             `json:"device_name"`
	PublicKey  ed25519.PublicKey  `json:"public_key"`
	PrivateKey ed25519.PrivateKey `json:"private_key,omitempty"`
}

func (id Identity) PublicKeyBase64() string {
	return base64.StdEncoding.EncodeToString(id.PublicKey)
}

// TrustedPeer stores a paired client or host public key.
type TrustedPeer struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	PublicKey  string `json:"public_key"`
	PairedAt   int64  `json:"paired_at"`
	Platform   string `json:"platform,omitempty"`
	// Allowed: the person at this computer let it in when it asked, rather than its account or a code.
	Allowed bool `json:"allowed,omitempty"`
}

// Store manages local device identity, the one-time pairing code, trusted peers, and encrypted remote unlock credentials.
type Store struct {
	mu       sync.RWMutex
	dir      string
	identity Identity
	peers    map[string]TrustedPeer          // keyed by DeviceID
	vault    map[string]savedUnlockVaultItem // keyed by HostID

	// accountPeers are the other devices on this device's account (device ID -> public key), as the
	// gateway lists them. They are trusted like paired peers but never written to trusted_peers.json.
	accountPeers map[string]string
	groupHosts   map[string]string

	pqPins      map[string]bool   // see pq_pins.go; loaded on first use
	hostNames   map[string]string // display-only fallback for matching local pins
	pinnedNames map[string]string // authenticated hostnames by full pinned key
	hostKeys    map[string]string // whole keys of computers connected to, by ID (host_keys.go)

	// The account's device chain (account_chain.go), loaded on first use.
	chainLoaded bool
	chain       *devicechain.State
	chainRecs   []devicechain.Record
	askAfter    uint64          // devices listed after this record ask first (account_chain.go)
	access         *accountAccess  // who comes in through the account (account_access.go)
	lastAccessJSON []byte          // last persisted JSON of account_access.json
	keepsAccess    bool            // KeepAccess
	removed     map[string]bool // RemovedFromAccount

	// Pairing code state. A fixed code (from -pin or tests) never expires or rotates.
	pin         string // normalized: upper case, no separators
	pinFixed    bool
	pinExpires  time.Time
	pinFailures int
	lockedUntil time.Time
	now         func() time.Time
}

// Dir returns the directory backing this store (empty for in-memory stores).
func (s *Store) Dir() string {
	if s == nil {
		return ""
	}
	return s.dir
}

const (
	// PairingCodeLength is the number of symbols in a generated pairing code.
	PairingCodeLength = 8
	// PairingCodeTTL is how long a generated pairing code stays valid.
	PairingCodeTTL = 5 * time.Minute
	// PairingMaxFailures is how many wrong codes are accepted before pairing locks.
	PairingMaxFailures = 5
	// PairingLockout is how long pairing stays locked after too many wrong codes.
	PairingLockout = 30 * time.Second

	// pairingAlphabet has no 0/O, 1/I/L, so a code read aloud or off a screen is unambiguous.
	pairingAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
)

// ErrPairingLocked is returned while pairing is locked after too many wrong codes.
var ErrPairingLocked = errors.New("too many wrong pairing codes, try again shortly")

// NormalizePairingCode upper-cases a code and drops spaces, dashes and other separators,
// so "7kqx-m29f", "7KQX M29F" and "7KQXM29F" are the same code.
func NormalizePairingCode(code string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(code) {
		if (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// FormatPairingCode groups a code in fours for display: "7KQXM29F" → "7KQX-M29F".
func FormatPairingCode(code string) string {
	n := NormalizePairingCode(code)
	if len(n) <= 4 {
		return n
	}
	var parts []string
	for len(n) > 4 {
		parts = append(parts, n[:4])
		n = n[4:]
	}
	parts = append(parts, n)
	return strings.Join(parts, "-")
}

func DefaultConfigDir() string {
	var dir, legacy string
	if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
		dir = filepath.Join(cfg, "snowremote")
		legacy = filepath.Join(cfg, "anyremote")
	} else {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".snowremote")
		legacy = filepath.Join(home, ".anyremote")
	}
	migrateLegacyDir(dir, legacy)
	return dir
}

// migrateLegacyDir copies an existing pre-rename "anyremote" config directory into the new
// "snowremote" directory on first launch when the new directory does not exist yet, preserving
// device identity, trusted peers, account tokens, embedded Tailscale state, and WireGuard config.
func migrateLegacyDir(dst, src string) {
	if dst == "" || src == "" || dst == src {
		return
	}
	if _, err := os.Stat(dst); err == nil {
		return
	}
	info, err := os.Stat(src)
	if err != nil || !info.IsDir() {
		return
	}
	_ = copyDirRecursive(dst, src)
}

func copyDirRecursive(dst, src string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	for _, e := range entries {
		sPath := filepath.Join(src, e.Name())
		dPath := filepath.Join(dst, e.Name())
		if e.Type()&os.ModeSymlink != 0 {
			continue
		}
		if e.IsDir() {
			if err := copyDirRecursive(dPath, sPath); err != nil {
				return err
			}
			continue
		}
		fi, err := e.Info()
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(sPath)
		if err != nil {
			continue
		}
		perm := fi.Mode().Perm()
		if perm == 0 {
			perm = 0o600
		}
		_ = os.WriteFile(dPath, data, perm)
	}
	return nil
}

func LoadOrCreateStore(dir string, fixedPIN string) (*Store, error) {
	if dir == "" {
		dir = DefaultConfigDir()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}

	id, err := loadOrCreateIdentity(dir, platformKeyStore(dir))
	if err != nil {
		return nil, err
	}
	// identity.json has the name this device had when it was set up: for good, that may be the "Mac" a
	// network called it that day. A phone's is set by its app (SetDeviceName).
	if n := devname.Get(); n != "" {
		id.DeviceName = n
	}

	s := &Store{
		dir:      dir,
		identity: id,
		peers:    make(map[string]TrustedPeer),
		removed:  make(map[string]bool),
		vault:    make(map[string]savedUnlockVaultItem),
		now:      time.Now,
	}
	if fixed := NormalizePairingCode(fixedPIN); fixed != "" {
		s.pin = fixed
		s.pinFixed = true
	} else {
		s.rotateLocked()
	}
	// Codes are one-time and short-lived now; an old persisted PIN must not stay valid.
	_ = os.Remove(filepath.Join(dir, "pairing_pin.txt"))
	_ = s.loadPeers()
	_ = s.loadUnlockVault()
	return s, nil
}

// loadOrCreateIdentity loads this device's identity, creating one on first run. When ks is non-nil the
// private key lives there (the macOS keychain) and identity.json holds only public metadata; a key still
// found in identity.json from an older version is used from there until MoveKeyToKeychain.
func loadOrCreateIdentity(dir string, ks keyStore) (Identity, error) {
	idPath := filepath.Join(dir, "identity.json")

	data, err := os.ReadFile(idPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return Identity{}, err
		}
		return createIdentity(idPath, ks)
	}

	var id Identity
	if err := json.Unmarshal(data, &id); err != nil {
		return Identity{}, fmt.Errorf("corrupt identity.json: %w", err)
	}

	if len(id.PrivateKey) == ed25519.PrivateKeySize {
		// The key is in the file: this build keeps it there (ks == nil), or MoveKeyToKeychain hasn't
		// moved it yet.
		return id, nil
	}

	// No key in the file: it must come from the key store.
	if ks == nil {
		return Identity{}, errors.New("identity.json has no private key and no key store is available")
	}
	key, err := ks.load()
	if err != nil {
		return Identity{}, err
	}
	if len(key) != ed25519.PrivateKeySize {
		return Identity{}, errors.New("device private key is missing from the keychain")
	}
	id.PrivateKey = key
	if len(id.PublicKey) != ed25519.PublicKeySize {
		id.PublicKey = key.Public().(ed25519.PublicKey)
	}
	return id, nil
}

func createIdentity(idPath string, ks keyStore) (Identity, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return Identity{}, err
	}
	sum := sha256.Sum256(pub)
	host := devname.Get()
	if host == "" {
		host = "snowremote-device"
	}
	id := Identity{
		DeviceID:   hex.EncodeToString(sum[:8]),
		DeviceName: host,
		PublicKey:  pub,
		PrivateKey: priv,
	}
	// Prefer the key store; fall back to keeping the key in the file when the store is absent or fails,
	// so a brand-new device never loses its key.
	if ks != nil && storeKeyVerified(ks, priv) {
		if err := writeIdentityFile(idPath, id, false); err != nil {
			return Identity{}, err
		}
		return id, nil
	}
	if err := writeIdentityFile(idPath, id, true); err != nil {
		return Identity{}, err
	}
	return id, nil
}

// writeIdentityFile writes identity.json; with includeKey false the private key is left out, so it
// lives only in the key store.
func writeIdentityFile(idPath string, id Identity, includeKey bool) error {
	if !includeKey {
		id.PrivateKey = nil
	}
	raw, err := json.MarshalIndent(id, "", "  ")
	if err != nil {
		return err
	}
	// Whole or not at all: this file is who the device is.
	tmp := idPath + ".new"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, idPath)
}

// storeKeyVerified saves key to ks and reads it back to confirm it took, so the caller only drops the
// file copy once the key is safely in the store.
func storeKeyVerified(ks keyStore, key ed25519.PrivateKey) bool {
	if err := ks.save(key); err != nil {
		return false
	}
	got, err := ks.load()
	return err == nil && len(got) == len(key) && subtle.ConstantTimeCompare(got, key) == 1
}

// MoveKeyToKeychain moves a private key still kept in the default config dir's identity.json to the
// macOS keychain. Older versions can't read it there: the app calls this only once this version is known
// to run well, as an update that doesn't is put back to the one before (internal/uiapp/autoupdate.go).
func MoveKeyToKeychain() error {
	dir := DefaultConfigDir()
	ks := platformKeyStore(dir)
	if ks == nil {
		return nil
	}
	return moveKeyToStore(filepath.Join(dir, "identity.json"), ks)
}

// moveKeyToStore moves the key in idPath, if any, into ks, and only then takes it out of the file. On any
// failure the file keeps the key, so nothing is ever lost.
func moveKeyToStore(idPath string, ks keyStore) error {
	data, err := os.ReadFile(idPath)
	if err != nil {
		return err
	}
	var id Identity
	if err := json.Unmarshal(data, &id); err != nil {
		return fmt.Errorf("corrupt identity.json: %w", err)
	}
	if len(id.PrivateKey) != ed25519.PrivateKeySize {
		return nil // there already
	}
	if !storeKeyVerified(ks, id.PrivateKey) {
		return errors.New("the keychain did not take the device key")
	}
	return writeIdentityFile(idPath, id, false)
}

func (s *Store) Identity() Identity {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.identity
}

// SetDeviceName names this device to the hosts it connects to, for this run (a phone's hostname
// says little, so the app names it "iPhone").
func (s *Store) SetDeviceName(name string) {
	if name = strings.TrimSpace(name); name == "" {
		return
	}
	s.mu.Lock()
	s.identity.DeviceName = name
	s.mu.Unlock()
}

// PIN returns the current pairing code, formatted for display ("7KQX-M29F").
// An expired generated code is replaced first.
func (s *Store) PIN() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshLocked()
	if s.pinFixed {
		return s.pin
	}
	return FormatPairingCode(s.pin)
}

// PINExpiresAt reports when the current code stops being valid; zero for a fixed code.
func (s *Store) PINExpiresAt() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshLocked()
	if s.pinFixed {
		return time.Time{}
	}
	return s.pinExpires
}

// RotatePIN replaces the pairing code now (a fixed code stays) and returns it formatted.
func (s *Store) RotatePIN() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.pinFixed {
		s.rotateLocked()
	}
	s.pinFailures = 0
	if s.pinFixed {
		return s.pin
	}
	return FormatPairingCode(s.pin)
}

// CheckPairingCode reports whether code is the current pairing code, without pairing anything.
func (s *Store) CheckPairingCode(code string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshLocked()
	return s.matchLocked(code)
}

func (s *Store) refreshLocked() {
	if !s.pinFixed && !s.now().Before(s.pinExpires) {
		s.rotateLocked()
	}
}

func (s *Store) rotateLocked() {
	s.pin = generatePairingCode()
	s.pinExpires = s.now().Add(PairingCodeTTL)
	s.pinFailures = 0
}

func (s *Store) matchLocked(code string) bool {
	got := NormalizePairingCode(code)
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(s.pin)) == 1
}

// TrustedPeers lists the paired devices, latest pairing first (then by device ID), so a list drawn
// from it keeps its order from one call to the next: the peers live in a map, which has none. With them
// the devices that still come in though the account no longer lists them (account_access.go), or nothing
// would show them and they couldn't be removed.
func (s *Store) TrustedPeers() []TrustedPeer {
	s.mu.Lock()
	out := make([]TrustedPeer, 0, len(s.peers))
	for _, p := range s.peers {
		out = append(out, p)
	}
	if s.access != nil {
		for id, d := range s.access.Devices {
			_, paired := s.peers[id]
			if !paired && !s.isChainPeerLocked(id, d.Key) {
				out = append(out, TrustedPeer{DeviceID: id, DeviceName: d.Name, PublicKey: d.Key})
			}
		}
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].PairedAt != out[j].PairedAt {
			return out[i].PairedAt > out[j].PairedAt
		}
		return out[i].DeviceID < out[j].DeviceID
	})
	return out
}

// RemoveTrustedPeer stops letting a device in, however it came to be.
func (s *Store) RemoveTrustedPeer(deviceID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgetPeerLocked(deviceID)
	_ = s.savePeersLocked()
	if s.access != nil {
		delete(s.access.Devices, deviceID)
		s.saveAccessLocked()
	}
}

func (s *Store) forgetPeerLocked(deviceID string) {
	delete(s.peers, deviceID)
	// A phone that's no longer trusted no longer gets the password kept for it.
	if m := s.loadEscrowLocked(); len(m) > 0 {
		if _, ok := m[deviceID]; ok {
			delete(m, deviceID)
			_ = s.saveEscrowLocked(m)
		}
	}
}

func (s *Store) IsTrusted(deviceID, pubKeyB64 string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isAcceptedLocked(deviceID, pubKeyB64) {
		return true
	}
	if pub, ok := s.accountPeers[deviceID]; ok && pub == pubKeyB64 {
		return true
	}
	peer, ok := s.peers[deviceID]
	if !ok {
		return false
	}
	return peer.PublicKey == pubKeyB64
}

// IsPairedPeer reports whether a device was paired with this one itself (a code, or allowed at the
// screen), apart from the account.
func (s *Store) IsPairedPeer(deviceID, pubKeyB64 string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	peer, ok := s.peers[deviceID]
	return ok && peer.PublicKey == pubKeyB64
}

// SetAccountPeers replaces the devices trusted through this device's account (device ID -> base64
// public key). This device itself is never among them. nil clears them.
func (s *Store) SetAccountPeers(peers map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := make(map[string]string, len(peers))
	for id, pub := range peers {
		if id != "" && pub != "" && id != s.identity.DeviceID {
			m[id] = pub
		}
	}
	s.accountPeers = m
}

// IsAccountPeer reports whether a device is trusted through this device's account: let in
// here as one of its devices (account_access.go), or (the old gateway accounts) on the gateway's list.
func (s *Store) IsAccountPeer(deviceID, pubKeyB64 string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isAcceptedLocked(deviceID, pubKeyB64) {
		return true
	}
	pub, ok := s.accountPeers[deviceID]
	return ok && pub == pubKeyB64
}

// IsSelf reports whether a device ID or public key is this device's own identity.
func (s *Store) IsSelf(deviceID, pubKeyB64 string) bool {
	return deviceID == s.identity.DeviceID || pubKeyB64 == s.identity.PublicKeyBase64()
}

// AuthenticateVerifiedDevice requires the caller to have verified possession
// of the given device key and its fingerprint through mutual TLS.
// A pairing code proven with SCRAM must still be valid and unused here.
func (s *Store) AuthenticateVerifiedDevice(deviceID, deviceName, pubKeyB64, pin string) error {
	if s.IsTrusted(deviceID, pubKeyB64) {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.now().Before(s.lockedUntil) {
		return ErrPairingLocked
	}
	s.refreshLocked()
	if !s.matchLocked(pin) {
		return s.failLocked()
	}
	// A generated code pairs one device only.
	if !s.pinFixed {
		s.rotateLocked()
	}
	s.pinFailures = 0
	return s.trustLocked(deviceID, deviceName, pubKeyB64)
}

// TrustApproved trusts a device the person at this computer allowed (after mutual TLS).
func (s *Store) TrustApproved(deviceID, deviceName, pubKeyB64 string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.trustLocked(deviceID, deviceName, pubKeyB64)
}

// TrustAllowed is TrustApproved for a device the person at this computer let in when it asked, which
// IsAllowedPeer then knows.
func (s *Store) TrustAllowed(deviceID, deviceName, pubKeyB64 string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.trustLocked(deviceID, deviceName, pubKeyB64); err != nil {
		return err
	}
	p := s.peers[deviceID]
	p.Allowed = true
	s.peers[deviceID] = p
	delete(s.removed, deviceID)
	if s.access != nil && s.isChainPeerLocked(deviceID, pubKeyB64) {
		s.access.Devices[deviceID] = accountDevice{Name: deviceName, Key: pubKeyB64}
		delete(s.access.Removed, deviceID)
		s.saveAccessLocked()
	}
	return s.savePeersLocked()
}

// IsAllowedPeer reports whether a device was let in by the person at this computer (TrustAllowed).
func (s *Store) IsAllowedPeer(deviceID, pubKeyB64 string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	peer, ok := s.peers[deviceID]
	return ok && peer.Allowed && peer.PublicKey == pubKeyB64
}

func (s *Store) trustLocked(deviceID, deviceName, pubKeyB64 string) error {
	was := s.peers[deviceID]
	s.peers[deviceID] = TrustedPeer{
		Allowed:    was.Allowed && was.PublicKey == pubKeyB64,
		DeviceID:   deviceID,
		DeviceName: deviceName,
		PublicKey:  pubKeyB64,
		PairedAt:   time.Now().Unix(),
		Platform:   was.Platform,
	}
	return s.savePeersLocked()
}

// SetPeerPlatform records the reported OS/platform (e.g. darwin, linux, windows, ios, android)
// on an already-trusted peer so desktop UIs don't misclassify paired computers as phones.
func (s *Store) SetPeerPlatform(deviceID, platform string) {
	platform = strings.ToLower(strings.TrimSpace(platform))
	if deviceID == "" || platform == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.peers[deviceID]
	if !ok || p.Platform == platform {
		return
	}
	p.Platform = platform
	s.peers[deviceID] = p
	_ = s.savePeersLocked()
}

// PairingLocked reports whether too many wrong codes locked pairing for now.
func (s *Store) PairingLocked() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now().Before(s.lockedUntil)
}

// failLocked counts one wrong pairing code and locks pairing after PairingMaxFailures of them.
func (s *Store) failLocked() error {
	s.pinFailures++
	if s.pinFailures >= PairingMaxFailures {
		s.lockedUntil = s.now().Add(PairingLockout)
		if !s.pinFixed {
			s.rotateLocked()
		}
		s.pinFailures = 0
		return ErrPairingLocked
	}
	return errors.New("untrusted device: invalid pairing PIN")
}

// CurrentPairingCode returns the normalized SCRAM password, or empty while locked.
func (s *Store) CurrentPairingCode() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.now().Before(s.lockedUntil) {
		return ""
	}
	s.refreshLocked()
	return s.pin
}

// NotePairingFailure counts a rejected SCRAM proof toward the pairing lockout.
func (s *Store) NotePairingFailure() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.now().Before(s.lockedUntil) {
		return ErrPairingLocked
	}
	return s.failLocked()
}

func (s *Store) loadPeers() error {
	data, err := os.ReadFile(filepath.Join(s.dir, "trusted_peers.json"))
	if err != nil {
		return err
	}
	var list []TrustedPeer
	if err := json.Unmarshal(data, &list); err != nil {
		return err
	}
	for _, p := range list {
		s.peers[p.DeviceID] = p
	}
	return nil
}

func (s *Store) savePeersLocked() error {
	list := make([]TrustedPeer, 0, len(s.peers))
	for _, p := range s.peers {
		list = append(list, p)
	}
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.dir, "trusted_peers.json"), raw, 0o600)
}

func generatePairingCode() string {
	var b strings.Builder
	max := big.NewInt(int64(len(pairingAlphabet)))
	for i := 0; i < PairingCodeLength; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			panic("crypto/rand unavailable: " + err.Error())
		}
		b.WriteByte(pairingAlphabet[n.Int64()])
	}
	return b.String()
}
