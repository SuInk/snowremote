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

	// Move pointer to top edge (Y=2): floating overlay bar appears, while stage stays 1280×820!
	tt.Move(640, 2)
	for range 2 {
		tt.Frame()
	}
	if _, shown := tt.Access("退出全屏"); !shown {
		t.Fatalf("expected floating bar revealed at top edge, texts=%v", tt.Texts())
	}
	stageHover, _ := tt.Access("远端窗口画面")
	if stageHover.Bounds.Y != 0 || stageHover.Bounds.H != 820 {
		t.Fatalf("floating bar shifted stage bounds: %v", stageHover.Bounds)
	}

	// Move pointer down into remote desktop (Y=300): floating bar auto-hides again.
	tt.Move(640, 300)
	for range 2 {
		tt.Frame()
	}
	if _, shown := tt.Access("退出全屏"); shown {
		t.Fatalf("expected floating bar to hide when pointer leaves top zone")
	}
}
