package uiapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
)

// Files a device sends together are told of once, with how many; ones long after start over.
func TestGotFilesAreToldOfTogether(t *testing.T) {
	g := &gotFiles{name: "iPhone"}
	now := time.Now()
	g.add("/x/a.jpg", now)
	if title, body := g.text(); title != "iPhone 发来一个文件" || !strings.HasPrefix(body, "a.jpg") {
		t.Fatalf("one: %q %q", title, body)
	}
	g.shown = true
	g.add("/x/b.jpg", now.Add(20*time.Second))
	if title, body := g.text(); title != "iPhone 发来 2 个文件" || !strings.HasPrefix(body, "b.jpg") || !g.shown {
		t.Fatalf("two: %q %q", title, body)
	}
	g.add("/x/c.jpg", now.Add(5*time.Minute))
	if len(g.paths) != 1 || g.shown {
		t.Fatalf("later: %+v", g)
	}
}

// A computer takes what the one it is connected to sends into its own 下载/SnowRemote, and shows it in 会话.
func TestTakesFileFromComputer(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ANYREMOTE_UPLOAD_DIR", dir)
	_, srv, _ := macApp(t)
	store, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	offers := make(chan protocol.FileOffer, 1)
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "246810", Store: store, ForceTCP: true,
		Callbacks: clientconn.Callbacks{OnFileOffer: func(o protocol.FileOffer) { offers <- o }},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("old"), 0o600)
	src := filepath.Join(t.TempDir(), "a.txt")
	_ = os.WriteFile(src, []byte("new"), 0o600)
	done := make(chan error, 1)
	go func() { done <- srv.SendFile(context.Background(), store.Identity().DeviceID, src) }()
	o := <-offers
	path, n, err := saveOffer(cli, o)
	_ = cli.AnswerOffer(o.ID, err)
	if err != nil || n != 3 || path != filepath.Join(dir, "a (2).txt") || <-done != nil {
		t.Fatalf("saved %q, %d bytes, %v", path, n, err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 2 {
		t.Fatalf("left behind: %v", left)
	}
}
