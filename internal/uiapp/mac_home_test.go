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
	if !pump(t, tt, 5*time.Second, func() bool { return a.ambients[host] != nil }) {
		t.Fatalf("nothing behind: %v", tt.Texts())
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
		if shown && (pic.Y > pageBarH+homePad+44 || pic.Y < pageBarH) { // level with the conversation
			t.Errorf("%v: the screen is at %v, not at the top", sz, pic)
		}
		if tt.HasText("写方案") || tt.HasText("常用窗口") || tt.HasText("活动终端") {
			t.Errorf("%v: terminals or windows shown on home page: %v", sz, tt.Texts())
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

// Its terminals are under the picture, its windows on their own page only, and a click opens one.
func TestHomeTerminals(t *testing.T) {
	if got := lastLines("a\nb\n\n \n\nc\n\n  \n", 3); len(got) != 3 || got[0] != "b" || got[2] != "c" {
		t.Errorf("last lines %q", got)
	}

	a, tt := deskWithAway(t, true)
	if !tt.HasText("上次开着的终端") || !tt.HasText("一月 二月") || tt.HasText("菜谱") {
		t.Fatalf("no terminals: %v", tt.Texts())
	}
	if err := tt.Click("整理照片"); err != nil {
		t.Fatal(err)
	}
	if tt.Frame(); a.page != navTerminals || a.awayTerm != "t1" {
		t.Errorf("led to page %v, terminal %q", a.page, a.awayTerm)
	}

	a, tt, _ = connectedHome(t, true)
	tt.SetSize(1360, 760)
	a.addSideTab(sideTabTerm)
	if err := a.conn.CreateTerm(protocol.TermCreateRequest{Title: "编译", Cols: 80, Rows: 24}); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 8*time.Second, func() bool { return tt.HasText("编译") }) {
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

// The conversation's edge drags, and past the narrowest closes it; the bar opens it again as it was.
func TestHomeChatSide(t *testing.T) {
	a, tt, _ := connectedHome(t, true)
	tt.SetSize(1300, 760)
	tt.Advance(400 * time.Millisecond)
	side := func() float32 { return 1300 - homePad - a.homeChatW } // where the conversation begins
	drag := func(to ...float32) {
		from := side() - homeGap/2
		tt.Move(from, 400)
		tt.Frame()
		tt.Press(from, 400)
		tt.Frame()
		for _, x := range to {
			tt.Move(x, 400)
			tt.Frame()
			tt.Frame()
		}
	}
	drop := func(x float32) { tt.Release(x, 400); tt.Frame(); tt.Frame() }

	was := a.homeChatW
	from := side() - homeGap/2
	tt.Move(from, 400)
	tt.Frame()
	if tt.Cursor() != ui.CursorResizeEW {
		t.Fatalf("no resize cursor over the edge: %v", tt.Cursor())
	}
	drag(from-20, from-60)
	saveSnap(t, tt, "home_side_wide.png")
	drop(from - 60)
	if a.homeChatW != was+60 || loadUserSettings(a.configDir).HomeChatWidth != was+60 {
		t.Fatalf("dragged from %v to %v, saved %v", was, a.homeChatW, loadUserSettings(a.configDir).HomeChatWidth)
	}
	wide := a.homeChatW

	// Past the narrowest it stops, then closes; the same drag brings it back.
	drag(1300 - homePad - homeChatTuck - 30)
	if a.homeChatW != homeChatMin {
		t.Errorf("narrowest %v", a.homeChatW)
	}
	tt.Move(1280, 400)
	tt.Frame()
	tt.Frame()
	if a.homeChat || tt.HasText("打开会话") {
		t.Error("dragged to the window's edge, it still shows")
	}
	tt.Move(900, 400)
	tt.Frame()
	tt.Frame()
	if !a.homeChat {
		t.Error("the same drag doesn't bring it back")
	}
	tt.Move(1285, 400)
	tt.Frame()
	drop(1285)
	if a.homeChat || !loadUserSettings(a.configDir).HomeChatHidden {
		t.Fatal("not closed")
	}
	tt.Advance(400 * time.Millisecond)
	saveSnap(t, tt, "home_side_closed.png")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
	}
	click("显示会话")
	if !a.homeChat || a.homeChatW != wide || tt.HasText("显示会话") {
		t.Errorf("opened again: %v, %v wide; it was %v", a.homeChat, a.homeChatW, wide)
	}
	click("收起会话")
	if a.homeChat {
		t.Error("sidebar.right toggle doesn't close it")
	}
	click("显示会话")
	edge := side() - homeGap/2
	tt.ClickAt(edge, 400)
	tt.ClickAt(edge, 400)
	tt.Frame()
	tt.Frame()
	if a.homeChatW != was {
		t.Errorf("double clicked: %v wide, usually %v", a.homeChatW, was)
	}

	// Antigravity-style multi-tab right drawer: clicking + opens a new launcher tab alongside 会话.
	tt.SetSize(1440, 860)
	click("新建右侧标签页")
	if len(a.homeSideTabs) != 2 || a.activeSideTabKind() != sideTabLauncher {
		t.Fatalf("new tab didn't open: tabs=%+v active=%d", a.homeSideTabs, a.homeSideActive)
	}
	saveSnap(t, tt, "home_tabs_launcher_1440.png")
	a.activeSideTab().kind = sideTabTerm
	tt.Frame()
	saveSnap(t, tt, "home_tabs_multi_1440.png")
	a.closeSideTab(a.homeSideActive)
	tt.Frame()
	if len(a.homeSideTabs) != 1 || a.activeSideTabKind() != sideTabChat {
		t.Fatalf("closing second tab didn't restore 会话: tabs=%+v active=%d", a.homeSideTabs, a.homeSideActive)
	}
}
