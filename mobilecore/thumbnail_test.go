package mobilecore

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"anyremote/internal/host"
)

// stillMac is a fakeMac whose window has a still.
type stillMac struct{ fakeMac }

func (m *stillMac) WindowThumbnail(id uint32, maxWidth int) ([]byte, int, int, error) {
	return []byte(fmt.Sprintf("jpeg of %d at %d", id, maxWidth)), maxWidth, maxWidth * 10 / 16, nil
}

// A window's still, asked for by ID, is kept as a file per computer and announced with its path.
func TestThumbnails(t *testing.T) {
	mac := &stillMac{}
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "13572468", Platform: mac})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()

	r := &recorder{}
	c, err := NewCore(t.TempDir(), "iPhone", r)
	if err != nil {
		t.Fatal(err)
	}
	if p := c.ThumbnailPath(42); p != "" {
		t.Fatalf("a still before connecting: %q", p)
	}
	ep := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	trustOn(t, c, ep, "13572468")
	c.Connect(ep)
	deadline := time.Now().Add(10 * time.Second)
	for r.last().Phase != PhaseConnected && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if s := r.last(); s.Phase != PhaseConnected {
		t.Fatalf("not connected: %+v", s)
	}

	c.RequestThumbnails("42, x", 480) // a bad ID is skipped, not fatal
	for !r.has(EventThumbnail) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !r.has(EventThumbnail) {
		t.Fatal("no thumbnail event")
	}
	p := c.ThumbnailPath(42)
	if p == "" {
		t.Fatal("no still kept")
	}
	data, err := os.ReadFile(p)
	if err != nil || !bytes.Equal(data, []byte("jpeg of 42 at 480")) {
		t.Fatalf("still = %q, %v", data, err)
	}
	if _, err := os.Stat(p + ".tmp"); err == nil {
		t.Fatal("left the temporary file behind")
	}
}

func (r *recorder) has(kind string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Contains(r.events, kind)
}
