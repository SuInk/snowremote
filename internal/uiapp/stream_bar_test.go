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
			names := []string{route, "快捷键", "传文件", "更多"}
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
