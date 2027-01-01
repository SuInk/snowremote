package uiapp

import (
	"fmt"
	"image"
	"image/color"
	"strings"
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
	tt.Frame() // warm font & icon caches before wall-clock pump deadlines start
	trustOn(t, app, ep, "886644")
	// Listed as found on the network before dialing so onConnected selects Studio reliably.
	h := protocol.HostInfo{HostID: srv.HostInfo().HostID, Hostname: "Studio", HasGUI: true}
	app.discovered = []discovery.DiscoveredHost{{Host: h, Endpoint: ep, Source: "tailscale", LastSeen: time.Now().Add(time.Hour)}}
	app.connectToEndpoint(ep)
	if !pump(t, tt, 5*time.Second, func() bool {
		app.discovered = []discovery.DiscoveredHost{{Host: h, Endpoint: ep, Source: "tailscale", LastSeen: time.Now().Add(time.Hour)}}
		app.page, app.deviceSel = navDevices, "pc:"+h.HostID
		return app.conn != nil && tt.HasText("进入桌面") && tt.HasText("屏幕预览")
	}) {
		t.Fatalf("not connected: %v", tt.Texts())
	}
	// The latency is under the computer's name; how it is reached and shown, only while pointed at.
	app.rttMs = 23
	tt.Frame()
	pointAtState(tt)
	if !strings.Contains(strings.Join(tt.Texts(), "|"), " · 23 ms") || !tt.HasText("加密：") || !tt.HasText("画质：") {
		t.Fatalf("not under the name, or not when pointed at: %v", tt.Texts())
	}
	saveSnap(t, tt, "unlock_0_tip.png")
	tt.Move(640, 815)
	tt.Advance(time.Second)
	if tt.HasText("加密：") {
		t.Fatalf("the details stay: %v", tt.Texts())
	}
	before, ok := tt.Find("收起会话") // beside the preview
	if !ok {
		t.Fatal("no preview")
	}
	same := func(when string) {
		t.Helper()
		if at, ok := tt.Find("收起会话"); !ok || at != before {
			t.Fatalf("%s moved the page: %v, was %v", when, at, before)
		}
	}

	stage, ok := tt.Find("点画面进入桌面") // the whole preview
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
	saveSnap(t, tt, "unlock_1b_initial_locked.png")

	if tt.HasText("下次锁屏时自动解锁") || tt.HasText("屏幕预览") {
		t.Fatalf("locked preview exposed the form or cached screen: %v", tt.Texts())
	}
	for _, action := range []string{"解锁", "收起", "解锁"} {
		if err := tt.Click(action); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if tt.HasText("下次锁屏时自动解锁") != (action == "解锁") {
			t.Fatalf("after %s: %v", action, tt.Texts())
		}
	}

	// English locale parity check for the centered password capsule and borderless error copy.
	func() {
		setShownLanguage("en")
		defer setShownLanguage("zh-Hans")
		tt.Frame()
		if !tt.HasText("Studio is locked") || !tt.HasText("Enter login password · press Return to unlock and enter desktop") {
			t.Fatalf("english lock overlay missing expected strings: %v", tt.Texts())
		}
		saveSnap(t, tt, "unlock_en_normal.png")
		app.handleUnlockResult(protocol.UnlockHostResult{ScreenLocked: true, Message: "Mac 登录密码不正确，请核对当前账户密码后重试"})
		tt.Frame()
		if !tt.HasText("Incorrect password. Try again.") {
			t.Fatalf("expected english wrong-password message, got %v", tt.Texts())
		}
		saveSnap(t, tt, "unlock_en_wrong_pwd.png")
		app.unlockBannerIsErr = false
		app.unlockBannerMsg = ""
	}()
	tt.Frame()

	const wrongPwd = "密码错误，请重试"
	app.handleUnlockResult(protocol.UnlockHostResult{ScreenLocked: true, Message: "Mac 登录密码不正确，请核对当前账户密码后重试"})
	tt.Frame()
	if !tt.HasText(wrongPwd) {
		t.Fatalf("expected normalized wrong-password message %q, got %v", wrongPwd, tt.Texts())
	}
	saveSnap(t, tt, "unlock_2_password.png")

	const failed = "未能解锁，请重试"
	for _, saved := range []bool{false, true} {
		if saved {
			if err := app.authStore.SaveUnlockCredential(app.snapshot.Host.HostID, "Mac", "x", false); err != nil {
				t.Fatal(err)
			}
			app.unlockEditorOpen = false
		}
		app.handleUnlockResult(protocol.UnlockHostResult{ScreenLocked: true, Message: "Mac 仍处于锁屏状态"})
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
	}
	saveSnap(t, tt, "unlock_2_failed.png")
	app.unlockInProgress = true
	for i := 0; i < 8; i++ { // breathing keeps everything in place
		tt.Advance(100 * time.Millisecond)
		same("unlocking")
	}
	saveSnap(t, tt, "unlock_2_working.png")
	app.unlockInProgress = false
	tt.Frame()
	// The unlock action / password capsule sits centered in the preview column above the secondary options.
	at, ok := tt.Find("解锁并进入")
	stageMidX := stage.X + stage.W/2
	atMidX := at.X + at.W/2
	if !ok || at.H != previewActionH || atMidX < stageMidX-2 || atMidX > stageMidX+2 || at.Y <= stage.Y+40 || at.Y+at.H >= stage.Y+stage.H-40 {
		t.Fatalf("解锁并进入 is not centered at %v in the preview %v", at, stage)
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
	// Whatever the window's size, nothing on the preview or beside it overlaps.
	app.peekAspect = nil
	for _, size := range [][2]int{{908, 780}, {760, 560}, {960, 560}, {1000, 700}, {1100, 700}} {
		tt.SetSize(size[0], size[1])
		tt.Advance(400 * time.Millisecond)
		saveSnap(t, tt, fmt.Sprintf("unlock_4_%dx%d.png", size[0], size[1]))
		goBtn, ok1 := tt.Find("解锁并进入")
		auto, ok2 := tt.Find("下次锁屏时自动解锁")
		if !ok1 || !ok2 {
			t.Fatalf("%v: missing something: %v", size, tt.Texts())
		}
		if goBtn.Y+goBtn.H > auto.Y {
			t.Errorf("%v: the button %v overlaps the options %v", size, goBtn, auto)
		}
		if auto.X+auto.W > float32(size[0]) || auto.Y+auto.H > float32(size[1]) {
			t.Errorf("%v: the options %v are off the window", size, auto)
		}
	}
	tt.SetSize(1280, 820)
	tt.Frame()

	// The open lock stays for 0.45 s of real time, less than a frame may take on a busy machine: here it
	// stays until let go.
	holdOpen := func() {
		t.Helper()
		if app.lockOpenedAt.IsZero() {
			t.Fatal("unlocking did not start the lock opening")
		}
		app.lockOpenedAt = time.Now().Add(time.Hour)
	}
	letGo := func() { app.lockOpenedAt = time.Now().Add(-lockOpenHold) }

	// Unlocked: the lock opens, stays a moment, and leaves the way in.
	mac.locked.Store(false)
	app.handleUnlockResult(protocol.UnlockHostResult{Success: true, Message: done})
	holdOpen()
	tt.Frame()
	if !tt.HasText("Studio 已解锁") || tt.HasText("解锁并进入") {
		t.Fatalf("the lock did not open: %v", tt.Texts())
	}
	same("the lock opening")
	saveSnap(t, tt, "unlock_5_open.png")
	letGo()
	if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText("进入桌面") && !tt.HasText("Studio 已解锁") }) {
		t.Fatalf("the lock stayed: %v", tt.Texts())
	}
	tt.Advance(400 * time.Millisecond)
	saveSnap(t, tt, "unlock_6_clear.png")

	// The same over the desktop's picture: the lock fades above it, and only then is it gone.
	win := protocol.WindowInfo{WindowID: 11, Title: "Notes"}
	page, mode := app.page, app.mode
	app.mode, app.activeWindow = modeWindowStream, &win
	app.streamBitmap = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 160, 90)))
	mac.locked.Store(true)
	_ = app.conn.RefreshState()
	if !pump(t, tt, 5*time.Second, func() bool { return tt.HasText("解锁并进入") }) {
		t.Fatalf("no lock over the picture: %v", tt.Texts())
	}
	tt.Advance(400 * time.Millisecond)
	saveSnap(t, tt, "unlock_7_stream.png")
	mac.locked.Store(false)
	app.handleUnlockResult(protocol.UnlockHostResult{Success: true, Message: done})
	holdOpen()
	app.streamBitmap = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 160, 90)))
	if !pump(t, tt, 5*time.Second, func() bool {
		// A state the computer sent before it was unlocked may still come in, on a busy machine.
		if app.snapshot.Host.ScreenLocked {
			app.handleUnlockResult(protocol.UnlockHostResult{Success: true, Message: done})
			holdOpen()
			return false
		}
		open := 0
		for _, s := range tt.Texts() {
			if strings.HasSuffix(s, "已解锁") {
				open++
			}
		}
		return open == 1
	}) {
		t.Fatalf("the lock over the picture did not open: %v", tt.Texts())
	}
	letGo()
	tt.Advance(100 * time.Millisecond)
	saveSnap(t, tt, "unlock_8_stream_fading.png")
	tt.Advance(400 * time.Millisecond)
	saveSnap(t, tt, "unlock_9_stream_clear.png")
	app.page, app.mode, app.activeWindow, app.streamBitmap = page, mode, nil, nil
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
