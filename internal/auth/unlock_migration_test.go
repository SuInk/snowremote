package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
)

func TestUnlockMigration(t *testing.T) {
	dir := t.TempDir()
	load := func() *Store {
		s, err := LoadOrCreateStore(dir, "")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := load()
	fixture := func(key, aad []byte) (string, string) {
		block, err := aes.NewCipher(key)
		if err != nil {
			t.Fatal(err)
		}
		g, err := cipher.NewGCM(block)
		if err != nil {
			t.Fatal(err)
		}
		nonce := make([]byte, g.NonceSize())
		rand.Read(nonce)
		return base64.StdEncoding.EncodeToString(nonce), base64.StdEncoding.EncodeToString(g.Seal(nil, nonce, []byte("old secret"), aad))
	}
	key := s.legacyVaultKey()
	nonce, data := fixture(key[:], []byte("anyremote-vault-host:mac"))
	if err := s.putVaultItemLocked(savedUnlockVaultItem{HostID: "mac", Nonce: nonce, Ciphertext: data}); err != nil {
		t.Fatal(err)
	}
	s = load()
	if pw, auto, ok := s.GetUnlockCredential("mac"); !ok || auto || pw != "old secret" {
		t.Fatal("old entry unreadable")
	}
	if err := s.SetAutoUnlock("mac", true); err != nil {
		t.Fatal(err)
	}
	s = load()
	if pw, auto, ok := s.GetUnlockCredential("mac"); !ok || !auto || pw != "old secret" {
		t.Fatal("migration failed")
	}
	item := s.vault["mac"]
	if strings.Count(item.JWE, ".") != 4 || item.Ciphertext != "" || item.Nonce != "" {
		t.Fatal("expected only JWE")
	}
	for _, change := range []func(*savedUnlockVaultItem){
		func(v *savedUnlockVaultItem) { v.AutoUnlock = false },
		func(v *savedUnlockVaultItem) { v.Kind = "key" },
		func(v *savedUnlockVaultItem) { v.HostID = "other" },
	} {
		v := item
		change(&v)
		if _, err := s.openVaultItem(v.HostID, v); err == nil {
			t.Fatal("accepted changed credential metadata")
		}
	}
	escrow := make([]byte, 32)
	rand.Read(escrow)
	nonce, data = fixture(escrow, s.escrowAAD("phone"))
	if err := s.saveEscrowLocked(map[string]escrowItem{"phone": {Nonce: nonce, Ciphertext: data}}); err != nil {
		t.Fatal(err)
	}
	if pw, err := s.OpenEscrowedPassword("phone", base64.StdEncoding.EncodeToString(escrow)); err != nil || pw != "old secret" {
		t.Fatalf("legacy escrow: %v", err)
	}
}
