package uiapp

import (
	"image/color"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// guarded is a computer with, at times, a window in front that takes no input.
type guarded struct {
	*fakeComputer
	by atomic.Value
}

func (g *guarded) InputBlockedBy() string { s, _ := g.by.Load().(string); return s }

// TestInputBlockedNotice: the picture says why the computer doesn't react, until it does again; once
// closed, only for the next window.
func TestInputBlockedNotice(t *testing.T) {
	pc := &guarded{fakeComputer: newFakeComputer(color.RGBA{40, 90, 160, 255}, protocol.WindowInfo{WindowID: 7, AppName: "Notes", Title: "Notes"})}
	srv, ep := startFakeHost(t, pc)
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	tt := ui.NewTesterWith(app.View, 1100, 720, ui.TesterOptions{Dark: true})
	trustOn(t, app, ep, "886644")
	app.connectToEndpoint(ep)
	if !pump(t, tt, 6*time.Second, func() bool { return app.conn != nil }) {
		t.Fatal("not connected")
	}
	app.openWindowStream(protocol.WindowInfo{WindowID: 7, AppName: "Notes", Title: "Notes"})
	if !pump(t, tt, 6*time.Second, func() bool { return app.streamBitmap != nil }) {
		t.Fatal("no picture")
	}
	const says = "鼠标键盘暂时没反应"
	shows := func(when, by string, want bool) {
		t.Helper()
		pc.by.Store(by)
		if !pump(t, tt, 6*time.Second, func() bool { return app.snapshot.Host.InputBlockedBy == by && tt.HasText(says) == want }) {
			t.Fatalf("%s: notice %v, want %v; computer says %q", when, !want, want, app.snapshot.Host.InputBlockedBy)
		}
	}
	if tt.HasText(says) {
		t.Fatal("a notice with nothing in the way")
	}
	shows("an administrator's window", "白银之城", true)
	if !slices.ContainsFunc(tt.Texts(), func(s string) bool {
		return s == "「白银之城」以管理员身份运行，Windows 可能会阻止远程操作。"
	}) {
		t.Errorf("it doesn't say which window: %v", tt.Texts())
	}
	saveSnap(t, tt, "blocked.png")
	if srv.HostInfo().InputBlockedBy != "" {
		t.Error("strangers are told the window's name")
	}
	if err := tt.Click("关闭提示"); err != nil {
		t.Fatal(err)
	}
	shows("closed", "白银之城", false)
	shows("unknown rejection", "?", true)
	if !tt.HasText("Windows 未能执行这次操作，可能需要管理员权限。") {
		t.Fatal("missing fallback")
	}
	shows("another one", "任务管理器", true)
	shows("gone", "", false)
	shows("the first again", "白银之城", true)
	app.settings.ViewOnly = true
	shows("仅观看", "白银之城", false)
}
