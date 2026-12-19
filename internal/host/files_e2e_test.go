package host

import (
	"bytes"
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
)

// The phone browses a folder of the computer, downloads a file bigger than many pieces intact,
// and sends one into that folder.
func TestFilesBothWays(t *testing.T) {
	srv, err := NewServer(Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "135791"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()

	dir := t.TempDir()
	big := make([]byte, 3*1024*1024+12345)
	_, _ = rand.Read(big)
	if err := os.WriteFile(filepath.Join(dir, "big.bin"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "empty.txt"), nil, 0o644)
	_ = os.Mkdir(filepath.Join(dir, "sub"), 0o755)

	phone, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: srv.ln.Addr().String(), PIN: "135791", Store: phone, ForceTCP: true})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()

	list, err := cli.ListDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Entries) != 3 || !list.Entries[0].Dir || list.Entries[0].Name != "sub" || list.Entries[1].Name != "big.bin" || list.Entries[1].Size != int64(len(big)) {
		t.Fatalf("listing: %+v", list.Entries)
	}
	if list.Parent != filepath.Dir(dir) {
		t.Fatalf("parent %q", list.Parent)
	}
	if _, err := cli.ListDir(filepath.Join(dir, "nope")); err == nil {
		t.Fatal("a missing folder listed")
	}
	if home, err := cli.ListDir(""); err != nil || home.Path == "" {
		t.Fatalf("home: %v %q", err, home.Path)
	}

	var buf bytes.Buffer
	var lastGot int64
	n, err := cli.DownloadFile(ctx, filepath.Join(dir, "big.bin"), &buf, func(got, total int64) { lastGot = got })
	if err != nil {
		t.Fatal(err)
	}
	if n != int64(len(big)) || !bytes.Equal(buf.Bytes(), big) || lastGot != n {
		t.Fatalf("downloaded %d bytes, equal=%v", n, bytes.Equal(buf.Bytes(), big))
	}
	buf.Reset()
	if n, err := cli.DownloadFile(ctx, filepath.Join(dir, "empty.txt"), &buf, nil); err != nil || n != 0 {
		t.Fatalf("empty file: %d %v", n, err)
	}
	if _, err := cli.DownloadFile(ctx, filepath.Join(dir, "sub"), &buf, nil); err == nil {
		t.Fatal("a folder downloaded")
	}

	payload := []byte("hello from the phone")
	res, err := cli.SendFileTo("up1", "note.txt", filepath.Join(dir, "sub"), bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "sub", "note.txt")); !bytes.Equal(got, payload) || res.Path != filepath.Join(dir, "sub", "note.txt") {
		t.Fatalf("uploaded to %q: %q", res.Path, got)
	}
	if _, err := cli.SendFileTo("up2", "x.txt", filepath.Join(dir, "nope"), bytes.NewReader(payload), int64(len(payload))); err == nil {
		t.Fatal("sent into a missing folder")
	}
}
