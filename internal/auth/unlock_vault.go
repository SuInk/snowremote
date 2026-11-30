package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/mlkem"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type savedUnlockVaultItem struct {
	HostID     string `json:"host_id"`
	Hostname   string `json:"hostname,omitempty"`
	AutoUnlock bool   `json:"auto_unlock"`
	// Kind is "key" for an escrow key (the computer keeps the password, see unlock_escrow.go), ""
	// for a password kept here by an older version.
	Kind       string `json:"kind,omitempty"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
	UpdatedAt  int64  `json:"updated_at"`
}

// SavedUnlockMeta summarizes a client-saved Mac unlock credential without exposing the password.
type SavedUnlockMeta struct {
	HostID     string
	Hostname   string
	AutoUnlock bool
	UpdatedAt  int64
}

func (s *Store) localVaultKey() [32]byte {
	seed := s.identity.PrivateKey.Seed()
	h := sha256.New()
	_, _ = h.Write([]byte("anyremote-client-unlock-vault-v1:"))
	_, _ = h.Write(seed)
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

func (s *Store) hostUnlockPrivateKey() (*ecdh.PrivateKey, error) {
	seed := s.identity.PrivateKey.Seed()
	h := sha256.New()
	_, _ = h.Write([]byte("anyremote-host-unlock-x25519-v1:"))
	_, _ = h.Write(seed)
	raw := h.Sum(nil)
	return ecdh.X25519().NewPrivateKey(raw)
}

// unlockPQKey is this host's persistent ML-KEM-768 key for unlock password delivery, derived from its
// identity like the X25519 one (so it needs no file of its own) and made once.
func (s *Store) unlockPQKey() (*mlkem.DecapsulationKey768, error) {
	s.unlockPQOnce.Do(func() {
		seed, err := hkdf.Key(sha256.New, s.identity.PrivateKey.Seed(), nil, "anyremote-host-unlock-mlkem768-v1", mlkem.SeedSize)
		if err != nil {
			s.unlockPQErr = err
			return
		}
		s.unlockPQ, s.unlockPQErr = mlkem.NewDecapsulationKey768(seed)
	})
	return s.unlockPQ, s.unlockPQErr
}

// UnlockPublicKeyBase64 returns this host's persistent X25519 public key for E2EE unlock password delivery.
func (s *Store) UnlockPublicKeyBase64() string {
	priv, err := s.hostUnlockPrivateKey()
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes())
}

// UnlockPQPublicKeyBase64 returns this host's persistent ML-KEM-768 encapsulation key, which a client
// mixes in next to the X25519 one when it seals an unlock password (see EncryptUnlockPassword).
func (s *Store) UnlockPQPublicKeyBase64() string {
	dk, err := s.unlockPQKey()
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(dk.EncapsulationKey().Bytes())
}

// UnlockEnvelope is a macOS login password sealed for one computer. PQCiphertext is empty when it was
// sealed with X25519 alone (a computer too old to offer an ML-KEM key).
type UnlockEnvelope struct {
	EphemeralPub string
	PQCiphertext string
	Nonce        string
	Ciphertext   string
}

const (
	unlockAADv1 = "anyremote-unlock-e2ee-aad-v1"
	unlockAADv2 = "anyremote-unlock-e2ee-aad-v2"
)

// EncryptUnlockPassword seals a macOS login password for a computer, so it never crosses WebSocket or
// WebRTC in the clear (and stays sealed inside the end-to-end channel too). With the computer's ML-KEM-768
// key it is a hybrid: an ephemeral X25519 agreement and an ML-KEM encapsulation, both mixed into the
// AES-256-GCM key, so a recorded envelope stays closed as long as either one holds. Without it (hostPQPubB64
// empty: an older computer), X25519 alone.
func EncryptUnlockPassword(hostUnlockPubB64, hostPQPubB64, password string) (UnlockEnvelope, error) {
	if password == "" {
		return UnlockEnvelope{}, errors.New("empty unlock password")
	}
	hostPubBytes, err := base64.StdEncoding.DecodeString(hostUnlockPubB64)
	if err != nil {
		return UnlockEnvelope{}, errors.New("invalid host unlock public key")
	}
	curve := ecdh.X25519()
	hostPub, err := curve.NewPublicKey(hostPubBytes)
	if err != nil {
		return UnlockEnvelope{}, errors.New("malformed host X25519 public key")
	}
	ephemPriv, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return UnlockEnvelope{}, err
	}
	shared, err := ephemPriv.ECDH(hostPub)
	if err != nil {
		return UnlockEnvelope{}, err
	}
	ephemPubBytes := ephemPriv.PublicKey().Bytes()

	var (
		aesKey   [32]byte
		aad      = unlockAADv1
		pqCipher []byte
	)
	if hostPQPubB64 != "" {
		raw, err := base64.StdEncoding.DecodeString(hostPQPubB64)
		if err != nil {
			return UnlockEnvelope{}, errors.New("invalid host ML-KEM key")
		}
		ek, err := mlkem.NewEncapsulationKey768(raw)
		if err != nil {
			return UnlockEnvelope{}, errors.New("malformed host ML-KEM key")
		}
		var pqShared []byte
		pqShared, pqCipher = ek.Encapsulate()
		aesKey = deriveUnlockTransportKeyPQ(shared, pqShared, ephemPubBytes, hostPubBytes, pqCipher)
		aad = unlockAADv2
	} else {
		aesKey = deriveUnlockTransportKey(shared, ephemPubBytes, hostPubBytes)
	}

	block, err := aes.NewCipher(aesKey[:])
	if err != nil {
		return UnlockEnvelope{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return UnlockEnvelope{}, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return UnlockEnvelope{}, err
	}
	sealed := gcm.Seal(nil, nonce, []byte(password), []byte(aad))
	env := UnlockEnvelope{
		EphemeralPub: base64.StdEncoding.EncodeToString(ephemPubBytes),
		Nonce:        base64.StdEncoding.EncodeToString(nonce),
		Ciphertext:   base64.StdEncoding.EncodeToString(sealed),
	}
	if pqCipher != nil {
		env.PQCiphertext = base64.StdEncoding.EncodeToString(pqCipher)
	}
	return env, nil
}

// DecryptUnlockPassword opens an unlock password an authenticated client sealed for this computer.
func (s *Store) DecryptUnlockPassword(env UnlockEnvelope) (string, error) {
	priv, err := s.hostUnlockPrivateKey()
	if err != nil {
		return "", err
	}
	ephemPubBytes, err := base64.StdEncoding.DecodeString(env.EphemeralPub)
	if err != nil {
		return "", errors.New("invalid ephemeral public key")
	}
	ephemPub, err := ecdh.X25519().NewPublicKey(ephemPubBytes)
	if err != nil {
		return "", errors.New("malformed ephemeral X25519 key")
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil {
		return "", errors.New("invalid unlock nonce")
	}
	sealed, err := base64.StdEncoding.DecodeString(env.Ciphertext)
	if err != nil {
		return "", errors.New("invalid unlock ciphertext")
	}

	shared, err := priv.ECDH(ephemPub)
	if err != nil {
		return "", errors.New("ECDH key agreement failed")
	}
	var (
		aesKey [32]byte
		aad    = unlockAADv1
	)
	if env.PQCiphertext != "" {
		pqCipher, err := base64.StdEncoding.DecodeString(env.PQCiphertext)
		if err != nil {
			return "", errors.New("invalid ML-KEM ciphertext")
		}
		dk, err := s.unlockPQKey()
		if err != nil {
			return "", err
		}
		pqShared, err := dk.Decapsulate(pqCipher)
		if err != nil {
			return "", errors.New("invalid ML-KEM ciphertext")
		}
		aesKey = deriveUnlockTransportKeyPQ(shared, pqShared, ephemPubBytes, priv.PublicKey().Bytes(), pqCipher)
		aad = unlockAADv2
	} else {
		aesKey = deriveUnlockTransportKey(shared, ephemPubBytes, priv.PublicKey().Bytes())
	}
	block, err := aes.NewCipher(aesKey[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(nonce) != gcm.NonceSize() {
		return "", errors.New("invalid AES-GCM parameters")
	}
	plain, err := gcm.Open(nil, nonce, sealed, []byte(aad))
	if err != nil {
		return "", errors.New("failed to decrypt unlock password")
	}
	return string(plain), nil
}

func deriveUnlockTransportKey(shared, ephemPub, hostPub []byte) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte("anyremote-unlock-e2ee-v1:"))
	_, _ = h.Write(shared)
	_, _ = h.Write(ephemPub)
	_, _ = h.Write(hostPub)
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// deriveUnlockTransportKeyPQ is the hybrid key: both shared secrets, and everything that was exchanged
// (every field has a fixed length, so plain concatenation is unambiguous).
func deriveUnlockTransportKeyPQ(shared, pqShared, ephemPub, hostPub, pqCipher []byte) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte("anyremote-unlock-e2ee-v2:"))
	_, _ = h.Write(shared)
	_, _ = h.Write(pqShared)
	_, _ = h.Write(ephemPub)
	_, _ = h.Write(hostPub)
	_, _ = h.Write(pqCipher)
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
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
	key := s.localVaultKey()
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return err
	}
	aad := []byte("anyremote-vault-host:" + hostID)
	sealed := gcm.Seal(nil, nonce, []byte(password), aad)

	s.mu.Lock()
	defer s.mu.Unlock()
	if hostname == "" {
		if prev, ok := s.vault[hostID]; ok {
			hostname = prev.Hostname
		}
	}
	s.vault[hostID] = savedUnlockVaultItem{
		HostID:     hostID,
		Hostname:   hostname,
		AutoUnlock: autoUnlock,
		Kind:       kind,
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(sealed),
		UpdatedAt:  time.Now().Unix(),
	}
	return s.saveUnlockVaultLocked()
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

	nonce, err1 := base64.StdEncoding.DecodeString(item.Nonce)
	sealed, err2 := base64.StdEncoding.DecodeString(item.Ciphertext)
	if err1 != nil || err2 != nil {
		return "", false, false, false
	}
	key := s.localVaultKey()
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", false, false, false
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(nonce) != gcm.NonceSize() {
		return "", false, false, false
	}
	plain, err := gcm.Open(nil, nonce, sealed, []byte("anyremote-vault-host:"+hostID))
	if err != nil {
		return "", false, false, false
	}
	return string(plain), item.Kind == "key", item.AutoUnlock, true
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
	item.AutoUnlock = autoUnlock
	item.UpdatedAt = time.Now().Unix()
	s.vault[hostID] = item
	return s.saveUnlockVaultLocked()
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
