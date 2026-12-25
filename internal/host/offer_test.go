package host_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/protocol"
)

// The computer is told of a file a phone sent, by whom and where it is.
func TestFileReceivedIsTold(t *testing.T) {
	t.Setenv("ANYREMOTE_UPLOAD_DIR", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv, ep := startHost(t, ctx, "333333")
	told := make(chan host.ReceivedFile, 1)
	srv.OnFileReceived(func(f host.ReceivedFile) { told <- f })
	phone, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, PIN: "333333", Store: phone})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	res, err := cli.SendFile("u1", "a.txt", bytes.NewReader([]byte("hi")), 2, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case f := <-told:
		if f.Path != res.Path || f.DeviceID != phone.Identity().DeviceID || f.Size != 2 {
			t.Fatalf("told of %+v, saved at %s", f, res.Path)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the computer wasn't told")
	}
}

// Files sent to a device arrive whole and one at a time; one it can't save fails with its reason, and
// a device that is away, or too old to take files, is said to be so.
func TestSendFileToDevice(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv, ep := startHost(t, ctx, "333333")
	phone, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	id := phone.Identity().DeviceID
	src := filepath.Join(t.TempDir(), "照片 1.bin")
	data := bytes.Repeat([]byte("anyremote"), 200_000)
	if err := os.WriteFile(src, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := srv.SendFile(ctx, id, src); !errors.Is(err, host.ErrDeviceAway) {
		t.Fatalf("away: %v", err)
	}

	old, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, PIN: "333333", Store: phone})
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if err := srv.SendFile(ctx, id, src); !errors.Is(err, host.ErrDeviceTooOld) {
		t.Fatalf("too old: %v", err)
	}

	offers := make(chan protocol.FileOffer, 4)
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: ep, PIN: "333333", Store: phone,
		Callbacks: clientconn.Callbacks{OnFileOffer: func(o protocol.FileOffer) { offers <- o }},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	sent := make(chan error, 2)
	for range 2 {
		go func() { sent <- srv.SendFile(ctx, id, src) }()
	}
	for i := range 2 {
		o := <-offers
		if len(offers) != 0 {
			t.Fatal("the second was offered before the first was taken")
		}
		var got bytes.Buffer
		if _, err := cli.DownloadFile(ctx, o.Path, &got, nil); err != nil {
			t.Fatal(err)
		}
		if o.Name != "照片 1.bin" || o.Size != int64(len(data)) || !bytes.Equal(got.Bytes(), data) {
			t.Fatalf("offer %+v, got %d bytes", o, got.Len())
		}
		var answer error
		if i == 1 {
			answer = errors.New("手机存不下了")
		}
		_ = cli.AnswerOffer(o.ID, answer)
		if err := <-sent; (err == nil) != (answer == nil) || err != nil && err.Error() != answer.Error() {
			t.Fatalf("send %d: %v, want %v", i, err, answer)
		}
	}
	if err := srv.SendFile(ctx, id, filepath.Dir(src)); err == nil {
		t.Fatal("a folder went out")
	}

	go func() { sent <- srv.SendFile(ctx, id, src) }()
	<-offers
	cli.Close()
	select {
	case err := <-sent:
		if err == nil {
			t.Fatal("sent though the phone left")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting for a phone that left")
	}
}
