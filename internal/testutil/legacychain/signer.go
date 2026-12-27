// Package legacychain builds historical account fixtures for tests only.
package legacychain

import (
	"anyremote/internal/devicechain"
	"crypto/ed25519"
	"crypto/rand"
)

// Signer represents a previously issued key, without generating a recovery code.
func Signer() *devicechain.Signer {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	s, err := devicechain.DeviceSigner(key)
	if err != nil {
		panic(err)
	}
	s.ID = devicechain.SignerRecovery
	return s
}
