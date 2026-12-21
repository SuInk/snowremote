package tailnet

import (
	"os"
	"path/filepath"
	"testing"

	"tailscale.com/types/key"
	"tailscale.com/wgengine/magicsock"
)

func TestDiscoKeyStaysTheSame(t *testing.T) {
	dir := t.TempDir()
	a, err := discoKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := discoKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	if a.IsZero() || !a.Equal(b) {
		t.Fatal("the disco key changed between starts")
	}
	fi, err := os.Stat(filepath.Join(dir, "disco.key"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("disco.key: %v %v, want mode 0600", fi, err)
	}
}

// A new version of Tailscale may take the key another way: this fails then.
func TestSetDiscoKey(t *testing.T) {
	conn := new(magicsock.Conn)
	k := key.NewDisco()
	if !setDiscoKey(conn, k) || conn.DiscoPublicKey() != k.Public() {
		t.Fatal("magicsock.Conn did not take the disco key")
	}
}

func TestRestoreNetmap(t *testing.T) {
	dir := t.TempDir()
	if err := restoreNetmap(dir); err != nil {
		t.Fatalf("nothing saved: %v", err)
	}
	write := func(sub, name, text string) {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, sub, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(savedDir, "self", "new")
	write(cacheDir, "gone-peer", "old")
	for range 2 { // each start again
		if err := restoreNetmap(dir); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, cacheDir, "self")); string(b) != "new" {
			t.Fatalf("restored %q", b)
		}
		if _, err := os.Stat(filepath.Join(dir, cacheDir, "gone-peer")); err == nil {
			t.Fatal("an old peer is still there")
		}
	}
}
