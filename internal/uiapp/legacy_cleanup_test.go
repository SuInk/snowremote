package uiapp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLegacyCleanup(t *testing.T) {
	root := t.TempDir()
	data, legacy := filepath.Join(root, "SnowRemote"), filepath.Join(root, "AnyRemote")
	exe := filepath.Join(root, "SnowRemote.app", "Contents", "MacOS", "SnowRemote")
	if needsLegacyCleanup(exe, data, legacy) {
		t.Fatal("fresh install")
	}
	for _, dir := range []string{data, legacy} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if !needsLegacyCleanup(exe, data, legacy) {
		t.Fatal("missing reminder")
	}
	if needsLegacyCleanup(filepath.Join(root, "AnyRemote.app", "Contents", "MacOS", "SnowRemote"), data, legacy) {
		t.Fatal("running from old bundle")
	}
	if err := os.WriteFile(filepath.Join(data, cleanupMarker), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if needsLegacyCleanup(exe, data, legacy) {
		t.Fatal("repeated dismissed reminder")
	}
}

func TestSeparateLegacyApp(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(home, "Applications/SnowRemote.app/Contents/MacOS/SnowRemote")
	old := filepath.Join(home, "Applications/AnyRemote.app")
	backup := filepath.Join(home, ".Trash/AnyRemote.app")
	binary := filepath.Join(backup, "Contents/MacOS/AnyRemote")
	if err := os.MkdirAll(filepath.Dir(binary), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, []byte("fixture"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(old), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(backup, old); err != nil {
		t.Fatal(err)
	}
	if hasSeparateLegacyApp(exe, filepath.Dir(old)) {
		t.Fatal("prompted for a link to a trashed app")
	}
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	if hasSeparateLegacyApp(exe, filepath.Dir(old)) {
		t.Fatal("prompted after migration")
	}
	if err := os.Rename(backup, old); err != nil {
		t.Fatal(err)
	}
	if !hasSeparateLegacyApp(exe, filepath.Dir(old)) {
		t.Fatal("missed independent older app")
	}
}
