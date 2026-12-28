package envelope

import (
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"strings"
	"testing"

	jose "github.com/go-jose/go-jose/v4"
)

func TestCompactJWE(t *testing.T) {
	seed := make([]byte, 32)
	rand.Read(seed)
	token, err := Seal(seed, "vault", []byte("test data"))
	if err != nil {
		t.Fatal(err)
	}
	key, err := hkdf.Key(sha256.New, seed, nil, "vault", 32)
	if err != nil {
		t.Fatal(err)
	}
	obj, err := jose.ParseEncryptedCompact(token, []jose.KeyAlgorithm{jose.DIRECT}, []jose.ContentEncryption{jose.A256GCM})
	if err != nil {
		t.Fatal(err)
	}
	if data, err := obj.Decrypt(key); err != nil || string(data) != "test data" {
		t.Fatalf("JOSE decryption: %v", err)
	}
	if _, err := Open(seed, "other", token); err == nil {
		t.Fatal("different context accepted")
	}
	parts := strings.Split(token, ".")
	parts[3] = "A" + parts[3]
	if _, err := Open(seed, "vault", strings.Join(parts, ".")); err == nil {
		t.Fatal("changed ciphertext accepted")
	}
}
