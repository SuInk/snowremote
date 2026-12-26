package uiapp

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/discovery"
	"anyremote/internal/protocol"
)

// testPicture is a picture w by h, bluer to the right and brighter downwards.
func testPicture(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{uint8(40 * y / h), uint8(120 * y / h), uint8(60 + 190*x/w), 255})
		}
	}
	return img
}

func pngOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// connectedHome is the 主页 of a connected computer with those windows; files sent to it go to dir.
func connectedHome(t *testing.T, dark bool, wins ...protocol.WindowInfo) (a *App, tt *ui.Tester, dir string) {
	t.Helper()
	dir = t.TempDir()
	t.Setenv("ANYREMOTE_UPLOAD_DIR", dir)
	srv, ep := startFakeHost(t, newFakeComputer(color.RGBA{40, 90, 160, 255}, wins...))
	a, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.cleanup)
	tt = ui.NewTesterWith(a.View, 1000, 668, ui.TesterOptions{Dark: dark})
	trustOn(t, a, ep, "886644")
	a.connectToEndpoint(ep)
	h := protocol.HostInfo{HostID: srv.HostInfo().HostID, Hostname: "Studio", HasGUI: true}
	if !pump(t, tt, 6*time.Second, func() bool {
		a.discovered = []discovery.DiscoveredHost{{Host: h, Endpoint: ep, Source: "lan", LastSeen: time.Now().Add(time.Hour)}}
		a.page, a.deviceSel = navDevices, "pc:"+h.HostID
		a.permScreenOK, a.permAccessOK = true, true
		return a.conn != nil && tt.HasText("屏幕预览")
	}) {
		t.Fatalf("not connected: %v", tt.Texts())
	}
	return a, tt, dir
}

// The screen keeps its shape at any window size, the conversation is beside it wherever there is room,
// and the computer's desktop picture behind it all takes no clicks.
func TestHomeLayout(t *testing.T) {
	a, tt, _ := connectedHome(t, true,
		protocol.WindowInfo{WindowID: 11, PID: 1, AppName: "Claude", BundleID: "com.anthropic.claudefordesktop", Title: "写方案"},
		protocol.WindowInfo{WindowID: 12, PID: 2, AppName: "Preview", BundleID: "com.apple.Preview", Title: "合同.pdf"})
	host := a.snapshot.Host.HostID
	var wall bytes.Buffer
	if err := jpeg.Encode(&wall, testPicture(320, 200), nil); err != nil {
		t.Fatal(err)
	}
	a.keepWallpaper(host, wall.Bytes(), ui.NewBitmap(testPicture(320, 200)))
	if !pump(t, tt, 5*time.Second, func() bool { return a.ambients[host] != nil && tt.HasText("合同.pdf") }) {
		t.Fatalf("no windows, or nothing behind: %v", tt.Texts())
	}
	for _, sz := range []struct {
		w, h int
		chat bool
	}{{1000, 668, true}, {1440, 860, true}, {1900, 1000, true}, {760, 600, false}} {
		tt.SetSize(sz.w, sz.h)
		tt.Advance(400 * time.Millisecond)
		pic, ok := tt.Find("屏幕预览")
		if got := pic.W / pic.H; !ok || got < 1.58 || got > 1.62 { // the fake's is 320 by 200
			t.Errorf("%v: the screen is %v, %.3f to 1", sz, pic, got)
		}
		chat, shown := tt.Find("打开会话")
		if shown != sz.chat || shown && (chat.X < pic.X+pic.W || chat.X+chat.W > float32(sz.w)) {
			t.Errorf("%v: the conversation is at %v (%v), the screen at %v", sz, chat, shown, pic)
		}
		if in, ok := tt.Find("进入桌面"); !ok || in.X+in.W > pic.X+pic.W || in.Y+in.H > pic.Y+pic.H {
			t.Errorf("%v: 进入桌面 at %v, off the screen at %v", sz, in, pic)
		}
		if win, ok := tt.Find("写方案"); !ok || win.Y < pic.Y+pic.H {
			t.Errorf("%v: the windows are at %v (%v), not under %v", sz, win, ok, pic)
		}
		saveSnap(t, tt, fmt.Sprintf("home_%d.png", sz.w))
	}
	tt.SetSize(1000, 668)
	tt.Advance(400 * time.Millisecond)

	// Seen here, what the computer copies isn't news on the tab.
	a.noteRemoteClipboard("npm run build")
	tt.Frame()
	if a.chatUnread != 0 || !tt.HasText("npm run build") {
		t.Errorf("%d unread: %v", a.chatUnread, tt.Texts())
	}
	if err := tt.Click("打开会话"); err != nil {
		t.Fatal(err)
	}
	if tt.Frame(); a.page != navChat || !tt.HasText("npm run build") {
		t.Errorf("打开会话 led to page %v: %v", a.page, tt.Texts())
	}
}

// A picture pasted into the box waits over it, goes with 发送 as it was, and copies back as it was.
func TestPasteAndCopyPicture(t *testing.T) {
	a, tt, dir := connectedHome(t, false)
	pic := pngOf(t, testPicture(900, 600))
	paste := func() {
		t.Helper()
		if err := tt.Click("发给电脑的文字"); err != nil {
			t.Fatal(err)
		}
		tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, pic))))
		tt.Key(ui.Cmd, ui.KeyV)
		tt.Frame()
	}
	paste()
	if !tt.HasText("要发的图片") || len(a.chatItems) != 0 {
		t.Fatalf("pasted, %d sent: %v", len(a.chatItems), tt.Texts())
	}
	saveSnap(t, tt, "paste_waiting.png")
	if err := tt.Click("去掉这张图片"); err != nil {
		t.Fatal(err)
	}
	if tt.Frame(); tt.HasText("要发的图片") {
		t.Fatal("the cross left it there")
	}

	paste()
	tt.Type("看这张")
	tt.Key(0, ui.KeyEnter)
	if !pump(t, tt, 8*time.Second, func() bool {
		return len(a.chatItems) == 2 && a.chatItems[0].state == chatDone && a.chatItems[1].state == chatDone && a.chatItems[0].image != nil
	}) {
		t.Fatalf("not sent: %+v", a.chatItems)
	}
	if a.chatItems[0].kind != chatFile || a.chatItems[1].text != "看这张" || a.chatDraft != "" || tt.HasText("要发的图片") {
		t.Errorf("sent %+v, left %q", a.chatItems, a.chatDraft)
	}
	got, _ := filepath.Glob(filepath.Join(dir, "*.png"))
	if len(got) != 1 {
		t.Fatalf("the computer got %v", got)
	}
	if b, _ := os.ReadFile(got[0]); !bytes.Equal(b, pic) {
		t.Errorf("the computer got another picture, %d bytes of %d", len(b), len(pic))
	}
	if left, _ := os.ReadDir(a.outboxDir()); len(left) != 0 {
		t.Errorf("left in the outbox: %v", left)
	}
	tt.Advance(400 * time.Millisecond)
	saveSnap(t, tt, "paste_sent.png")

	copied := func(what string) []byte {
		t.Helper()
		tt.SetClipboard("before")
		if err := tt.Click("拷贝"); err != nil {
			t.Fatal(err)
		}
		var b []byte
		if !pump(t, tt, 5*time.Second, func() bool {
			d := tt.ClipboardData()
			b, _ = d.Read(transfer.PNG)
			return len(b) > 0
		}) {
			t.Fatalf("%s: nothing copied", what)
		}
		return b
	}
	if !bytes.Equal(copied("sent"), pic) {
		t.Error("copied another picture than was pasted")
	}

	// Later runs have the small one kept with the message only.
	a.chatItems[0].full = nil
	if img, err := png.Decode(bytes.NewReader(copied("kept"))); err != nil || img.Bounds().Dx() >= 900 {
		t.Errorf("the kept one: %v", err)
	}

	// Text beside a picture (cells of a sheet) pastes as text, and files go at once.
	if err := tt.Click("发给电脑的文字"); err != nil {
		t.Fatal(err)
	}
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte("a1")), transfer.Bytes(transfer.PNG, pic))))
	tt.Key(ui.Cmd, ui.KeyV)
	if tt.Frame(); a.chatDraft != "a1" || tt.HasText("要发的图片") {
		t.Errorf("typed %q: %v", a.chatDraft, tt.Texts())
	}
	src := filepath.Join(t.TempDir(), "照片.png")
	if err := os.WriteFile(src, pic, 0o600); err != nil {
		t.Fatal(err)
	}
	files, err := transfer.FileData(src)
	if err != nil {
		t.Fatal(err)
	}
	tt.SetClipboardData(files)
	tt.Key(ui.Cmd, ui.KeyV)
	if !pump(t, tt, 8*time.Second, func() bool { return len(a.chatItems) == 3 && a.chatItems[2].state == chatDone }) {
		t.Fatalf("the file wasn't sent: %+v", a.chatItems)
	}
	if b, small := a.chatItems[2].pictureData(); small || !bytes.Equal(b, pic) || a.chatDraft != "a1" {
		t.Errorf("the file's own picture isn't the one copied (small %v), typed %q", small, a.chatDraft)
	}
}

// Pasted for a computer that is away, a picture waits in the outbox; taken back, it is gone from there.
func TestPastedPictureWaits(t *testing.T) {
	a, tt := deskWithAway(t, true)
	if err := tt.Click("发给电脑的文字"); err != nil {
		t.Fatal(err)
	}
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, pngOf(t, testPicture(90, 60))))))
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(a.chatItems) != 1 || a.chatItems[0].state != chatQueued || a.chatItems[0].hostID != "imac" {
		t.Fatalf("not waiting: %+v", a.chatItems)
	}
	if left, _ := os.ReadDir(a.outboxDir()); len(left) != 1 {
		t.Fatalf("the outbox has %v", left)
	}
	a.dropQueued(a.chatItems[0].id)
	if left, _ := os.ReadDir(a.outboxDir()); len(left) != 0 {
		t.Errorf("left in the outbox: %v", left)
	}
}

// Behind the page, white and black pictures alike are left dark enough for light text, and light enough
// for dark text.
func TestAmbientReads(t *testing.T) {
	for _, c := range []color.RGBA{{255, 255, 255, 255}, {0, 0, 0, 255}, {255, 220, 0, 255}, {0, 60, 255, 255}} {
		img := image.NewRGBA(image.Rect(0, 0, 32, 20))
		for i := 0; i < len(img.Pix); i += 4 {
			copy(img.Pix[i:], []byte{c.R, c.G, c.B, 255})
		}
		dark, light := washOut(img)
		lum := func(p color.RGBA) float64 {
			return (0.2126*float64(p.R) + 0.7152*float64(p.G) + 0.0722*float64(p.B)) / 255
		}
		if d, l := lum(dark.RGBAAt(160, 120)), lum(light.RGBAAt(160, 120)); d > 0.21 || l < 0.78 {
			t.Errorf("%v: %.2f behind light text, %.2f behind dark", c, d, l)
		}
	}
}

// Its terminals are beside its windows, some of them even where not all fit, and open with a click.
func TestHomeTerminals(t *testing.T) {
	for _, tc := range [][5]int{{1, 1, 4, 1, 1}, {9, 2, 2, 1, 1}, {9, 3, 8, 6, 2}, {0, 5, 4, 0, 4}, {5, 0, 4, 4, 0}, {1, 9, 4, 1, 3}} {
		if w, n := homeShare(tc[0], tc[1], tc[2]); w != tc[3] || n != tc[4] {
			t.Errorf("%d windows and %d terminals in %d places: %d and %d", tc[0], tc[1], tc[2], w, n)
		}
	}
	if got := lastLines("a\nb\n\n \n\nc\n\n  \n", 3); len(got) != 3 || got[0] != "b" || got[2] != "c" {
		t.Errorf("last lines %q", got)
	}

	a, tt := deskWithAway(t, true)
	if !tt.HasText("窗口 2") || !tt.HasText("终端 2") || !tt.HasText("一月 二月") {
		t.Fatalf("no terminals: %v", tt.Texts())
	}
	if err := tt.Click("整理照片"); err != nil {
		t.Fatal(err)
	}
	if tt.Frame(); a.page != navTerminals || a.awayTerm != "t1" {
		t.Errorf("led to page %v, terminal %q", a.page, a.awayTerm)
	}

	a, tt, _ = connectedHome(t, true)
	if err := a.conn.CreateTerm(protocol.TermCreateRequest{Title: "编译", Cols: 80, Rows: 24}); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 8*time.Second, func() bool { return tt.HasText("编译") && tt.HasText("终端 1") }) {
		t.Fatalf("the new terminal isn't there: %v", tt.Texts())
	}
	saveSnap(t, tt, "home_term.png")
	if err := tt.Click("编译"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 5*time.Second, func() bool { return a.page == navTerminals && a.activeTermID != "" }) {
		t.Errorf("led to page %v, terminal %q", a.page, a.activeTermID)
	}
}
