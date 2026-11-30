package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Unlock escrow: the computer keeps its login password, sealed with a key it doesn't keep; the phone
// keeps only that key. Unlocking sends the key (inside the end-to-end channel) and the computer
// opens the password, so the password itself crosses the network once, when it's saved. A lost phone
// holds no password, and the computer's file alone opens nothing. There is one entry per phone, each
// with its own key: forgetting one phone leaves the others working. Kept in unlock_escrow.json.

type escrowItem struct {
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
	UpdatedAt  int64  `json:"updated_at"`
}

// ErrNoEscrow means the computer has no password saved for that phone, or the key doesn't open it.
var ErrNoEscrow = errors.New("这台电脑上没有为这部手机保存的密码")

func (s *Store) escrowPath() string { return filepath.Join(s.dir, "unlock_escrow.json") }

func (s *Store) loadEscrowLocked() map[string]escrowItem {
	out := map[string]escrowItem{}
	if data, err := os.ReadFile(s.escrowPath()); err == nil {
		_ = json.Unmarshal(data, &out)
	}
	return out
}

func (s *Store) saveEscrowLocked(m map[string]escrowItem) error {
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.escrowPath(), raw, 0o600)
}

func (s *Store) escrowAAD(deviceID string) []byte {
	return []byte("anyremote-unlock-escrow-v1:" + s.identity.DeviceID + ":" + deviceID)
}

// EscrowUnlockPassword seals password for the phone with deviceID under a fresh random key, keeps the
// sealed password, and returns the key (base64) for the phone to keep.
func (s *Store) EscrowUnlockPassword(deviceID, password string) (string, error) {
	if deviceID == "" || password == "" {
		return "", errors.New("missing device or password")
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return "", err
	}
	gcm, err := escrowGCM(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sealed := gcm.Seal(nil, nonce, []byte(password), s.escrowAAD(deviceID))
	m := s.loadEscrowLocked()
	m[deviceID] = escrowItem{
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(sealed),
		UpdatedAt:  time.Now().Unix(),
	}
	if err := s.saveEscrowLocked(m); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(key), nil
}

// OpenEscrowedPassword opens the password kept for the phone with deviceID using the key it sent.
func (s *Store) OpenEscrowedPassword(deviceID, keyB64 string) (string, error) {
	key, err := base64.StdEncoding.DecodeString(keyB64)
	if err != nil || len(key) != 32 {
		return "", ErrNoEscrow
	}
	s.mu.Lock()
	item, ok := s.loadEscrowLocked()[deviceID]
	aad := s.escrowAAD(deviceID)
	s.mu.Unlock()
	if !ok {
		return "", ErrNoEscrow
	}
	nonce, err1 := base64.StdEncoding.DecodeString(item.Nonce)
	sealed, err2 := base64.StdEncoding.DecodeString(item.Ciphertext)
	gcm, err3 := escrowGCM(key)
	if err1 != nil || err2 != nil || err3 != nil || len(nonce) != gcm.NonceSize() {
		return "", ErrNoEscrow
	}
	plain, err := gcm.Open(nil, nonce, sealed, aad)
	if err != nil {
		return "", ErrNoEscrow
	}
	return string(plain), nil
}

// DropEscrowedPassword forgets the password kept for the phone with deviceID.
func (s *Store) DropEscrowedPassword(deviceID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.loadEscrowLocked()
	if _, ok := m[deviceID]; ok {
		delete(m, deviceID)
		_ = s.saveEscrowLocked(m)
	}
}

func escrowGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
