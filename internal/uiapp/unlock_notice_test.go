package uiapp

import (
	"image"
	"image/color"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/discovery"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// lockableComputer is a fakeComputer whose screen can be locked.
type lockableComputer struct {
	*fakeComputer
	locked atomic.Bool
}

func (l *lockableComputer) LockStatus() platform.ScreenLockStatus {
	return platform.ScreenLockStatus{CanUnlock: true, ScreenLocked: l.locked.Load()}
}

// TestUnlockLeavesDevicePageAlone: unlocking the connected Mac adds nothing to its page, a failure
// is said once, on the lock overlay, and checking a password to save says so in a toast.
func TestUnlockLeavesDevicePageAlone(t *testing.T) {
	mac := &lockableComputer{fakeComputer: newFakeComputer(color.RGBA{40, 90, 160, 255})}
	srv, ep := startFakeHost(t, mac)
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	tt := ui.NewTesterWith(app.View, 1280, 820, ui.TesterOptions{Dark: true})
	trustOn(t, app, ep, "886644")
	app.connectToEndpoint(ep)
	// Listed as found on the network, as discovery would.
	h := protocol.HostInfo{HostID: srv.HostInfo().HostID, Hostname: "Studio", HasGUI: true}
	if !pump(t, tt, 5*time.Second, func() bool {
		app.discovered = []discovery.DiscoveredHost{{Host: h, Endpoint: ep, Source: "tailscale", LastSeen: time.Now().Add(time.Hour)}}
		app.page = navDevices
		return app.conn != nil && tt.HasText("进入桌面") && tt.HasText("实时预览")
	}) {
		t.Fatalf("not connected: %v", tt.Texts())
	}
	before, ok := tt.Find("新建终端")
	if !ok {
		t.Fatal("no session card")
	}
	same := func(when string) {
		t.Helper()
		if at, ok := tt.Find("新建终端"); !ok || at != before {
			t.Fatalf("%s moved the page: %v, was %v", when, at, before)
		}
	}

	stage, ok := tt.Find("进入桌面") // the whole preview, which enters the desktop too
	if !ok {
		t.Fatal("no preview")
	}

	const done = "已点亮屏幕并成功解锁 Mac"
	app.handleUnlockResult(protocol.UnlockHostResult{Success: true, Message: done})
	tt.Frame()
	if tt.HasText(done) {
		t.Fatalf("unlocking left a notice: %v", tt.Texts())
	}
	same("unlocking")
	saveSnap(t, tt, "unlock_1_done.png")

	mac.locked.Store(true)
	if !pump(t, tt, 8*time.Second, func() bool {
		if !app.snapshot.Host.ScreenLocked && app.conn != nil {
			_ = app.conn.RefreshState()
		}
		return tt.HasText("Studio 已锁屏")
	}) {
		t.Fatalf("not locked: %v", tt.Texts())
	}
	const failed = "Mac 仍处于锁屏状态"
	for _, saved := range []bool{false, true} {
		if saved {
			if err := app.authStore.SaveUnlockCredential(app.snapshot.Host.HostID, "Mac", "x", false); err != nil {
				t.Fatal(err)
			}
		}
		app.handleUnlockResult(protocol.UnlockHostResult{ScreenLocked: true, Message: failed})
		tt.Frame()
		n := 0
		for _, s := range tt.Texts() {
			if s == failed {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("the failure shows %d times (saved %v): %v", n, saved, tt.Texts())
		}
		same("a failed unlock")
		if !saved {
			saveSnap(t, tt, "unlock_2_password.png")
		}
	}
	saveSnap(t, tt, "unlock_2_failed.png")
	// The way in is at the bottom of the preview, as 进入桌面 is, and the preview keeps its size.
	at, ok := tt.Find("解锁并进入")
	if gap := stage.Y + stage.H - at.Y - at.H; !ok || gap < previewDockBottom-1 || gap > previewDockBottom+1 || at.H != previewActionH {
		t.Fatalf("解锁并进入 is at %v in the preview %v", at, stage)
	}
	if got := app.remoteScreenAspect("elsewhere", false, nil); got != 1.6 {
		t.Fatalf("unknown screen: %v", got)
	}
	app.peekAspect = map[string]float32{"elsewhere": 1.5}
	if got := app.remoteScreenAspect("elsewhere", false, ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 160, 90)))); got != 1.5 {
		t.Fatalf("the desktop picture's shape %v won over the screen's", got)
	}
	tt.Advance(400 * time.Millisecond)
	saveSnap(t, tt, "unlock_3_veil.png")
	tt.SetSize(960, 560)
	tt.Advance(400 * time.Millisecond)
	saveSnap(t, tt, "unlock_4_small.png")
	tt.SetSize(1280, 820)
	tt.Frame()

	const checked = "Mac 密码校验通过，已开启自动解锁"
	app.unlockVerifyOnly = true
	app.handleUnlockResult(protocol.UnlockHostResult{Success: true, Verified: true, Message: checked})
	tt.Frame()
	if !tt.HasText(checked) {
		t.Fatalf("saving a password said nothing: %v", tt.Texts())
	}
	same("saving a password")
}
