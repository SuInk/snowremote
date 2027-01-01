package sshconn

import (
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"
)

// KeyVault is the phone's protected storage. Empty values delete a slot.
type KeyVault interface {
	ReadKey(slot string) string
	WriteKey(slot, value string) bool
}

func (s *Store) SetKeyVault(v KeyVault) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vault = v
}

var (
	ErrKeyRequired = errors.New("sshconn: private key required for this login")
	ErrKeyStorage  = errors.New("sshconn: private key storage unavailable")
)

// Use a fresh slot on replacement so an unsuccessful host save can be rolled back.
func (h Host) keySlot() string {
	b, _ := json.Marshal([]string{h.ID, h.Proto(), h.HostPort(), h.User, h.KeyRef})
	return fmt.Sprintf("ssh.private.%x", sha256.Sum256(b))
}

// Unlock before putting the key in the OS vault. Never retain the user's passphrase.
func unlockKey(text, passphrase string) (string, error) {
	if len(text) > 65536 {
		return "", ErrKeyBad
	}
	b := []byte(strings.TrimSpace(text) + "\n")
	raw, err := ssh.ParseRawPrivateKey(b)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		if passphrase == "" {
			return "", ErrKeyPassphrase
		}
		raw, err = ssh.ParseRawPrivateKeyWithPassphrase(b, []byte(passphrase))
		if err != nil {
			return "", ErrKeyPassphraseWrong
		}
	}
	if err != nil {
		return "", ErrKeyBad
	}
	block, err := ssh.MarshalPrivateKey(raw, "")
	if err != nil {
		return "", ErrKeyBad
	}
	return string(pem.EncodeToMemory(block)), nil
}

func (s *Store) privateSigner(h Host) (ssh.Signer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vault == nil || h.KeyRef == "" {
		return nil, ErrKeyRequired
	}
	for _, current := range s.hosts {
		if current.ID == h.ID && current.sameLogin(h) && current.KeyRef == h.KeyRef {
			text := s.vault.ReadKey(h.keySlot())
			if text == "" {
				return nil, ErrKeyRequired
			}
			return parseKey(text, "")
		}
	}
	return nil, ErrKeyRequired
}
