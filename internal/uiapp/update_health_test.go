package uiapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo"
)

// The previous version waits for a marker in its own data directory.
// Moving the app before that marker exists breaks its rollback path.
func TestLegacyUpdateHealthBeforeBundleRename(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "AnyRemote")
	mygo.App.SetPath(mygo.PathUserData, filepath.Join(root, "SnowRemote"))
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathUserData, "") })
	p := pendingUpdate{From: "0.2.23", To: shownVersion(), Bundle: filepath.Join(root, "AnyRemote.app"), Backup: filepath.Join(legacy, "update-rollback", "AnyRemote.app")}
	if err := os.MkdirAll(p.Backup, 0700); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(legacy, "update-pending.json")
	if err := os.WriteFile(file, b, 0600); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(legacy, "update-healthy-"+p.To)
	synctest.Test(t, func(t *testing.T) {
		done := make(chan bool, 1)
		go func() { done <- confirmHealthy() }()
		synctest.Wait()
		if _, err := os.Stat(p.Backup); err != nil {
			t.Fatal("rollback copy removed before health check", err)
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatal("marked healthy before startup settled")
		}
		time.Sleep(healthyAfter)
		if !<-done {
			t.Fatal("healthy upgrade not accepted")
		}
	})
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("old watchdog did not receive health confirmation", err)
	}
	for _, path := range []string{file, p.Backup} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("upgrade state remains at %s: %v", path, err)
		}
	}
}

func TestRolledBackUpdateDoesNotAuthorizeRename(t *testing.T) {
	dir := t.TempDir()
	mygo.App.SetPath(mygo.PathUserData, dir)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathUserData, "") })
	if err := os.WriteFile(updatePath("update-pending.json"), []byte(`{"to":"different-version"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if confirmHealthy() {
		t.Fatal("a different version was treated as a healthy update")
	}
}
