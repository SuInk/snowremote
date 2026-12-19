package uiapp_test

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
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
	"anyremote/internal/uiapp"
)

type recordingDesktopProvider struct {
	mu          sync.Mutex
	inputs      []protocol.InputEvent
	resizes     [][2]float64
	focusedWins []uint32
	clipboard   string
	winW        int
	winH        int
	wideJPEG    []byte
	tallJPEG    []byte
}

func newRecordingDesktopProvider(t *testing.T) *recordingDesktopProvider {
	t.Helper()

	encodeImg := func(img *image.RGBA) []byte {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 88}); err != nil {
			fb := image.NewRGBA(image.Rect(0, 0, 400, 400))
			fb.Set(0, 0, color.RGBA{R: 30, G: 32, B: 36, A: 255})
			_ = jpeg.Encode(&buf, fb, nil)
		}
		return buf.Bytes()
	}

	// 1. Standard Wide Desktop IDE Frame (1600×1000)
	wideImg := ui.Render(func(c *ui.Context) {
		c.SetTheme(ui.DarkTheme())
		th := c.Theme()
		ui.Row(c).Fill().Background(ui.Hex("#1E1F22")).Children(func() {
			ui.Column(c).Width(185).FillHeight().Padding(14).Gap(8).Background(ui.Hex("#25262A")).Children(func() {
				ui.Text(c, "EXPLORER").FontSize(11).Bold().TextColor(th.TextMuted)
				ui.Text(c, "mobile_ux.go").FontSize(13).TextColor(ui.RGB(88, 166, 255))
				ui.Text(c, "app.go").FontSize(13)
				ui.Text(c, "abr.go").FontSize(13)
			})
			ui.Column(c).Grow(1).FillHeight().Padding(18).Gap(9).Children(func() {
				ui.Text(c, "Antigravity — Desktop Window (1600×1000)").FontSize(15).Bold()
				ui.Divider(c)
				ui.Text(c, "func renderHandheldConsole(c *ui.Context) {").FontSize(14)
				ui.Text(c, "    // Edge-to-edge top video + Lower thumb trackpad & scroll strip!").FontSize(13.5).TextColor(ui.RGB(120, 210, 145))
				ui.Text(c, "}").FontSize(14)
			})
		})
	}, 800, 500, 2.0)

	// 2. Reflowed Portrait Mobile-Sized Desktop Window Frame (500×820 — crisp readable mobile chat/code!)
	tallImg := ui.Render(func(c *ui.Context) {
		c.SetTheme(ui.DarkTheme())
		th := c.Theme()
		ui.Column(c).Fill().Padding(18).Gap(12).Background(ui.Hex("#1E1F22")).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Antigravity Agent").FontSize(16).Bold().Grow(1)
				ui.Text(c, "500×820 竖屏重排").FontSize(11.5).TextColor(ui.RGB(88, 166, 255))
			})
			ui.Divider(c)
			ui.Column(c).FillWidth().Padding(12).Radius(10).Background(ui.Hex("#27292E")).Gap(6).Children(func() {
				ui.Text(c, "User").FontSize(11.5).Bold().TextColor(th.TextMuted)
				ui.Text(c, "帮我把远程控制改成完全适配手机单手操作的布局").FontSize(14)
			})
			ui.Column(c).FillWidth().Padding(12).Radius(10).Background(ui.Hex("#222C26")).Gap(6).Children(func() {
				ui.Text(c, "Antigravity").FontSize(11.5).Bold().TextColor(ui.RGB(120, 210, 145))
				ui.Text(c, "已自动重排为手机竖屏满屏比例：文字放大清晰、零上下黑边，支持单指直接点击与上下自然滑屏滚动；退出时自动还原电脑原始窗口大小。").FontSize(14)
			})
		})
	}, 500, 820, 2.0)

	return &recordingDesktopProvider{
		winW:     1600,
		winH:     1000,
		wideJPEG: encodeImg(wideImg),
		tallJPEG: encodeImg(tallImg),
	}
}

func (r *recordingDesktopProvider) Permissions() platform.PermissionStatus {
	return platform.PermissionStatus{HasGUI: true, ScreenRecording: true, Accessibility: true}
}

func (r *recordingDesktopProvider) RequestPermissions() {}

func (r *recordingDesktopProvider) LockStatus() platform.ScreenLockStatus {
	return platform.ScreenLockStatus{CanUnlock: true, ScreenLocked: false, LoginUser: "tester"}
}

func (r *recordingDesktopProvider) UnlockScreen(password string, verifyOnly bool) (bool, error) {
	return true, nil
}

func (r *recordingDesktopProvider) SetPreventSleep(enable bool) error {
	return nil
}

func (r *recordingDesktopProvider) ListWindows() ([]protocol.WindowInfo, error) {
	r.mu.Lock()
	w, h := float64(r.winW), float64(r.winH)
	r.mu.Unlock()
	return []protocol.WindowInfo{
		{
			WindowID: 701,
			PID:      9001,
			AppName:  "Antigravity",
			BundleID: "com.google.antigravity",
			Title:    "anyremote — mobile_ux.go",
			Bounds:   protocol.Rect{X: 80, Y: 60, Width: w, Height: h},
			Focused:  true,
		},
		{
			WindowID: 702,
			PID:      9002,
			AppName:  "Claude",
			BundleID: "com.anthropic.claudefordesktop",
			Title:    "Claude — Mobile Architecture",
			Bounds:   protocol.Rect{X: 140, Y: 100, Width: 1440, Height: 900},
		},
	}, nil
}

// WindowThumbnail answers a small grey still for any window.
func (r *recordingDesktopProvider) WindowThumbnail(windowID uint32, maxWidth int) ([]byte, int, int, error) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 40))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), 64, 40, nil
}

func (r *recordingDesktopProvider) FocusWindow(windowID uint32) error {
	r.mu.Lock()
	r.focusedWins = append(r.focusedWins, windowID)
	r.mu.Unlock()
	return nil
}

func (r *recordingDesktopProvider) ResizeWindow(windowID uint32, width, height float64) error {
	r.mu.Lock()
	r.resizes = append(r.resizes, [2]float64{width, height})
	r.winW = int(width)
	r.winH = int(height)
	r.mu.Unlock()
	return nil
}

func (r *recordingDesktopProvider) StartWindowStream(ctx context.Context, opts platform.StreamOptions, onFrame func(platform.CapturedFrame)) (platform.StreamController, error) {
	go func() {
		send := func() {
			r.mu.Lock()
			w, h := r.winW, r.winH
			data := r.wideJPEG
			if h > w {
				data = r.tallJPEG
			}
			r.mu.Unlock()
			onFrame(platform.CapturedFrame{
				Codec:       protocol.CodecJPEG,
				WindowID:    opts.WindowID,
				Width:       uint32(w),
				Height:      uint32(h),
				TimestampUs: uint64(time.Now().UnixMicro()),
				Data:        data,
			})
		}
		send()
		tk := time.NewTicker(35 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
				send()
			}
		}
	}()
	return nopStreamCtrl{}, nil
}

type nopStreamCtrl struct{}

func (nopStreamCtrl) Update(platform.StreamOptions) {}

func (r *recordingDesktopProvider) InjectInput(ev protocol.InputEvent) error {
	r.mu.Lock()
	r.inputs = append(r.inputs, ev)
	r.mu.Unlock()
	return nil
}

func (r *recordingDesktopProvider) ReadClipboard(lastChange int64) (string, int64, bool) {
	return "", lastChange, false
}

func (r *recordingDesktopProvider) WriteClipboard(text string) error {
	r.mu.Lock()
	r.clipboard = text
	r.mu.Unlock()
	return nil
}

func (r *recordingDesktopProvider) Close() error { return nil }

func (r *recordingDesktopProvider) snapshotInputs() []protocol.InputEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]protocol.InputEvent, len(r.inputs))
	copy(out, r.inputs)
	return out
}

func (r *recordingDesktopProvider) snapshotResizes() [][2]float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([][2]float64, len(r.resizes))
	copy(out, r.resizes)
	return out
}

func savePNGIfRequested(t *testing.T, dir, name string, img image.Image) {
	t.Helper()
	if dir == "" || img == nil {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode %s: %v", name, err)
	}
}

func pumpMobileUntil(t *testing.T, tt *ui.Tester, timeout time.Duration, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		tt.Advance(25 * time.Millisecond)
		tt.Frame()
		if cond() {
			return true
		}
		time.Sleep(15 * time.Millisecond)
	}
	return false
}

func TestMobileClientControllingDesktopHostEndToEnd(t *testing.T) {
	snapDir := os.Getenv("ANYREMOTE_MOBILE_SNAP_DIR")

	spy := newRecordingDesktopProvider(t)
	srv, err := host.NewServer(host.Config{
		ListenAddr: "127.0.0.1:0",
		ConfigDir:  t.TempDir(),
		FixedPIN:   "886644",
		Advertise:  false,
		Platform:   spy,
	})
	if err != nil {
		t.Fatalf("host.NewServer: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("srv.Start: %v", err)
	}
	defer srv.Shutdown()

	hostEndpoint := fmt.Sprintf("127.0.0.1:%d", srv.Port())

	// The host trusts this phone already (as one on its account would be): the app sends no code.
	phoneDir := t.TempDir()
	phoneStore, err := auth.LoadOrCreateStore(phoneDir, "")
	if err != nil {
		t.Fatal(err)
	}
	pre, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: hostEndpoint, PIN: "886644", Store: phoneStore, ForceTCP: true})
	if err != nil {
		t.Fatalf("trust the phone: %v", err)
	}
	_ = pre.Close()

	app, err := uiapp.New(uiapp.Options{
		AutoStartLocalHost: false,
		SimulateMobile:     true,
		ConfigDir:          phoneDir,
		InitialEndpoint:    hostEndpoint,
	})
	if err != nil {
		t.Fatalf("uiapp.New mobile: %v", err)
	}

	tt := ui.NewTesterWith(app.View, 412, 868, ui.TesterOptions{Dark: true})
	tt.SetScale(2.0)
	tt.SetInsets(50, 0, 28, 0)

	// 1. Connect to the computer, which trusts the phone already.
	app.ConnectTo(hostEndpoint)
	if !pumpMobileUntil(t, tt, 4*time.Second, func() bool {
		return tt.HasText("窗口") && tt.HasText("终端") && tt.HasText("电脑") && !tt.HasText("变更")
	}) {
		t.Fatalf("mobile native shell did not load; texts: %v", tt.Texts())
	}
	if err := tt.Click("窗口"); err != nil {
		t.Fatalf("Click 窗口 tab: %v", err)
	}
	if !pumpMobileUntil(t, tt, 4*time.Second, func() bool {
		return tt.HasText("AI 编程") && tt.HasText("anyremote — mobile_ux.go · 前台") && tt.HasText("已连接")
	}) {
		t.Fatalf("mobile windows home did not load; texts: %v", tt.Texts())
	}
	savePNGIfRequested(t, snapDir, "m_conv_1_home.png", tt.Image())

	// 2. Mode A: open the window from its row, then pick "掌机半屏" -> Split Handheld Trackpad Console
	if err := tt.Click("anyremote — mobile_ux.go · 前台"); err != nil {
		t.Fatalf("Click window row: %v", err)
	}
	if !pumpMobileUntil(t, tt, 3*time.Second, func() bool { return tt.HasText("掌机半屏") }) {
		t.Fatalf("stream did not open from the window row; texts: %v", tt.Texts())
	}
	if err := tt.Click("掌机半屏"); err != nil {
		t.Fatalf("Click 掌机半屏: %v", err)
	}
	if !pumpMobileUntil(t, tt, 4*time.Second, func() bool {
		return !tt.HasText("正在接收电脑窗口画面") && tt.HasText("滚轮") && tt.HasText("按住拖拽")
	}) {
		t.Fatalf("handheld console did not load; texts: %v", tt.Texts())
	}
	tt.Frame()
	savePNGIfRequested(t, snapDir, "m_conv_2_handheld_split.png", tt.Image())

	// 3. Test Thumb Trackpad + Dedicated Right Scroll Strip + Tactile Buttons + Drag-Lock!
	if err := tt.Click("左键单击"); err != nil {
		t.Fatalf("Click 左键单击: %v", err)
	}
	if err := tt.Click("右键菜单"); err != nil {
		t.Fatalf("Click 右键菜单: %v", err)
	}
	if err := tt.Click("双击"); err != nil {
		t.Fatalf("Click 双击: %v", err)
	}
	if err := tt.Click("按住拖拽"); err != nil {
		t.Fatalf("Click 按住拖拽: %v", err)
	}
	tt.FingerDown(160, 560)
	tt.FingerMove(220, 610)
	time.Sleep(15 * time.Millisecond)
	tt.FingerMove(270, 650)
	tt.FingerUp(270, 650)
	if err := tt.Click("拖拽中 ●"); err != nil {
		t.Fatalf("Click 拖拽中 ●: %v", err)
	}
	if err := tt.Click("滚轮滑槽"); err != nil {
		t.Fatalf("Click 滚轮滑槽: %v", err)
	}

	// 4. Mode B: Switch top segmented bar to "等高分栏" (Fill-Height Column Slice: 0 black bars + [左栏 | 中栏 | 右栏]!)
	if err := tt.Click("等高分栏"); err != nil {
		t.Fatalf("Click 等高分栏: %v", err)
	}
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("◀ 左栏") || !tt.HasText("右栏 ▶") {
		t.Fatalf("expected column slice switcher pills, got: %v", tt.Texts())
	}
	_ = tt.Click("◀ 左栏")
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	savePNGIfRequested(t, snapDir, "m_conv_3_column_slice.png", tt.Image())

	// 5. Mode C: Switch top segmented bar to "90°满屏" (Rotated +90° Full-Screen without unlocking OS orientation lock!)
	if err := tt.Click("90°满屏"); err != nil {
		t.Fatalf("Click 90°满屏: %v", err)
	}
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	savePNGIfRequested(t, snapDir, "m_conv_4_rotate90.png", tt.Image())

	// 6. Mode D: Switch top segmented bar to "竖屏重排" -> Resizes remote window to 500×820 Portrait Reflow!
	if err := tt.Click("竖屏重排"); err != nil {
		t.Fatalf("Click 竖屏重排: %v", err)
	}
	if !pumpMobileUntil(t, tt, 4*time.Second, func() bool {
		resizes := spy.snapshotResizes()
		return len(resizes) >= 1 && resizes[0][0] == 500 && resizes[0][1] == 820 && tt.HasText("还原宽屏窗口")
	}) {
		t.Fatalf("portrait reflow did not resize remote window to 500×820; resizes=%v", spy.snapshotResizes())
	}
	time.Sleep(80 * time.Millisecond)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	savePNGIfRequested(t, snapDir, "m_conv_5_portrait_reflow.png", tt.Image())

	// 6b. Tap "弹起键盘" -> Immediately focuses input & simulates iOS keyboard rising (336pt) + typing + submitting!
	if err := tt.Click("弹起键盘"); err != nil {
		t.Fatalf("Click 弹起键盘: %v", err)
	}
	tt.SetInsets(50, 0, 336, 0)
	tt.Frame()
	if !tt.HasText("收起键盘") {
		t.Fatalf("expected 收起键盘 while keyboard is open; texts: %v", tt.Texts())
	}
	tt.Type("hello from iphone")
	tt.Frame()
	if err := tt.Click("发送 ⌘⏎"); err != nil {
		t.Fatalf("Click 发送 ⌘⏎: %v", err)
	}
	if err := tt.Click("收起键盘"); err != nil {
		t.Fatalf("Click 收起键盘: %v", err)
	}
	tt.SetInsets(50, 0, 28, 0)
	tt.Frame()

	// 7. Open Half-Screen Sheet ("控制面板") & send "⌘ + K"
	if err := tt.Click("控制面板"); err != nil {
		t.Fatalf("Click 控制面板: %v", err)
	}
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("⌘ + K"); err != nil {
		t.Fatalf("Click ⌘ + K: %v", err)
	}
	tt.Frame()
	tt.Advance(900 * time.Millisecond)
	tt.Frame()

	// 8. Tap "< 返回并还原" -> MUST automatically restore original Mac window size (1600×1000)!
	if err := tt.Click("返回并还原"); err != nil {
		t.Fatalf("Click 返回并还原: %v", err)
	}
	if !pumpMobileUntil(t, tt, 3*time.Second, func() bool {
		resizes := spy.snapshotResizes()
		return len(resizes) >= 2 && resizes[len(resizes)-1][0] == 1600 && resizes[len(resizes)-1][1] == 1000
	}) {
		t.Fatalf("leaving portrait reflow did not auto-restore original 1600×1000 desktop window! resizes=%v", spy.snapshotResizes())
	}

	// 9. Re-enter "竖屏重排" (500×820), then simulate abrupt iPhone app swipe-away / background suspend
	//    (OnAppSuspendOrExit) — MUST immediately restore 1600×1000!
	if err := tt.Click("anyremote — mobile_ux.go · 前台"); err != nil {
		t.Fatalf("Re-open window row: %v", err)
	}
	if !pumpMobileUntil(t, tt, 3*time.Second, func() bool { return tt.HasText("竖屏重排") }) {
		t.Fatalf("stream did not reopen; texts: %v", tt.Texts())
	}
	if err := tt.Click("竖屏重排"); err != nil {
		t.Fatalf("Re-enter 竖屏重排: %v", err)
	}
	if !pumpMobileUntil(t, tt, 3*time.Second, func() bool {
		resizes := spy.snapshotResizes()
		last := resizes[len(resizes)-1]
		return last[0] == 500 && last[1] == 820
	}) {
		t.Fatalf("expected 500×820 resize on re-entry; resizes=%v", spy.snapshotResizes())
	}
	app.OnAppSuspendOrExit()
	if !pumpMobileUntil(t, tt, 3*time.Second, func() bool {
		resizes := spy.snapshotResizes()
		last := resizes[len(resizes)-1]
		return last[0] == 1600 && last[1] == 1000
	}) {
		t.Fatalf("OnAppSuspendOrExit did not auto-restore 1600×1000! resizes=%v", spy.snapshotResizes())
	}

	// Verify all mouse, drag, scroll, and shortcut events arrived on the desktop host!
	var gotLeft, gotRight, gotDouble, gotDrag, gotScroll, gotCmdK bool
	for _, ev := range spy.snapshotInputs() {
		switch ev.Kind {
		case protocol.InputMouseDown:
			if ev.Button == 0 && ev.ClickCount == 1 {
				gotLeft = true
			}
			if ev.Button == 1 {
				gotRight = true
			}
			if ev.ClickCount == 2 {
				gotDouble = true
			}
		case protocol.InputMouseDrag:
			gotDrag = true
		case protocol.InputMouseScroll:
			gotScroll = true
		case protocol.InputKeyShortcut:
			if ev.Key == "k" {
				gotCmdK = true
			}
		}
	}
	if !gotLeft || !gotRight || !gotDouble || !gotDrag || !gotScroll || !gotCmdK {
		t.Fatalf("missing expected inputs: left=%v right=%v dbl=%v drag=%v scroll=%v cmdK=%v",
			gotLeft, gotRight, gotDouble, gotDrag, gotScroll, gotCmdK)
	}
}
