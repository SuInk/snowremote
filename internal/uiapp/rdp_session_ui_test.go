package uiapp

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

func TestRDPHandoffNeedsConfirmation(t *testing.T) {
	oldActive, oldReturn := activeRDP, returnToConsole
	t.Cleanup(func() { activeRDP, returnToConsole = oldActive, oldReturn })
	var calls atomic.Int32
	active := false
	activeRDP = func() bool { return active }
	returnToConsole = func() error {
		if calls.Add(1) == 1 {
			return platform.ErrAdminDeclined
		}
		return errors.New("tscon: 1")
	}
	app, tt := adminApp(t)
	app.OpenPreferences()
	app.prefsSub = "host"
	wait := func(cond func() bool) {
		t.Helper()
		if !pump(t, tt, 3*time.Second, cond) {
			t.Fatalf("unexpected UI: %v", tt.Texts())
		}
	}
	click := func(label string) {
		t.Helper()
		wait(func() bool { return tt.HasText(label) })
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	const row, confirm = "交回本机…", "断开并交回本机"
	wait(func() bool { return tt.HasText("保持唤醒") })
	if tt.HasText(row) {
		t.Fatal("handoff offered outside RDP")
	}
	active = true
	click(row)
	wait(func() bool { return tt.HasText(confirm) })
	snap(t, tt, "rdp-confirm.png")
	click("取消")
	wait(func() bool { return !app.rdp.ask })
	click(row)
	active = false
	wait(func() bool { return !app.rdp.ask && !tt.HasText(row) })
	if calls.Load() != 0 {
		t.Fatal("handoff without confirmation")
	}
	active = true
	click(row)
	click(confirm)
	wait(func() bool { return calls.Load() == 1 && !app.rdp.busy })
	if app.rdp.err != "" {
		t.Fatal("UAC cancellation shown as failure")
	}
	click(row)
	click(confirm)
	wait(func() bool { return calls.Load() == 2 && !app.rdp.busy })
	if app.rdp.err != "tscon: 1" {
		t.Fatal("failed handoff not reported")
	}
}

func TestWindowsSessionOverlay(t *testing.T) {
	app := &App{activeWindow: &protocol.WindowInfo{WindowID: 1}}
	app.snapshot.Host = protocol.HostInfo{OS: "windows", ScreenLocked: true, SessionDisconnected: true}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { app.renderDesktopStream(c) })
	}, 640, 360, ui.TesterOptions{Dark: true})
	for _, picture := range []*ui.Bitmap{nil, ui.NewBitmap(testPicture(320, 200))} {
		app.streamBitmap = picture
		app.settings.ViewOnly = picture != nil
		tt.Frame()
		if !tt.HasText("Windows 会话已断开") || !tt.HasText(sessionHelp()) || tt.HasText("正在接收电脑窗口画面…") || tt.HasText("解锁并进入") {
			t.Fatalf("wrong overlay: %v", tt.Texts())
		}
	}
	snap(t, tt, "rdp-disconnected.png")
	was := app.snapshot.Host
	app.snapshot.Host.ScreenLocked, app.snapshot.Host.SessionDisconnected = false, false
	app.noteUnlocked(was)
	tt.Frame()
	if tt.HasText("Windows 会话已断开") || !app.lockOpenedAt.IsZero() {
		t.Fatal("stale overlay or false unlock after reconnect")
	}
}
