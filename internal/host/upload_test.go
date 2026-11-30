package host_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
)

// A file sent from the phone arrives whole, under its own name (a second one beside it), and a
// name trying to climb out of the folder stays in it.
func TestSendFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ANYREMOTE_UPLOAD_DIR", dir)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, ep := startHost(t, ctx, "333333")
	phone, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, PIN: "333333", Store: phone})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()

	data := bytes.Repeat([]byte("anyremote"), 100_000) // ~900 KB: several chunks
	res, err := cli.SendFile("u1", "photo.png", bytes.NewReader(data), int64(len(data)), 0, false)
	if err != nil || filepath.Dir(res.Path) != dir || filepath.Base(res.Path) != "photo.png" {
		t.Fatalf("send: %+v %v", res, err)
	}
	if got, _ := os.ReadFile(res.Path); !bytes.Equal(got, data) {
		t.Fatalf("file differs: %d bytes, want %d", len(got), len(data))
	}
	res2, err := cli.SendFile("u2", "photo.png", bytes.NewReader([]byte("x")), 1, 0, false)
	if err != nil || filepath.Base(res2.Path) != "photo (2).png" {
		t.Fatalf("second: %+v %v", res2, err)
	}
	res3, err := cli.SendFile("u3", "../../etc/evil", bytes.NewReader([]byte("x")), 1, 0, false)
	if err != nil || filepath.Dir(res3.Path) != dir {
		t.Fatalf("climbing name: %+v %v", res3, err)
	}
}
