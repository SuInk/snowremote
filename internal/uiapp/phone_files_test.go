package uiapp

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
)

// heldReader gives its first part, then waits to be let go.
type heldReader struct {
	first, rest io.Reader
	let         chan struct{}
}

func (r *heldReader) Read(p []byte) (int, error) {
	if n, err := r.first.Read(p); err != io.EOF {
		return n, err
	}
	<-r.let
	return r.rest.Read(p)
}

// What a phone sends shows on this computer: on its way and then in the sidebar until looked at, and
// on the phone's page, also with the phone gone and the app started again.
func TestPhoneFilesAreShown(t *testing.T) {
	t.Setenv("ANYREMOTE_UPLOAD_DIR", t.TempDir())
	a, srv, tt := macApp(t)
	a.records = newRecordStore(a.configDir)
	srv.OnFileReceived(a.noteFileReceived)
	store, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	store.SetDeviceName("测试 iPhone")
	id := store.Identity().DeviceID
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "246810", Store: store, ForceTCP: true,
		Callbacks: clientconn.Callbacks{OnFileOffer: func(protocol.FileOffer) {}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	until := func(what string, ok func() bool) {
		t.Helper()
		if !pump(t, tt, 5*time.Second, ok) {
			t.Fatalf("%s; texts: %v", what, tt.Texts())
		}
	}

	a.deviceSel = "all"
	half := bytes.Repeat([]byte("v"), 512<<10)
	video := &heldReader{bytes.NewReader(half), bytes.NewReader(half), make(chan struct{})}
	sent := make(chan error, 1)
	go func() {
		_, err := cli.SendFile("v", "假期.mov", video, 1<<20, 0, false)
		sent <- err
	}()
	until("nothing says a video is coming", func() bool { return hasPart(tt, "% · 假期.mov") })
	saveSnap(t, tt, "phone_receiving.png")
	close(video.let)
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	until("nothing says it came", func() bool { return tt.HasText("发来 假期.mov") && len(a.receiving) == 0 })

	img := image.NewRGBA(image.Rect(0, 0, 900, 1600))
	for y := range 1600 {
		for x := range 900 {
			img.Set(x, y, color.RGBA{uint8(x / 4), uint8(y / 7), 180, 255})
		}
	}
	var photo bytes.Buffer
	_ = png.Encode(&photo, img)
	if _, err := cli.SendFile("p", "IMG_1557.png", bytes.NewReader(photo.Bytes()), int64(photo.Len()), 0, false); err != nil {
		t.Fatal(err)
	}
	until("the second isn't counted", func() bool { return tt.HasText("发来 2 个文件") })
	saveSnap(t, tt, "phone_sent_two.png")

	if err := tt.Click("发来 2 个文件"); err != nil {
		t.Fatal(err)
	}
	until("the phone's page doesn't list them", func() bool {
		return tt.HasText("互传的文件") && tt.HasText("假期.mov") && tt.HasText("IMG_1557.png") && !tt.HasText("发来 2 个文件")
	})
	if got := a.phoneFiles([]string{id}); len(got) != 2 || got[0].name != "IMG_1557.png" || got[0].image == nil {
		t.Fatalf("listed: %+v", got)
	} else if w, h := got[0].image.Size(); max(w, h) > chatThumbSide {
		t.Errorf("the photo is kept whole: %d×%d", w, h)
	}

	// One sent from here that can't go says so.
	a.sendTo(srv, id, "测试 iPhone", []string{filepath.Join(t.TempDir(), "没有.txt")})
	until("a failed one isn't listed", func() bool { return tt.HasText("没有.txt") && hasPart(tt, "没发出去：") })
	saveSnap(t, tt, "phone_files.png")

	_ = cli.Close()
	until("gone with the phone", func() bool { return !a.phoneControlling(myPhone{id: id}) && tt.HasText("假期.mov") })
	a.records.flush()
	b := &App{configDir: a.configDir, records: newRecordStore(a.configDir)}
	if got := b.phoneFiles([]string{id}); len(got) != 3 || got[2].saved == "" {
		t.Fatalf("after a restart: %+v", got)
	}
	b.clearRecords(id)
	if len(b.phoneFiles([]string{id})) != 0 {
		t.Error("清除记录 left some")
	}
}

// A file that breaks off doesn't stay as coming.
func TestBrokenOffPhoneFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ANYREMOTE_UPLOAD_DIR", dir)
	a, srv, tt := macApp(t)
	srv.OnFileReceived(a.noteFileReceived)
	store, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "246810", Store: store, ForceTCP: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	r := &heldReader{bytes.NewReader(make([]byte, 512<<10)), bytes.NewReader(nil), make(chan struct{})}
	defer close(r.let)
	go func() { _, _ = cli.SendFile("v", "a.mov", r, 1<<20, 0, false) }()
	if !pump(t, tt, 5*time.Second, func() bool { return len(a.receiving) == 1 }) {
		t.Fatal("not told of")
	}
	_ = cli.Close()
	if !pump(t, tt, 5*time.Second, func() bool { return len(a.receiving) == 0 }) {
		t.Fatal("still coming, with the phone gone")
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 || len(a.phoneNews) != 0 {
		t.Fatalf("left %v, news %v", left, a.phoneNews)
	}
}
