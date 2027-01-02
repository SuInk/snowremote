package uiapp

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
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

// testPhone is a phone that connects to srv: what lands on its clipboard comes on texts, what it is
// offered on files.
type testPhone struct {
	store *auth.Store
	id    string
	texts chan string
	files chan protocol.FileOffer
}

func newTestPhone(t *testing.T) *testPhone {
	store, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	store.SetDeviceName("测试 iPhone")
	return &testPhone{store, store.Identity().DeviceID, make(chan string, 8), make(chan protocol.FileOffer, 8)}
}

func (p *testPhone) connect(t *testing.T, port int) *clientconn.Client {
	t.Helper()
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", port), PIN: "246810", Store: p.store, ForceTCP: true, Platform: "ios",
		Callbacks: clientconn.Callbacks{
			OnClipboard: func(s string, _ bool) { p.texts <- s },
			OnFileOffer: func(o protocol.FileOffer) { p.files <- o },
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return cli
}

func phoneApp(t *testing.T) (*App, *host.Server, *ui.Tester, func(string, func() bool)) {
	t.Setenv("ANYREMOTE_UPLOAD_DIR", t.TempDir())
	// A real Linux clipboard rejects writes without a display, and a real
	// desktop clipboard must not be changed by a test.
	a, srv, tt := desktopAppWithPlatform(t, newFakeComputer(color.RGBA{A: 255}))
	a.records = newRecordStore(a.configDir)
	srv.OnFileReceived(a.noteFileReceived)
	srv.OnTextReceived(a.noteTextReceived)
	srv.OnDeviceOnline(a.noteDeviceOnline)
	return a, srv, tt, func(what string, ok func() bool) {
		t.Helper()
		if !pump(t, tt, 8*time.Second, ok) {
			t.Fatalf("%s; texts: %v", what, tt.Texts())
		}
	}
}

func testPhoto() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 900, 1600))
	for y := range 1600 {
		for x := range 900 {
			img.Set(x, y, color.RGBA{uint8(x / 4), uint8(y / 7), 180, 255})
		}
	}
	var out bytes.Buffer
	_ = png.Encode(&out, img)
	return out.Bytes()
}

// What a phone sends shows on this computer: on its way and then in the sidebar until looked at, and
// in the conversation on its page, also with the phone gone and the app started again.
func TestPhoneFilesAreShown(t *testing.T) {
	a, srv, tt, until := phoneApp(t)
	phone := newTestPhone(t)
	cli := phone.connect(t, srv.Port())
	defer cli.Close()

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
	a.deviceSel = "phone:" + phone.id
	until("the conversation doesn't have it coming", func() bool { return tt.HasText("假期.mov") && tt.HasText("测试 iPhone") })
	saveSnap(t, tt, "phone_chat_receiving.png")
	a.deviceSel = "all"
	close(video.let)
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	until("nothing says it came", func() bool { return tt.HasText("发来 假期.mov") && len(a.receiving) == 0 })
	photo := testPhoto()
	if _, err := cli.SendFile("p", "IMG_1557.png", bytes.NewReader(photo), int64(len(photo)), 0, false); err != nil {
		t.Fatal(err)
	}
	until("the second isn't counted", func() bool { return tt.HasText("发来 2 个文件") })

	if err := tt.Click("发来 2 个文件"); err != nil {
		t.Fatal(err)
	}
	until("the conversation doesn't have them", func() bool {
		return tt.HasText("假期.mov") && tt.HasText("在文件夹中显示") && !tt.HasText("发来 2 个文件")
	})
	if got := a.chatOf(phone.id); len(got) != 2 || got[1].name != "IMG_1557.png" || got[1].image == nil {
		t.Fatalf("listed: %+v", got)
	} else if w, h := got[1].image.Size(); max(w, h) > chatThumbSide {
		t.Errorf("the photo is kept whole: %d×%d", w, h)
	}

	_ = cli.Close()
	until("gone with the phone", func() bool { return !a.phoneControlling(myPhone{id: phone.id}) && tt.HasText("假期.mov") })
	a.records.flush()
	b := &App{configDir: a.configDir, records: newRecordStore(a.configDir)}
	if got := b.chatOf(phone.id); len(got) != 2 || got[0].saved == "" {
		t.Fatalf("after a restart: %+v", got)
	}
	b.clearRecords(phone.id)
	if len(b.chatOf(phone.id)) != 0 {
		t.Error("清除记录 left some")
	}
}

// A phone's page is a conversation as with a computer: text and files both ways, and what is written
// with the phone away goes out, once, when it is back.
func TestChatWithPhone(t *testing.T) {
	a, srv, tt, until := phoneApp(t)
	phone := newTestPhone(t)
	cli := phone.connect(t, srv.Port())
	a.deviceSel = "phone:" + phone.id
	until("no conversation", func() bool { return tt.HasText("和这台手机互传文字、图片和文件") })
	saveSnap(t, tt, "phone_chat_empty.png")

	_ = cli.SyncClipboard("明天下午三点见")
	until("its text isn't there", func() bool { return tt.HasText("明天下午三点见") && tt.HasText("拷贝") })
	_ = cli.SyncClipboard("明天下午三点见") // pasted again
	photo := testPhoto()
	if _, err := cli.SendFile("p", "IMG_1557.png", bytes.NewReader(photo), int64(len(photo)), 0, false); err != nil {
		t.Fatal(err)
	}
	until("its photo isn't there", func() bool { return len(a.chatOf(phone.id)) == 2 })
	write := func(s string) {
		t.Helper()
		a.chatDraft = s
		tt.Frame()
		if err := tt.Click("发送"); err != nil {
			t.Fatal(err)
		}
	}
	take := func(want string) {
		t.Helper()
		var got string
		until("the phone didn't get "+want, func() bool {
			select {
			case got = <-phone.texts:
				return true
			default:
				return false
			}
		})
		if got != want {
			t.Fatalf("the phone got %q, want %q", got, want)
		}
	}
	write("好的，我带上电脑")
	take("好的，我带上电脑")
	until("outgoing message not marked as sent", func() bool {
		items := a.chatOf(phone.id)
		return len(items) == 3 && items[2].kind == chatText && items[2].state == chatDone && tt.HasText("好的，我带上电脑")
	})
	if tt.HasText("已放到手机的剪贴板") {
		t.Error("chat text still shows the obsolete clipboard hint")
	}

	src := filepath.Join(t.TempDir(), "说明.txt")
	_ = os.WriteFile(src, []byte("hello"), 0o600)
	answer := func() {
		t.Helper()
		var o protocol.FileOffer
		until("no file offered", func() bool {
			select {
			case o = <-phone.files:
				return true
			default:
				return false
			}
		})
		var got strings.Builder
		if _, err := cli.DownloadFile(context.Background(), o.Path, &got, nil); err != nil || got.String() != "hello" {
			t.Fatalf("%q %v", got.String(), err)
		}
		_ = cli.AnswerOffer(o.ID, nil)
	}
	a.sendChatFiles(a.phoneChat(myPhone{id: phone.id}), []string{src})
	answer()
	until("the file isn't said to be sent", func() bool { return tt.HasText("已发到手机") })
	if got := a.chatOf(phone.id); len(got) != 4 {
		t.Fatalf("%d messages: %+v", len(got), got)
	}
	saveSnap(t, tt, "phone_chat.png")

	_ = cli.Close()
	until("still there", func() bool { return !a.phoneControlling(myPhone{id: phone.id}) })
	write("到了说一声")
	a.sendChatFiles(a.phoneChat(myPhone{id: phone.id}), []string{src})
	until("not waiting", func() bool { return tt.HasText("待上线后发送") })
	saveSnap(t, tt, "phone_chat_away.png")
	cli = phone.connect(t, srv.Port())
	defer cli.Close()
	take("到了说一声")
	answer()
	until("still waiting", func() bool {
		return !slices.ContainsFunc(a.chatOf(phone.id), func(it chatItem) bool { return it.state != chatDone })
	})
	select {
	case s := <-phone.texts:
		t.Errorf("sent again: %q", s)
	case o := <-phone.files:
		t.Errorf("offered again: %+v", o)
	default:
	}
}

// Each conversation keeps what is being typed in it.
func TestChatDraftsStayApart(t *testing.T) {
	a := &App{}
	a.showChat("phone")
	a.chatDraft = "给手机"
	a.showChat("mac")
	if a.chatDraft != "" {
		t.Fatalf("typed for the phone, shown for the computer: %q", a.chatDraft)
	}
	a.chatDraft = "给电脑"
	a.showChat("phone")
	if a.chatDraft != "给手机" {
		t.Fatalf("lost: %q", a.chatDraft)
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

func TestExplicitPhoneMessagesAndClipboardEcho(t *testing.T) {
	a, srv, _, until := phoneApp(t)
	phone := newTestPhone(t)
	cli := phone.connect(t, srv.Port())
	defer cli.Close()
	for _, send := range []func(string) error{cli.SendChatText, cli.SendChatText, cli.SyncClipboard} {
		if err := send("hello"); err != nil {
			t.Fatal(err)
		}
	}
	if err := cli.SendChatText("end"); err != nil {
		t.Fatal(err)
	}
	until("no final message", func() bool {
		items := a.chatOf(phone.id)
		return len(items) > 0 && items[len(items)-1].text == "end"
	})
	if items := a.chatOf(phone.id); len(items) != 3 || items[0].text != "hello" || items[1].text != "hello" {
		t.Fatalf("expected two intentional sends, no clipboard echo, and the final message, got %d items", len(items))
	}
}
