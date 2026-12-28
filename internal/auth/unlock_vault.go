package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hpke"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"

	"anyremote/internal/envelope"
)

type savedUnlockVaultItem struct {
	HostID     string `json:"host_id"`
	Hostname   string `json:"hostname,omitempty"`
	AutoUnlock bool   `json:"auto_unlock"`
	// Kind is "key" for an escrow key (the computer keeps the password, see unlock_escrow.go), ""
	// for a password kept here by an older version.
	Kind string `json:"kind,omitempty"`
	JWE  string `json:"jwe,omitempty"`
	// Legacy entries are read only. Saving or changing the preference upgrades them.
	Nonce      string `json:"nonce,omitempty"`
	Ciphertext string `json:"ciphertext,omitempty"`
	UpdatedAt  int64  `json:"updated_at"`
}

// SavedUnlockMeta summarizes a client-saved Mac unlock credential without exposing the password.
type SavedUnlockMeta struct {
	HostID     string
	Hostname   string
	AutoUnlock bool
	UpdatedAt  int64
}

func (s *Store) legacyVaultKey() [32]byte {
	seed := s.identity.PrivateKey.Seed()
	h := sha256.New()
	_, _ = h.Write([]byte("anyremote-client-unlock-vault-v1:"))
	_, _ = h.Write(seed)
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

func (s *Store) hostUnlockPrivateKey() (*ecdh.PrivateKey, error) {
	raw, err := envelope.Key(s.identity.PrivateKey.Seed(), "anyremote/host-unlock/hpke-x25519/v2")
	if err != nil {
		return nil, err
	}
	return ecdh.X25519().NewPrivateKey(raw)
}

// UnlockPublicKeyBase64 returns this host's persistent X25519 public key for E2EE unlock password delivery.
func (s *Store) UnlockPublicKeyBase64() string {
	priv, err := s.hostUnlockPrivateKey()
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes())
}

// UnlockEnvelope addresses the password to the host's persistent X25519
// key using RFC 9180 HPKE. It only travels inside hybrid TLS 1.3.
type UnlockEnvelope struct {
	Encapsulation string
	Ciphertext    string
}

const unlockInfo = "AnyRemote macOS unlock v3"

func EncryptUnlockPassword(hostUnlockPubB64, password string) (UnlockEnvelope, error) {
	if password == "" {
		return UnlockEnvelope{}, errors.New("empty unlock password")
	}
	x, err := base64.StdEncoding.DecodeString(hostUnlockPubB64)
	if err != nil {
		return UnlockEnvelope{}, err
	}
	pub, err := ecdh.X25519().NewPublicKey(x)
	if err != nil {
		return UnlockEnvelope{}, err
	}
	key, err := hpke.NewDHKEMPublicKey(pub)
	if err != nil {
		return UnlockEnvelope{}, err
	}
	enc, sender, err := hpke.NewSender(key, hpke.HKDFSHA256(), hpke.AES256GCM(), []byte(unlockInfo))
	if err != nil {
		return UnlockEnvelope{}, err
	}
	ct, err := sender.Seal(nil, []byte(password))
	if err != nil {
		return UnlockEnvelope{}, err
	}
	return UnlockEnvelope{Encapsulation: base64.StdEncoding.EncodeToString(enc), Ciphertext: base64.StdEncoding.EncodeToString(ct)}, nil
}

func (s *Store) DecryptUnlockPassword(env UnlockEnvelope) (string, error) {
	x, err := s.hostUnlockPrivateKey()
	if err != nil {
		return "", err
	}
	key, err := hpke.NewDHKEMPrivateKey(x)
	if err != nil {
		return "", err
	}
	enc, err := base64.StdEncoding.DecodeString(env.Encapsulation)
	if err != nil {
		return "", err
	}
	ct, err := base64.StdEncoding.DecodeString(env.Ciphertext)
	if err != nil {
		return "", err
	}
	recipient, err := hpke.NewRecipient(enc, key, hpke.HKDFSHA256(), hpke.AES256GCM(), []byte(unlockInfo))
	if err != nil {
		return "", err
	}
	plain, err := recipient.Open(nil, ct)
	if err != nil || len(plain) == 0 {
		return "", errors.New("failed to decrypt unlock password")
	}
	return string(plain), nil
}

// SaveUnlockCredential encrypts and persists the macOS account password for a remote host on the client.
// Only for a computer too old to keep the password itself; otherwise SaveUnlockKey.
func (s *Store) SaveUnlockCredential(hostID, hostname, password string, autoUnlock bool) error {
	return s.saveUnlockSecret(hostID, hostname, password, "", autoUnlock)
}

// SaveUnlockKey keeps the key that opens the password the computer keeps for this device.
func (s *Store) SaveUnlockKey(hostID, hostname, key string, autoUnlock bool) error {
	return s.saveUnlockSecret(hostID, hostname, key, "key", autoUnlock)
}

func (s *Store) saveUnlockSecret(hostID, hostname, password, kind string, autoUnlock bool) error {
	if hostID == "" {
		return errors.New("missing host_id")
	}
	if password == "" {
		return errors.New("password cannot be empty")
	}
	item := savedUnlockVaultItem{HostID: hostID, Hostname: hostname, AutoUnlock: autoUnlock, Kind: kind}
	if err := s.sealVaultItem(&item, password); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if hostname == "" {
		item.Hostname = s.vault[hostID].Hostname
	}
	return s.putVaultItemLocked(item)
}

// Bind each key to the destination, credential type and automatic-use policy.
func (it savedUnlockVaultItem) context() string {
	fields, _ := json.Marshal([]any{"anyremote/unlock-vault/v2", it.HostID, it.Kind, it.AutoUnlock})
	return string(fields)
}

func (s *Store) sealVaultItem(it *savedUnlockVaultItem, secret string) error {
	token, err := envelope.Seal(s.identity.PrivateKey.Seed(), it.context(), []byte(secret))
	if err != nil {
		return err
	}
	it.JWE, it.Nonce, it.Ciphertext = token, "", ""
	it.UpdatedAt = time.Now().Unix()
	return nil
}

func (s *Store) putVaultItemLocked(it savedUnlockVaultItem) error {
	prev, ok := s.vault[it.HostID]
	s.vault[it.HostID] = it
	if err := s.saveUnlockVaultLocked(); err != nil {
		if ok {
			s.vault[it.HostID] = prev
		} else {
			delete(s.vault, it.HostID)
		}
		return err
	}
	return nil
}

// GetUnlockCredential decrypts the saved password for hostID on the client.
func (s *Store) GetUnlockCredential(hostID string) (password string, autoUnlock bool, ok bool) {
	secret, isKey, auto, ok := s.GetUnlockSecret(hostID)
	if !ok || isKey {
		return "", false, false
	}
	return secret, auto, true
}

// GetUnlockSecret is what's saved for unlocking hostID: an escrow key (isKey), or an old-style password.
func (s *Store) GetUnlockSecret(hostID string) (secret string, isKey, autoUnlock, ok bool) {
	if hostID == "" {
		return "", false, false, false
	}
	s.mu.RLock()
	item, exists := s.vault[hostID]
	s.mu.RUnlock()
	if !exists {
		return "", false, false, false
	}

	plain, err := s.openVaultItem(hostID, item)
	if err != nil {
		return "", false, false, false
	}
	return string(plain), item.Kind == "key", item.AutoUnlock, true
}

func (s *Store) openVaultItem(hostID string, item savedUnlockVaultItem) ([]byte, error) {
	if item.HostID != hostID {
		return nil, errors.New("unexpected host")
	}
	if item.JWE != "" {
		return envelope.Open(s.identity.PrivateKey.Seed(), item.context(), item.JWE)
	}
	key := s.legacyVaultKey()
	return openLegacyCredential(key[:], item.Nonce, item.Ciphertext, []byte("anyremote-vault-host:"+hostID))
}

func openLegacyCredential(key []byte, nonceB64, ciphertext string, aad []byte) ([]byte, error) {
	nonce, err1 := base64.StdEncoding.DecodeString(nonceB64)
	sealed, err2 := base64.StdEncoding.DecodeString(ciphertext)
	block, err := aes.NewCipher(key)
	if err != nil || err1 != nil || err2 != nil {
		return nil, errors.New("invalid legacy credential")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(nonce) != gcm.NonceSize() {
		return nil, errors.New("invalid legacy nonce")
	}
	return gcm.Open(nil, nonce, sealed, aad)
}

// GetUnlockMeta checks whether a password is saved for hostID without decrypting it.
func (s *Store) GetUnlockMeta(hostID string) (autoUnlock bool, saved bool) {
	if hostID == "" {
		return false, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.vault[hostID]
	if !ok {
		return false, false
	}
	return item.AutoUnlock, true
}

// SetAutoUnlock updates the auto-unlock preference for an already-saved host credential.
func (s *Store) SetAutoUnlock(hostID string, autoUnlock bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.vault[hostID]
	if !ok {
		return errors.New("no saved password for host")
	}
	secret, err := s.openVaultItem(hostID, item)
	if err != nil {
		return err
	}
	item.AutoUnlock = autoUnlock
	if err = s.sealVaultItem(&item, string(secret)); err != nil {
		return err
	}
	return s.putVaultItemLocked(item)
}

// DeleteUnlockCredential removes a saved Mac unlock password from the client vault.
func (s *Store) DeleteUnlockCredential(hostID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.vault, hostID)
	return s.saveUnlockVaultLocked()
}

// ListSavedUnlockHosts returns metadata for all hosts with saved unlock passwords.
func (s *Store) ListSavedUnlockHosts() []SavedUnlockMeta {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]SavedUnlockMeta, 0, len(s.vault))
	for _, it := range s.vault {
		out = append(out, SavedUnlockMeta{
			HostID:     it.HostID,
			Hostname:   it.Hostname,
			AutoUnlock: it.AutoUnlock,
			UpdatedAt:  it.UpdatedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	return out
}

func (s *Store) loadUnlockVault() error {
	data, err := os.ReadFile(filepath.Join(s.dir, "unlock_vault.json"))
	if err != nil {
		return err
	}
	var list []savedUnlockVaultItem
	if err := json.Unmarshal(data, &list); err != nil {
		return err
	}
	for _, it := range list {
		if it.HostID != "" {
			s.vault[it.HostID] = it
		}
	}
	return nil
}

func (s *Store) saveUnlockVaultLocked() error {
	list := make([]savedUnlockVaultItem, 0, len(s.vault))
	for _, it := range s.vault {
		list = append(list, it)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].HostID < list[j].HostID
	})
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.dir, "unlock_vault.json"), raw, 0o600)
}
