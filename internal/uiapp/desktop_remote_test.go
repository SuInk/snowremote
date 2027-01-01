package uiapp

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/discovery"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// fakeComputer is a computer for the tests: a few windows, a still and frames of one color, and
// the input it gets.
type fakeComputer struct {
	mu     sync.Mutex
	wins   []protocol.WindowInfo
	frame  []byte
	inputs []protocol.InputEvent
	delay  time.Duration // before a stream's first picture
}

func newFakeComputer(c color.RGBA, wins ...protocol.WindowInfo) *fakeComputer {
	img := image.NewRGBA(image.Rect(0, 0, 320, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 320; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80})
	return &fakeComputer{wins: wins, frame: buf.Bytes()}
}

func (f *fakeComputer) Permissions() platform.PermissionStatus {
	return platform.PermissionStatus{HasGUI: true, ScreenRecording: true, Accessibility: true}
}
func (f *fakeComputer) RequestPermissions() {}
func (f *fakeComputer) LockStatus() platform.ScreenLockStatus {
	return platform.ScreenLockStatus{}
}
func (f *fakeComputer) UnlockScreen(string, bool) (bool, error) { return true, nil }
func (f *fakeComputer) SetPreventSleep(bool) error              { return nil }
func (f *fakeComputer) ListWindows() ([]protocol.WindowInfo, error) {
	return slices.Clone(f.wins), nil
}
func (f *fakeComputer) FocusWindow(uint32) error                    { return nil }
func (f *fakeComputer) ResizeWindow(uint32, float64, float64) error { return nil }
func (f *fakeComputer) InjectInput(ev protocol.InputEvent) error {
	f.mu.Lock()
	f.inputs = append(f.inputs, ev)
	f.mu.Unlock()
	return nil
}
func (f *fakeComputer) WindowThumbnail(uint32, int) ([]byte, int, int, error) {
	return f.frame, 320, 200, nil
}
func (f *fakeComputer) ReadClipboard(last int64) (string, int64, bool) { return "", last, false }
func (f *fakeComputer) WriteClipboard(string) error                    { return nil }
func (f *fakeComputer) Close() error                                   { return nil }
func (f *fakeComputer) StartWindowStream(ctx context.Context, opts platform.StreamOptions, onFrame func(platform.CapturedFrame)) (platform.StreamController, error) {
	go func() {
		time.Sleep(f.delay)
		tk := time.NewTicker(40 * time.Millisecond)
		defer tk.Stop()
		for {
			onFrame(platform.CapturedFrame{Codec: protocol.CodecJPEG, WindowID: opts.WindowID, Width: 320, Height: 200,
				TimestampUs: uint64(time.Now().UnixMicro()), Data: f.frame})
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
			}
		}
	}()
	return fakeStreamCtrl{}, nil
}

type fakeStreamCtrl struct{}

func (fakeStreamCtrl) Update(platform.StreamOptions) {}

func (f *fakeComputer) got() []protocol.InputEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.inputs)
}

func startFakeHost(t *testing.T, plat platform.Provider) (*host.Server, string) {
	t.Helper()
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "886644", Platform: plat})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		srv.Shutdown()
	})
	return srv, fmt.Sprintf("127.0.0.1:%d", srv.Port())
}

func saveSnap(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("ANYREMOTE_DESKTOP_SNAP_DIR")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Log(err)
		return
	}
	defer f.Close()
	_ = png.Encode(f, tt.Image())
}

// TestDesktopAppsByComputer: on the desktop the 窗口 page lists the windows of the connected
// computer and of another trusted one, AI apps first and others once added; a window opens beside
// the sidebar and gets the mouse and keys as 0–1 coordinates; another computer's window opens by
// connecting to it.
func TestDesktopAppsByComputer(t *testing.T) {
	if testing.Short() {
		t.Skip("starts two hosts")
	}
	aPlat := newFakeComputer(color.RGBA{40, 90, 160, 255},
		protocol.WindowInfo{WindowID: 701, PID: 9001, AppName: "Antigravity", BundleID: "com.google.antigravity",
			Title: "anyremote — app.go", Bounds: protocol.Rect{X: 80, Y: 60, Width: 1600, Height: 1000}, Focused: true},
		protocol.WindowInfo{WindowID: 703, PID: 9003, AppName: "Preview", BundleID: "com.apple.Preview",
			Title: "plan.pdf", Bounds: protocol.Rect{X: 100, Y: 100, Width: 900, Height: 700}},
	)
	bPlat := newFakeComputer(color.RGBA{160, 70, 50, 255},
		protocol.WindowInfo{WindowID: 801, PID: 9101, AppName: "Claude", BundleID: "com.anthropic.claudefordesktop",
			Title: "Claude — Notes", Bounds: protocol.Rect{X: 0, Y: 0, Width: 1440, Height: 900}},
	)
	_, epA := startFakeHost(t, aPlat)
	srvB, epB := startFakeHost(t, bPlat)

	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	tt := ui.NewTesterWith(app.View, 1280, 820, ui.TesterOptions{Dark: true})
	bID := srvB.HostInfo().HostID
	listB := func() {
		// B is listed as found on the tailnet: discovery would find it so.
		app.discovered = []discovery.DiscoveredHost{{Host: protocol.HostInfo{HostID: bID, Hostname: "Studio", HasGUI: true},
			Endpoint: epB, Source: "tailscale", LastSeen: time.Now()}}
	}
	pump := func(d time.Duration, cond func() bool) bool {
		end := time.Now().Add(d)
		for time.Now().Before(end) {
			listB()
			tt.Frame()
			if cond() {
				return true
			}
			time.Sleep(15 * time.Millisecond)
		}
		listB()
		tt.Frame()
		return cond()
	}

	// B trusts this Mac once paired; then connect to A.
	trustOn(t, app, epA, "886644")
	trustOn(t, app, epB, "886644")
	app.connectToEndpoint(epB)
	if !pump(5*time.Second, func() bool { return app.conn != nil && app.snapshot.Host.HostID == bID }) {
		t.Fatalf("pairing with B failed: %v", tt.Texts())
	}
	app.disconnectRemote()
	app.connectToEndpoint(epA)
	app.page = navWindows
	if !pump(5*time.Second, func() bool { return tt.HasText("anyremote — app.go") && tt.HasText("Claude — Notes") }) {
		t.Fatalf("windows of both computers not listed: %v", tt.Texts())
	}
	if !tt.HasText("Studio") || !tt.HasText("已连接") {
		t.Fatalf("expected a section per computer: %v", tt.Texts())
	}
	saveSnap(t, tt, "desk_1_home.png")

	// 其他窗口 holds the rest, shown under the AI apps; adding Preview puts it on the page.
	if !tt.HasText("其他窗口") || !tt.HasText("plan.pdf") {
		t.Fatalf("其他窗口 should list Preview: %v", tt.Texts())
	}
	var preview protocol.AppEntry
	for _, a := range app.snapshot.Apps {
		if len(a.Windows) > 0 && a.Windows[0].WindowID == 703 {
			preview = a
		}
	}
	if preview.ID == "" || app.onHome(preview) {
		t.Fatalf("Preview should be off the page: %+v", preview)
	}
	tt.Scroll(700, 500, 0, 600)
	if err := tt.RightClick("plan.pdf"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(fmt.Sprintf("把「%s」加到首页", preview.Name)); err != nil {
		t.Fatalf("%v; menu: %v", err, tt.Menu())
	}
	if !app.onHome(preview) || !slices.Contains(app.settings.HomePinned, preview.ID) {
		t.Fatalf("Preview not added: %v", app.settings.HomePinned)
	}
	pump(300*time.Millisecond, func() bool { return false })
	saveSnap(t, tt, "desk_2_added.png")

	// Open A's AI window: it shows beside the sidebar. A can't send its sound, as Windows and Linux.
	app.localSoundOK = true
	aPlat.delay = 200 * time.Millisecond // a message would show until the first picture
	if err := tt.Click("anyremote — app.go"); err != nil {
		t.Fatal(err)
	}
	complaint := "" // the next picture takes it away: looked for in every frame
	watch := func() {
		if app.errorBanner != "" {
			complaint = app.errorBanner
		}
	}
	if !pump(4*time.Second, func() bool { watch(); return app.mode == modeWindowStream && app.streamBitmap != nil }) {
		t.Fatalf("window did not open: %v", tt.Texts())
	}
	// The numbers come up from the switch in the bar, with the computer's side of them. The computer's
	// row in the sidebar tells the delay too, but not after its name in one text.
	pill := func() {
		t.Helper()
		for _, s := range tt.Texts() {
			if strings.HasPrefix(s, app.connectedRoute()+" · ") && strings.Contains(s, " ms") && tt.Click(s) == nil {
				tt.Frame()
				return
			}
		}
		t.Fatalf("no delay in the picture's bar: %v", tt.Texts())
	}
	pill()
	if !pump(4*time.Second, func() bool { return app.settings.ShowStatsHUD && app.streamStats.Via != "" }) {
		t.Fatalf("the picture's numbers didn't come: on %v, %+v", app.settings.ShowStatsHUD, app.streamStats)
	}
	tt.Frame()
	saveSnap(t, tt, "stream-stats.png")
	if st := app.streamStats; st.HostIP == "" || st.ClientIP == "" || st.Codec != "jpeg" || st.System == "" || !st.Sealed {
		t.Errorf("the picture's numbers: %+v", st)
	}
	if !tt.HasText("丢包率") || !tt.HasText("采集方式") && app.streamStats.Capture != "" {
		t.Errorf("the numbers aren't shown: %v", tt.Texts())
	}
	app.settings.ShowStatsHUD = false
	tt.Frame()

	pump(300*time.Millisecond, func() bool { watch(); return false })
	if complaint != "" {
		t.Fatalf("opening a window complains: %q", complaint)
	}
	if !tt.HasText("返回电脑") || !tt.HasText("Antigravity") {
		t.Fatalf("expected the sidebar and the window's bar: %v", tt.Texts())
	}
	saveSnap(t, tt, "desk_3_stream.png")

	r, ok := tt.Find("远端窗口画面")
	if !ok {
		t.Fatalf("no picture: %v", tt.Texts())
	}
	// The frame is 16:10 and contained: aim at its middle and at a point a quarter in.
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	tt.Move(cx, cy)
	tt.Frame()
	tt.ClickAt(cx, cy)
	tt.Frame()
	tt.PressButton(1, cx, cy)
	tt.ReleaseButton(1, cx, cy)
	tt.Frame()
	tt.Wheel(cx, cy, 0, 40)
	tt.Frame()
	tt.Pinch(cx, cy, 1.2)
	tt.Frame()
	tt.Pinch(cx, cy, 0.8)
	tt.Frame()
	wantCount := 13
	if localOS == "darwin" {
		tt.Key(0, ui.KeyBack)
		tt.Frame()
		tt.Key(0, ui.KeyForward)
		tt.Frame()
		wantCount += 2
	}
	tt.Key(ui.Super, ui.KeyK)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Compose("ni", 2)
	tt.Frame()
	tt.Type("你好")
	tt.Frame()
	tt.Command("copy")
	tt.Frame()
	tt.TypeKey(0, ui.KeyA, "a")
	tt.Frame()

	// Super is the Windows key between two PCs, Command on a Mac.
	super := "cmd"
	if localOS != "darwin" && pcKeys(app.snapshot.Host.OS) {
		super = "win"
	}
	want := map[string]bool{}
	if !pump(3*time.Second, func() bool {
		for _, ev := range aPlat.got() {
			if ev.WindowID != 701 {
				continue
			}
			switch {
			case ev.Kind == protocol.InputMouseMove && near(ev.RX, 0.5) && near(ev.RY, 0.5):
				want["move"] = true
			case ev.Kind == protocol.InputMouseDown && ev.Button == 0 && ev.ClickCount == 1 && near(ev.RX, 0.5):
				want["down"] = true
			case ev.Kind == protocol.InputMouseUp && ev.Button == 0:
				want["up"] = true
			case ev.Kind == protocol.InputMouseDown && ev.Button == 1:
				want["right"] = true
			case ev.Kind == protocol.InputMouseScroll && ev.DeltaY < 0:
				want["scroll"] = true
			case ev.Kind == protocol.InputKeyShortcut && (ev.Key == "left" || ev.Key == "right") && slices.Equal(ev.Modifiers, []string{"alt"}):
				want[ev.Key] = true
			case ev.Kind == protocol.InputKeyShortcut && (ev.Key == "bracketleft" || ev.Key == "bracketright") && slices.Equal(ev.Modifiers, []string{"cmd"}):
				want[ev.Key] = true
			case ev.Kind == protocol.InputKeyShortcut && (ev.Key == "equal" || ev.Key == "minus") && slices.Equal(ev.Modifiers, []string{"cmd"}):
				want[ev.Key] = true
			case ev.Kind == protocol.InputKeyShortcut && ev.Key == "k" && slices.Equal(ev.Modifiers, []string{super}):
				want["super+k"] = true
			case ev.Kind == protocol.InputKeyDown && ev.Key == "enter":
				want["enter"] = true
			case ev.Kind == protocol.InputKeyUp && ev.Key == "enter":
				want["enterUp"] = true
			case ev.Kind == protocol.InputIMEText && ev.Text == "你好":
				want["text"] = true
			case ev.Kind == protocol.InputKeyShortcut && ev.Key == "c":
				want["copy"] = true
			case ev.Kind == protocol.InputIMEText && ev.Text == "a":
				want["typed"] = true
			}
		}
		return len(want) == wantCount
	}) {
		t.Fatalf("input not delivered as expected: got %v; events %+v", want, aPlat.got())
	}
	for _, ev := range aPlat.got() {
		if ev.Kind == protocol.InputIMEText && ev.Text == "ni" {
			t.Fatalf("the composition was sent before it was committed")
		}
		if ev.Key == "a" {
			t.Fatalf("a typed letter went as a key too: %+v", ev)
		}
	}

	// Back to the list, then open B's window: this app connects to B and opens it.
	if err := tt.Click("返回电脑"); err != nil {
		t.Fatal(err)
	}
	if !pump(2*time.Second, func() bool { return app.mode != modeWindowStream && tt.HasText("Claude — Notes") }) {
		t.Fatalf("not back on the list: %v", tt.Texts())
	}
	if err := tt.Click("Claude — Notes"); err != nil {
		t.Fatal(err)
	}
	if !pump(6*time.Second, func() bool {
		return app.conn != nil && app.snapshot.Host.HostID == bID && app.mode == modeWindowStream &&
			app.activeWindow != nil && app.activeWindow.WindowID == 801
	}) {
		t.Fatalf("B's window did not open: host %q mode %v texts %v", app.snapshot.Host.HostID, app.mode, tt.Texts())
	}
	saveSnap(t, tt, "desk_4_other_computer.png")
}

func near(v, want float64) bool { return v > want-0.03 && v < want+0.03 }

func TestDesktopKeyMapping(t *testing.T) {
	for k, want := range map[ui.Key]string{ui.KeyEnter: "enter", ui.KeyF5: "f5", ui.KeyPageDown: "pagedown", ui.KeyLeft: "left"} {
		if got, ok := specialKeyName(k); !ok || got != want {
			t.Errorf("specialKeyName(%v) = %q, %v; want %q", k, got, ok, want)
		}
	}
	for k, want := range map[ui.Key]string{ui.KeyK: "k", ui.Key7: "7", ui.KeySlash: "slash", ui.KeySpace: "space"} {
		if got, ok := charKeyName(k); !ok || got != want {
			t.Errorf("charKeyName(%v) = %q, %v; want %q", k, got, ok, want)
		}
	}
	if _, ok := specialKeyName(ui.KeyA); ok {
		t.Error("a letter is not a special key")
	}
	if got := modNames(ui.Super|ui.Shift, false); !slices.Equal(got, []string{"cmd", "shift"}) {
		t.Errorf("modNames = %v", got)
	}
	if got := modNames(ui.Ctrl, true); !slices.Equal(got, []string{"cmd"}) {
		t.Errorf("swapped modNames = %v", got)
	}
	if dx, dy := remoteScroll(0, 10, 1, false); dx != 0 || dy != -10 {
		t.Errorf("remoteScroll = %v, %v", dx, dy)
	}
	if _, dy := remoteScroll(0, 10, 2, true); dy != 20 {
		t.Errorf("inverted remoteScroll = %v", dy)
	}
}

func TestOnHome(t *testing.T) {
	a := &App{configDir: t.TempDir()}
	ai := protocol.AppEntry{ID: "claude", Category: protocol.CategoryAICoding}
	other := protocol.AppEntry{ID: "preview", Category: protocol.CategoryGeneral}
	term := protocol.AppEntry{ID: "iterm", Category: protocol.CategoryTerminal}
	if !a.onHome(ai) || a.onHome(other) || a.onHome(term) {
		t.Fatal("default: AI apps only")
	}
	a.setOnHome(ai, false)
	a.setOnHome(other, true)
	if a.onHome(ai) || !a.onHome(other) {
		t.Fatalf("after changes: pinned %v hidden %v", a.settings.HomePinned, a.settings.HomeHidden)
	}
	a.setOnHome(ai, true)
	a.setOnHome(other, false)
	if !a.onHome(ai) || a.onHome(other) || len(a.settings.HomePinned)+len(a.settings.HomeHidden) != 0 {
		t.Fatalf("back to default: pinned %v hidden %v", a.settings.HomePinned, a.settings.HomeHidden)
	}
}
