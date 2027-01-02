package devicegroup

import (
	"os"
	"testing"
	"time"

	"anyremote/internal/auth"
)

func TestCacheLockedSkipsUnchangedWrites(t *testing.T) {
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	c := New(store, "darwin")
	devs := []Device{
		{ID: c.self.ID, Name: "Mac", Platform: "darwin", Key: c.self.Key, Self: true, Online: true, LANAddrs: []string{"192.168.1.2:7890"}},
	}

	c.mu.Lock()
	c.cacheLocked(devs)
	c.mu.Unlock()

	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(c.path, past, past); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	// Only Online and LANAddrs changed; persisted cache JSON is identical.
	devs[0].Online = false
	devs[0].LANAddrs = []string{"10.0.0.5:7890"}
	c.mu.Lock()
	c.cacheLocked(devs)
	c.mu.Unlock()

	info, err := os.Stat(c.path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if !info.ModTime().Equal(past) {
		t.Fatalf("group.json rewritten when only Online/LANAddrs changed (mtime %v != %v)", info.ModTime(), past)
	}
}
