package auth

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigrateLegacyDir(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "anyremote")
	target := filepath.Join(root, "snowremote")

	if err := os.MkdirAll(filepath.Join(legacy, "tailnet"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "trusted_peers.json"), []byte(`{"peers":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "tailnet", "state.json"), []byte(`{"node":"ok"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	migrateLegacyDir(target, legacy)

	got, err := os.ReadFile(filepath.Join(target, "trusted_peers.json"))
	if err != nil || string(got) != `{"peers":[]}` {
		t.Fatalf("migrated trusted_peers.json = %q, err = %v", got, err)
	}
	gotSub, err := os.ReadFile(filepath.Join(target, "tailnet", "state.json"))
	if err != nil || string(gotSub) != `{"node":"ok"}` {
		t.Fatalf("migrated tailnet/state.json = %q, err = %v", gotSub, err)
	}

	// Once target exists, subsequent runs never overwrite new data in target.
	if err := os.WriteFile(filepath.Join(target, "trusted_peers.json"), []byte(`{"peers":["new"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	migrateLegacyDir(target, legacy)
	gotAfter, err := os.ReadFile(filepath.Join(target, "trusted_peers.json"))
	if err != nil || string(gotAfter) != `{"peers":["new"]}` {
		t.Fatalf("existing target overwritten: %q, err = %v", gotAfter, err)
	}
}
