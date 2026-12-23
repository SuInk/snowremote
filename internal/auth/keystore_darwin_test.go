//go:build darwin && !ios

package auth

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"testing"
)

// TestPlatformKeyStoreGating checks the "default config dir only" gate: the real install uses the
// keychain, a custom or temp dir (as every test uses) keeps the key in identity.json. It does no
// keychain I/O, so it is safe to run everywhere.
func TestPlatformKeyStoreGating(t *testing.T) {
	if ks := platformKeyStore(DefaultConfigDir()); ks == nil {
		t.Fatalf("default config dir should use the keychain store")
	}
	if ks := platformKeyStore(t.TempDir()); ks != nil {
		t.Fatalf("a non-default dir must not touch the keychain, got %T", ks)
	}
}

// TestKeychainStoreRoundTrip exercises the real /usr/bin/security integration against a throwaway
// service in the login keychain. It is off by default (it needs an unlocked login keychain, so it
// would hang or fail in CI); run it with ANYREMOTE_KEYCHAIN_TEST=1.
func TestKeychainStoreRoundTrip(t *testing.T) {
	if os.Getenv("ANYREMOTE_KEYCHAIN_TEST") == "" {
		t.Skip("set ANYREMOTE_KEYCHAIN_TEST=1 to exercise the real login keychain")
	}
	svc := fmt.Sprintf("net.0oq.anyremote.gotest.%d", os.Getpid())
	ks := keychainStore{service: svc, account: "device-identity-ed25519"}
	t.Cleanup(func() {
		_ = exec.Command("/usr/bin/security", "delete-generic-password", "-s", svc, "-a", ks.account).Run()
	})

	if k, err := ks.load(); err != nil || k != nil {
		t.Fatalf("load on empty: key=%v err=%v", k, err)
	}

	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	if err := ks.save(priv); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := ks.load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !bytes.Equal(got, priv) {
		t.Fatalf("round trip mismatch")
	}

	// Re-save over an existing item (delete+add, never the hanging -U update).
	_, priv2, _ := ed25519.GenerateKey(rand.Reader)
	if err := ks.save(priv2); err != nil {
		t.Fatalf("resave: %v", err)
	}
	got2, err := ks.load()
	if err != nil || !bytes.Equal(got2, priv2) {
		t.Fatalf("reload after resave: got=%x err=%v", got2, err)
	}
}
