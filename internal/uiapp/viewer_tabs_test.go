package uiapp

import (
	"image"
	"image/color"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// fakeDesktop is a fakeComputer with a screen to stream whole.
type fakeDesktop struct{ *fakeComputer }

const fakeScreen = protocol.DisplayStreamFlag | 1

func (fakeDesktop) ListDisplays() ([]protocol.DisplayInfo, error) {
	return []protocol.DisplayInfo{{DisplayID: fakeScreen, Name: "Built-in", Main: true, Bounds: protocol.Rect{Width: 1440, Height: 900}}}, nil
}

// The decoder's buffers are written again: a picture kept must not change with them.
func TestCopyFrame(t *testing.T) {
	rgba := image.NewRGBA(image.Rect(0, 0, 2, 2))
	yuv := &ui.YUVImage{Format: ui.NV12, Width: 2, Height: 2, Planes: [3][]byte{make([]byte, 4), make([]byte, 2)}, Strides: [3]int{2, 2}}
	keptRGBA, keptYUV := copyFrame(rgba).(*image.RGBA), copyFrame(yuv).(*ui.YUVImage)
	rgba.Pix[0], yuv.Planes[0][0], yuv.Planes[1][0] = 9, 9, 9
	if keptRGBA.Pix[0] != 0 || keptYUV.Planes[0][0] != 0 || keptYUV.Planes[1][0] != 0 {
		t.Fatal("the kept picture changed with the decoder's buffer")
	}
}

// A viewer of the whole desktop takes the computer's windows as tabs: + adds one and shows it, a
// click goes back, input goes to the one shown, × takes it away, and the last has none.
func TestViewerTabs(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a host")
	}
	plat := fakeDesktop{newFakeComputer(color.RGBA{40, 90, 160, 255},
		protocol.WindowInfo{WindowID: 701, PID: 9001, AppName: "Safari", BundleID: "com.apple.Safari", Title: "SnowRemote — 首页", Bounds: protocol.Rect{Width: 1600, Height: 1000}},
		protocol.WindowInfo{WindowID: 702, PID: 9002, AppName: "Preview", BundleID: "com.apple.Preview", Title: "plan.pdf", Bounds: protocol.Rect{Width: 900, Height: 700}})}
	_, ep := startFakeHost(t, plat)
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.cleanup)
	tt := ui.NewTesterWith(app.View, 1000, 600, ui.TesterOptions{Dark: true})
	tt.SetScale(2)
	trustOn(t, app, ep, "886644")
	app.connectToEndpoint(ep)
	if !pump(t, tt, 5*time.Second, func() bool {
		_, ok := app.viewerSource(protocol.WindowInfo{WindowID: 702})
		return app.conn != nil && ok && len(app.snapshot.Displays) == 1
	}) {
		t.Fatalf("not connected: %+v", app.snapshot)
	}
	app.viewer, app.sideHidden = true, true
	app.openDisplay(app.snapshot.Displays[0])
	shows := func(id uint32, tabs ...uint32) {
		t.Helper()
		if !pump(t, tt, 5*time.Second, func() bool {
			return app.streamBitmap != nil && app.activeWindow != nil && app.activeWindow.WindowID == id
		}) {
			t.Fatalf("no picture of %d; texts: %v", id, tt.Texts())
		}
		var got []uint32
		for _, w := range app.viewerTabs {
			got = append(got, w.WindowID)
		}
		if !slices.Equal(got, tabs) || app.viewerTabs[app.viewerTab].WindowID != id {
			t.Fatalf("tabs %v, open %d; want %v, open %d", got, app.viewerTab, tabs, id)
		}
	}
	add := func(name string) {
		t.Helper()
		if err := tt.Click("新标签页"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(name); err != nil {
			if err2 := tt.ChooseMenuItem("其他窗口", name); err2 != nil {
				t.Fatalf("%v; menu: %v", err, tt.Menu())
			}
		}
	}
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatalf("%v; texts: %v", err, tt.Texts())
		}
	}
	var safari, preview string
	for _, w := range plat.wins {
		win, _ := app.viewerSource(w)
		if w.WindowID == 701 {
			safari = app.viewerTabName(win)
		} else {
			preview = app.viewerTabName(win)
		}
	}

	// apart checks the tabs and what follows them run left to right, none over another.
	apart := func() {
		t.Helper()
		end := float32(0)
		check := func(info ui.AccessInfo) {
			t.Helper()
			if r := info.Bounds; r.X < end || r.X+r.W > 720 {
				t.Errorf("%q at %v, after %v", info.Name, r, end)
			}
			end = info.Bounds.X + info.Bounds.W
		}
		tabs := 0
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleTab {
				tabs++
				check(info)
			}
		}
		if tabs != len(app.viewerTabs) {
			t.Errorf("%d tabs drawn of %d", tabs, len(app.viewerTabs))
		}
		for _, name := range []string{"新标签页", app.connectedRoute() + " · " + app.frameRateText(), "快捷键", "传文件", "更多"} {
			info, ok := tt.Access(name)
			if !ok {
				t.Fatalf("no %q", name)
			}
			check(info)
		}
	}

	shows(fakeScreen, fakeScreen)
	if _, ok := tt.Access("关闭标签页 整个桌面"); ok {
		t.Fatal("the only tab can be closed")
	}
	snap(t, tt, "viewer_tabs_1.png")
	add(safari)
	shows(701, fakeScreen, 701)
	add(preview)
	shows(702, fakeScreen, 701, 702)
	snap(t, tt, "viewer_tabs_3.png")
	tt.SetSize(720, 600)
	pump(t, tt, 200*time.Millisecond, func() bool { return false })
	snap(t, tt, "viewer_tabs_3_narrow.png")
	apart()
	tt.SetSize(1000, 600)
	pump(t, tt, 200*time.Millisecond, func() bool { return false }) // the bar's words follow its width a frame later

	// Back to the desktop: its last picture stands there until a new one comes, and takes no input;
	// then what is typed goes there.
	click("整个桌面")
	still := app.viewerStills[fakeScreen]
	if still == nil {
		t.Fatal("the desktop's last picture was not kept")
	}
	if w, h := still.Size(); w != 320 || h != 200 {
		t.Fatalf("kept a picture of %d×%d", w, h)
	}
	_ = app.conn.StopWindowStream() // hold the new ones back
	pump(t, tt, 300*time.Millisecond, func() bool { return false })
	app.streamBitmap, app.viewerStills = nil, map[uint32]*ui.Bitmap{fakeScreen: still}
	tt.Frame()
	if !tt.HasText("正在更新画面…") {
		t.Fatalf("the last picture is not shown: %v", tt.Texts())
	}
	snap(t, tt, "viewer_tabs_still.png")
	before := len(plat.got())
	pic, _ := tt.Find("远端窗口画面")
	tt.ClickAt(pic.X+pic.W/2, pic.Y+pic.H/2)
	pump(t, tt, 200*time.Millisecond, func() bool { return false })
	if n := len(plat.got()); n != before {
		t.Fatalf("a click on the last picture was sent: %+v", plat.got()[before:])
	}
	_ = app.conn.StartWindowStreamEx(fakeScreen, 30, 0, 80, false, false)
	shows(fakeScreen, fakeScreen, 701, 702)
	r, _ := tt.Find("远端窗口画面")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if !pump(t, tt, 3*time.Second, func() bool {
		return slices.ContainsFunc(plat.got(), func(ev protocol.InputEvent) bool {
			return ev.Kind == protocol.InputMouseDown && ev.WindowID == fakeScreen
		})
	}) {
		t.Fatalf("the click did not go to the desktop: %+v", plat.got())
	}

	// A tab of a window that has one goes to it.
	add(safari)
	shows(701, fakeScreen, 701, 702)
	// The open one closed gives way to the next; one before the open one leaves it open.
	click("关闭标签页 " + safari)
	shows(702, fakeScreen, 702)
	if err := tt.RightClick("整个桌面"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("关闭标签页"); err != nil {
		t.Fatalf("%v; menu: %v", err, tt.Menu())
	}
	shows(702, 702)
	if len(app.viewerStills) != 0 {
		t.Fatalf("pictures of closed tabs kept: %d", len(app.viewerStills))
	}

	// A window closed on the computer: its tab goes when chosen.
	app.viewerTabs = append(app.viewerTabs, protocol.WindowInfo{WindowID: 999, AppName: "Gone"})
	tt.Frame()
	click("Gone")
	shows(702, 702)

	// No more than fit, and all inside the narrowest bar.
	for i := range viewerTabsMax - 1 {
		app.viewerTabs = append(app.viewerTabs, protocol.WindowInfo{WindowID: uint32(800 + i), AppName: "App", Title: "a long title"})
	}
	app.settings.ViewOnly, app.rttMs = true, 1234
	tt.SetSize(720, 600)
	for range 3 {
		tt.Frame()
	}
	pump(t, tt, 600*time.Millisecond, func() bool { return false })
	snap(t, tt, "viewer_tabs_full.png")
	apart()
	// Nor where the rest of the bar is wider, as in other fonts: the tabs give way.
	app.rttMs = 12345678901
	for range 3 {
		tt.Frame()
	}
	snap(t, tt, "viewer_tabs_wide_text.png")
	apart()
	app.rttMs = 1234
	if app.showViewerTab(protocol.WindowInfo{WindowID: 701}); len(app.viewerTabs) != viewerTabsMax {
		t.Fatalf("%d tabs", len(app.viewerTabs))
	}
}

func TestJPEGFrameReuse(t *testing.T) {
	a := &App{}
	img := image.NewRGBA(image.Rect(0, 0, 17, 13))
	img.SetRGBA(1, 2, color.RGBA{R: 200, A: 255})
	a.showJPEG(img)
	first := a.streamFrame.(*jpegFrame)
	saved := copyFrame(first).(*image.RGBA)
	img.SetRGBA(1, 2, color.RGBA{G: 150, A: 255})
	a.showJPEG(img)
	if a.streamFrame != first || first.RGBAAt(1, 2).G != 150 || saved.RGBAAt(1, 2).R != 200 {
		t.Fatal("JPEG update must reuse the live buffer and preserve the saved tab")
	}
	a.showJPEG(image.NewGray(image.Rect(1, 1, 5, 4)))
	if w, h := a.streamBitmap.Size(); w != 4 || h != 3 || a.streamFrame == first {
		t.Fatal("JPEG resize kept the old buffer")
	}
	hardware := image.NewRGBA(img.Bounds())
	a.streamFrame = hardware
	a.showJPEG(img)
	if hardware.RGBAAt(1, 2).G != 0 {
		t.Fatal("JPEG update overwrote a decoder-owned buffer")
	}
}
