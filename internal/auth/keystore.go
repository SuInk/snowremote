package auth

import "crypto/ed25519"

// keyStore persists a device's Ed25519 private key outside identity.json, so the key does not sit on
// disk as a plaintext file. platformKeyStore (keystore_darwin.go / keystore_other.go) returns the
// store to use for a resolved config dir, or nil when the key should stay in identity.json (an
// unsupported OS, iOS, or a non-default config dir such as the temp dirs tests use).
type keyStore interface {
	// load returns the stored private key, or (nil, nil) when nothing is stored yet.
	load() (ed25519.PrivateKey, error)
	// save stores the private key, replacing any value already there.
	save(ed25519.PrivateKey) error
}
