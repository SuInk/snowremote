package uiapp

import (
	"fmt"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// The bar over a remote window: the route and delay, then the actions in order, all
// inside the window and none over another, down to the narrowest window.
func TestStreamBarOrder(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a host")
	}
	plat := newFakeComputer(color.RGBA{40, 90, 160, 255},
		protocol.WindowInfo{WindowID: 701, PID: 9001, AppName: "Safari", BundleID: "com.apple.Safari",
			Title: "一个很长很长的网页标题 — a page with quite a long title", Bounds: protocol.Rect{Width: 1600, Height: 1000}, Focused: true})
	_, ep := startFakeHost(t, plat)
	for _, viewer := range []bool{true, false} {
		app, err := New(Options{ConfigDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(app.cleanup)
		tt := ui.NewTesterWith(app.View, 1280, 820, ui.TesterOptions{Dark: true})
		tt.SetScale(2)
		trustOn(t, app, ep, "886644")
		app.connectToEndpoint(ep)
		if !pump(t, tt, 5*time.Second, func() bool { return app.conn != nil && len(app.snapshot.Apps) > 0 }) {
			t.Fatalf("not connected: %v", tt.Texts())
		}
		app.openWindowStream(plat.wins[0])
		app.viewer, app.sideHidden = viewer, viewer
		if !pump(t, tt, 5*time.Second, func() bool { return app.streamBitmap != nil }) {
			t.Fatalf("no picture: %v", tt.Texts())
		}
		widths := []int{1280, 960, 800, 720, 421, 360}
		if viewer {
			widths = []int{1000, 720, 421, 360}
		}
		for _, w := range widths {
			tt.SetSize(w, 600)
			// The host skips the fake's pictures, all the same: count some as if the screen moved.
			app.lastFPS, app.fpsTick, app.rttMs = 60, time.Now(), 98
			for range 3 {
				tt.Frame()
			}
			snap(t, tt, fmt.Sprintf("stream_bar_viewer%v_%d.png", viewer, w))
			route := app.connectedRoute() + " · " + app.frameRateText()
			names := []string{route, "快捷键", "传文件", "进入全屏", "更多"}
			if !viewer {
				names = append([]string{"返回电脑"}, names...)
			}
			end := float32(0)
			for _, n := range names {
				info, ok := tt.Access(n)
				if !ok {
					t.Fatalf("viewer %v, %d wide: no %q in %v", viewer, w, n, tt.Texts())
				}
				r := info.Bounds
				if r.X < end || r.X+r.W > float32(w) {
					t.Errorf("viewer %v, %d wide: %q at %v, after %v", viewer, w, n, r, end)
				}
				end = r.X + r.W
			}
		}
		if !viewer { // still narrow: back is the phone layout
			if err := tt.Click("返回电脑"); err != nil {
				t.Fatal(err)
			}
			if !pump(t, tt, 2*time.Second, func() bool { return !app.desktop && tt.HasText("终端") }) {
				t.Fatalf("back from a narrow window: %v", tt.Texts())
			}
		}
		// A still screen sends no pictures: not the last count.
		app.fpsTick = time.Now().Add(-time.Minute)
		if got := app.frameRateText(); got != "静止" {
			t.Errorf("a still picture reads %q", got)
		}
	}
}

// In fullscreen, the fixed top bar and sidebar disappear completely so the remote screen canvas
// occupies 100% of the monitor (Y=0, H=winH) for 1:1 native sharpness; moving the pointer to the
// top edge reveals a floating overlay bar without shrinking or shifting the stage.
func TestStreamTrueFullScreenHidesBarAndRevealsOverlay(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a host")
	}
	plat := newFakeComputer(color.RGBA{40, 90, 160, 255},
		protocol.WindowInfo{WindowID: 702, PID: 9002, AppName: "Code", BundleID: "com.microsoft.VSCode",
			Title: "main.go", Bounds: protocol.Rect{Width: 1280, Height: 820}, Focused: true})
	_, ep := startFakeHost(t, plat)
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.cleanup)
	tt := ui.NewTesterWith(app.View, 1280, 820, ui.TesterOptions{Dark: true})
	tt.Frame()
	trustOn(t, app, ep, "886644")
	app.connectToEndpoint(ep)
	if !pump(t, tt, 5*time.Second, func() bool { return app.conn != nil && len(app.snapshot.Apps) > 0 }) {
		t.Fatalf("not connected: %v", tt.Texts())
	}
	app.openWindowStream(plat.wins[0])
	if !pump(t, tt, 5*time.Second, func() bool { return app.streamBitmap != nil }) {
		t.Fatalf("no picture: %v", tt.Texts())
	}
	tt.Frame()

	// Windowed: top bar is present above the stage (stage Y > 0).
	stageBefore, ok := tt.Access("远端窗口画面")
	if !ok || stageBefore.Bounds.Y <= 0 {
		t.Fatalf("expected windowed stage below top bar, got %v (ok=%v)", stageBefore.Bounds, ok)
	}

	// Click 进入全屏: top bar and sidebar vanish; stage fills 100% of 1280×820 (0, 0, 1280, 820).
	if err := tt.Click("进入全屏"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		tt.Frame()
	}
	stageFS, ok := tt.Access("远端窗口画面")
	if !ok || stageFS.Bounds.X != 0 || stageFS.Bounds.Y != 0 || stageFS.Bounds.W != 1280 || stageFS.Bounds.H != 820 {
		t.Fatalf("expected fullscreen stage to fill 0,0 1280×820, got %v", stageFS.Bounds)
	}
	if _, shown := tt.Access("退出全屏"); shown {
		t.Fatalf("expected floating bar hidden initially on entering fullscreen")
	}

	// Move pointer to top edge (Y=2):
	// - On macOS, native fullscreen provides its own sliding Menu Bar + traffic-light titlebar, so
	//   our custom floating bar stays hidden to avoid flashing or double bars.
	// - On Windows/Linux, our floating overlay bar reveals without shifting stage bounds, and hides
	//   again when the pointer moves back down.
	tt.Move(640, 2)
	for range 2 {
		tt.Frame()
	}
	if localOS == "darwin" {
		if _, shown := tt.Access("退出全屏"); shown {
			t.Fatalf("expected custom floating bar to stay hidden on macOS fullscreen")
		}
		snap(t, tt, "01_macos_fullscreen_clean.png")
	} else {
		if _, shown := tt.Access("退出全屏"); !shown {
			t.Fatalf("expected floating bar revealed at top edge, texts=%v", tt.Texts())
		}
	}
	stageHover, _ := tt.Access("远端窗口画面")
	if stageHover.Bounds.Y != 0 || stageHover.Bounds.H != 820 {
		t.Fatalf("fullscreen stage bounds shifted: %v", stageHover.Bounds)
	}

	// Verify non-darwin fullscreen floating overlay reveal & auto-hide on all hosts.
	origOS := localOS
	localOS = "windows"
	t.Cleanup(func() { localOS = origOS })
	app.fsBarShown = false
	tt.Move(640, 2)
	for range 2 {
		tt.Frame()
	}
	if _, shown := tt.Access("退出全屏"); !shown {
		t.Fatalf("expected floating bar revealed at top edge on non-darwin, texts=%v", tt.Texts())
	}
	// Move pointer down into remote desktop (Y=300): floating bar auto-hides again.
	tt.Move(640, 300)
	for range 2 {
		tt.Frame()
	}
	if _, shown := tt.Access("退出全屏"); shown {
		t.Fatalf("expected floating bar to hide when pointer leaves top zone")
	}
	localOS = origOS

	// Exit fullscreen and test optional windowed auto-hide top bar toggle.
	app.toggleStreamFullScreen()
	app.settings.AutoHideStreamBar = true
	for range 2 {
		tt.Frame()
	}
	stageWinAuto, ok := tt.Access("远端窗口画面")
	if !ok || stageWinAuto.Bounds.Y != 0 || stageWinAuto.Bounds.H != 820 {
		t.Fatalf("expected windowed auto-hide stage to fill height, got %v (ok=%v)", stageWinAuto.Bounds, ok)
	}
	if _, shown := tt.Access("进入全屏"); shown {
		t.Fatalf("expected windowed auto-hide bar hidden initially")
	}
	if !app.winButtonsHidden {
		t.Fatalf("expected macOS traffic-light buttons hidden when windowed auto-hide bar is hidden")
	}
	snap(t, tt, "02_windowed_autohide_hidden.png")
	tt.Move(640, 2)
	for range 2 {
		tt.Frame()
	}
	if _, shown := tt.Access("进入全屏"); !shown {
		t.Fatalf("expected windowed auto-hide bar revealed on top-edge hover, texts=%v", tt.Texts())
	}
	if app.winButtonsHidden {
		t.Fatalf("expected macOS traffic-light buttons restored when windowed auto-hide bar is revealed")
	}
	snap(t, tt, "03_windowed_autohide_hover.png")
	stageWinHover, _ := tt.Access("远端窗口画面")
	if stageWinHover.Bounds.Y != 0 || stageWinHover.Bounds.H != 820 {
		t.Fatalf("windowed auto-hide overlay shifted stage bounds: %v", stageWinHover.Bounds)
	}
	tt.Move(640, 300)
	for range 2 {
		tt.Frame()
	}
	if _, shown := tt.Access("进入全屏"); shown {
		t.Fatalf("expected windowed auto-hide bar to hide when pointer leaves top zone")
	}

	// Capture Settings > General showing the new toggle.
	app.leaveStreamToBrowser()
	app.OpenPreferences()
	app.prefsSub = "general"
	for range 3 {
		tt.Frame()
	}
	snap(t, tt, "04_settings_general_toggle.png")
}

func TestDesktopFitModeAndCustomResolution(t *testing.T) {
	// Proportional clamping preserves exact aspect ratio for >1920pt monitors.
	if w, h := fitLocalScreenPoints(2560, 1440); w != 1920 || h != 1080 {
		t.Fatalf("fitLocalScreenPoints(2560, 1440) = %d×%d, want 1920×1080", w, h)
	}
	if w, h := fitLocalScreenPoints(1512, 982); w != 1512 || h != 982 {
		t.Fatalf("fitLocalScreenPoints(1512, 982) = %d×%d, want 1512×982", w, h)
	}
	if w, h := fitLocalScreenPoints(1729, 1117); w != 1728 || h != 1116 {
		t.Fatalf("fitLocalScreenPoints(1729, 1117) = %d×%d, want even 1728×1116", w, h)
	}

	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.cleanup)
	app.stageLogicalW, app.stageLogicalH = 1512, 982

	if got := app.desktopFitMode(); got != desktopFitRemote {
		t.Fatalf("default desktopFitMode = %q, want %q", got, desktopFitRemote)
	}
	if w, h := app.desiredDesktopFit(); w != 0 || h != 0 {
		t.Fatalf("remote mode desiredDesktopFit = %d×%d, want 0×0", w, h)
	}

	app.setDesktopFitMode(desktopFitLocal)
	if w, h := app.desiredDesktopFit(); w != 1512 || h != 982 {
		t.Fatalf("local mode desiredDesktopFit = %d×%d, want 1512×982", w, h)
	}
	if !app.settings.AutoFitRemoteWin {
		t.Fatalf("expected AutoFitRemoteWin enabled when desktopFitLocal is selected")
	}

	app.setDesktopCustomResolution(1680, 1050)
	if got := app.desktopFitMode(); got != desktopFitCustom {
		t.Fatalf("desktopFitMode after custom = %q, want %q", got, desktopFitCustom)
	}
	if w, h := app.desiredDesktopFit(); w != 1680 || h != 1050 {
		t.Fatalf("custom mode desiredDesktopFit = %d×%d, want 1680×1050", w, h)
	}
	if app.settings.AutoFitRemoteWin {
		t.Fatalf("expected AutoFitRemoteWin disabled in custom mode")
	}

	app.setDesktopFitMode(desktopFitRemote)
	if w, h := app.desiredDesktopFit(); w != 0 || h != 0 {
		t.Fatalf("back to remote desiredDesktopFit = %d×%d, want 0×0", w, h)
	}
}
