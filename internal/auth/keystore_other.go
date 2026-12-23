//go:build !darwin || ios

package auth

// platformKeyStore has no secure key store off macOS (and on iOS, which cannot exec): the device key
// stays in identity.json, as it always has.
func platformKeyStore(dir string) keyStore { return nil }
