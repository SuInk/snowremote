package auth

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// fakeKeyStore is an in-memory keyStore for the identity load/create/migrate logic, so the tests never
// touch the real login keychain.
type fakeKeyStore struct {
	key      ed25519.PrivateKey
	failSave bool
	saves    int
}

func (f *fakeKeyStore) load() (ed25519.PrivateKey, error) {
	if f.key == nil {
		return nil, nil
	}
	return f.key, nil
}

func (f *fakeKeyStore) save(k ed25519.PrivateKey) error {
	f.saves++
	if f.failSave {
		return errors.New("fake key store: save refused")
	}
	f.key = append(ed25519.PrivateKey(nil), k...)
	return nil
}

func fileHasPrivateKey(t *testing.T, idPath string) bool {
	t.Helper()
	data, err := os.ReadFile(idPath)
	if err != nil {
		t.Fatalf("read identity.json: %v", err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("parse identity.json: %v", err)
	}
	_, ok := m["private_key"]
	return ok
}

func TestIdentityNewDeviceUsesKeyStore(t *testing.T) {
	dir := t.TempDir()
	ks := &fakeKeyStore{}

	id, err := loadOrCreateIdentity(dir, ks)
	if err != nil {
		t.Fatalf("loadOrCreateIdentity: %v", err)
	}
	if len(id.PrivateKey) != ed25519.PrivateKeySize {
		t.Fatalf("no private key in identity")
	}
	if !bytes.Equal(ks.key, id.PrivateKey) {
		t.Fatalf("key not written to store")
	}
	idPath := filepath.Join(dir, "identity.json")
	if fileHasPrivateKey(t, idPath) {
		t.Fatalf("identity.json still holds the private key")
	}

	// Reload: the key comes back from the store, same identity.
	again, err := loadOrCreateIdentity(dir, ks)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if again.DeviceID != id.DeviceID || !bytes.Equal(again.PrivateKey, id.PrivateKey) {
		t.Fatalf("reloaded identity differs")
	}
	if !bytes.Equal(again.PublicKey, id.PublicKey) {
		t.Fatalf("reloaded public key differs")
	}
}

func TestIdentityMigratesLegacyFileKey(t *testing.T) {
	dir := t.TempDir()
	idPath := filepath.Join(dir, "identity.json")

	// A legacy install: identity.json with the private key in it.
	legacy, err := loadOrCreateIdentity(dir, nil)
	if err != nil {
		t.Fatalf("seed legacy identity: %v", err)
	}
	if !fileHasPrivateKey(t, idPath) {
		t.Fatalf("legacy identity.json should hold the key")
	}

	// Loading alone leaves the file as it is: the version before must still be able to run.
	ks := &fakeKeyStore{}
	if id, err := loadOrCreateIdentity(dir, ks); err != nil || !bytes.Equal(id.PrivateKey, legacy.PrivateKey) {
		t.Fatalf("load before the move: %v", err)
	}
	if ks.saves != 0 || !fileHasPrivateKey(t, idPath) {
		t.Fatalf("loading moved the key")
	}

	// A store that refuses changes nothing.
	if err := moveKeyToStore(idPath, &fakeKeyStore{failSave: true}); err == nil || !fileHasPrivateKey(t, idPath) {
		t.Fatalf("a failed move: err %v, key in file %v", err, fileHasPrivateKey(t, idPath))
	}

	if err := moveKeyToStore(idPath, ks); err != nil {
		t.Fatalf("move: %v", err)
	}
	if err := moveKeyToStore(idPath, ks); err != nil || ks.saves != 1 {
		t.Fatalf("moving again: %v, %d saves", err, ks.saves)
	}
	migrated, err := loadOrCreateIdentity(dir, ks)
	if err != nil {
		t.Fatalf("load after the move: %v", err)
	}
	if !bytes.Equal(migrated.PrivateKey, legacy.PrivateKey) {
		t.Fatalf("migration changed the key")
	}
	if !bytes.Equal(ks.key, legacy.PrivateKey) {
		t.Fatalf("key not migrated into the store")
	}
	if fileHasPrivateKey(t, idPath) {
		t.Fatalf("key not scrubbed from identity.json after migration")
	}

	// And it reloads from the store afterwards.
	again, err := loadOrCreateIdentity(dir, ks)
	if err != nil || !bytes.Equal(again.PrivateKey, legacy.PrivateKey) {
		t.Fatalf("reload after migration: %v", err)
	}
}

func TestIdentityNilStoreKeepsKeyInFile(t *testing.T) {
	dir := t.TempDir()
	if _, err := loadOrCreateIdentity(dir, nil); err != nil {
		t.Fatalf("loadOrCreateIdentity: %v", err)
	}
	if !fileHasPrivateKey(t, filepath.Join(dir, "identity.json")) {
		t.Fatalf("with no key store the key must stay in identity.json")
	}
	if _, err := loadOrCreateIdentity(dir, nil); err != nil {
		t.Fatalf("reload with nil store: %v", err)
	}
}

func TestIdentitySaveFailureFallsBackToFile(t *testing.T) {
	dir := t.TempDir()
	idPath := filepath.Join(dir, "identity.json")
	ks := &fakeKeyStore{failSave: true}

	id, err := loadOrCreateIdentity(dir, ks)
	if err != nil {
		t.Fatalf("loadOrCreateIdentity: %v", err)
	}
	if len(id.PrivateKey) != ed25519.PrivateKeySize {
		t.Fatalf("no key in identity")
	}
	if !fileHasPrivateKey(t, idPath) {
		t.Fatalf("key must stay in the file when the store save fails")
	}
	// Reload must still work (store keeps failing, file keeps the key).
	again, err := loadOrCreateIdentity(dir, ks)
	if err != nil || !bytes.Equal(again.PrivateKey, id.PrivateKey) {
		t.Fatalf("reload after save failure: %v", err)
	}
}

func TestIdentityMissingKeyIsAnError(t *testing.T) {
	dir := t.TempDir()
	idPath := filepath.Join(dir, "identity.json")

	// identity.json with no key, and an empty store: the key is gone.
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	id := Identity{DeviceID: "deadbeef", DeviceName: "x", PublicKey: priv.Public().(ed25519.PublicKey)}
	if err := writeIdentityFile(idPath, id, false); err != nil {
		t.Fatalf("write: %v", err)
	}

	if _, err := loadOrCreateIdentity(dir, &fakeKeyStore{}); err == nil {
		t.Fatalf("expected an error when the key is missing from the store")
	}
	if _, err := loadOrCreateIdentity(dir, nil); err == nil {
		t.Fatalf("expected an error when there is no key anywhere")
	}
}
