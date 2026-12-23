package auth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"anyremote/internal/devname"
)

// A name a network gave the computer the day it was set up doesn't stay for good.
func TestDeviceNameIsTheOneItHasNow(t *testing.T) {
	now := devname.Get()
	if now == "" {
		t.Skip("this computer has no name")
	}
	dir := t.TempDir()
	first, err := LoadOrCreateStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "identity.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(string(raw), `"device_name": "`+now+`"`, `"device_name": "Mac-of-a-network"`, 1)
	if old == string(raw) {
		t.Fatal("identity.json doesn't name the device")
	}
	if err := os.WriteFile(p, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := LoadOrCreateStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if id := again.Identity(); id.DeviceName != now || id.DeviceID != first.Identity().DeviceID {
		t.Fatalf("named %q, want %q", id.DeviceName, now)
	}
}
