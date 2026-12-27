// Package envelope is the shared compact JWE profile for opaque local
// credentials and account tickets. It never negotiates algorithms from input.
package envelope

import (
	"crypto/hkdf"
	"crypto/sha256"
	"errors"

	jose "github.com/go-jose/go-jose/v4"
)

// Different uses of a device or service seed require independent keys.
func Key(seed []byte, context string) ([]byte, error) {
	if len(seed) != 32 || context == "" {
		return nil, errors.New("missing key material or context")
	}
	return hkdf.Key(sha256.New, seed, nil, context, 32)
}

func Seal(seed []byte, context string, plain []byte) (string, error) {
	key, err := Key(seed, context)
	if err != nil {
		return "", err
	}
	enc, err := jose.NewEncrypter(jose.A256GCM, jose.Recipient{Algorithm: jose.DIRECT, Key: key}, nil)
	if err != nil {
		return "", err
	}
	msg, err := enc.Encrypt(plain)
	if err != nil {
		return "", err
	}
	return msg.CompactSerialize()
}

func Open(seed []byte, context, token string) ([]byte, error) {
	key, err := Key(seed, context)
	if err != nil {
		return nil, err
	}
	msg, err := jose.ParseEncryptedCompact(token, []jose.KeyAlgorithm{jose.DIRECT}, []jose.ContentEncryption{jose.A256GCM})
	if err != nil {
		return nil, err
	}
	if _, ok := msg.Header.ExtraHeaders["zip"]; ok {
		return nil, errors.New("unexpected compressed JWE")
	}
	return msg.Decrypt(key)
}
