package uiapp

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"anyremote/internal/platform"
)

// fakeFirewall stands in for Windows Firewall, and for what its prompt is answered with.
type fakeFirewall struct {
	state atomic.Int32
	fail  atomic.Value // error
	calls atomic.Int32
}

func (f *fakeFirewall) install(t *testing.T) {
	was, wasAllow := lanAccess, allowLAN
	t.Cleanup(func() { lanAccess, allowLAN = was, wasAllow })
	lanAccess = func() platform.LANState { return platform.LANState(f.state.Load()) }
	allowLAN = func() error {
		f.calls.Add(1)
		if err, _ := f.fail.Load().(error); err != nil {
			return err
		}
		f.state.Store(int32(platform.LANOpen))
		return nil
	}
}

// TestLANFirewallAsk: the question adds the rule or is closed, doesn't come back, waits for the one
// about administrators' windows, and goes away by itself once nothing is in the way.
func TestLANFirewallAsk(t *testing.T) {
	const asks = "允许同一局域网内的设备连接这台电脑？"
	for _, yes := range []bool{true, false} {
		f := &fakeFirewall{}
		f.state.Store(int32(platform.LANBlocked))
		f.install(t)
		app, tt := adminApp(t)
		app.lan.ask, app.admin.ask = true, true
		app.readLAN()
		if !pump(t, tt, 3*time.Second, func() bool { return app.lan.state == platform.LANBlocked && !app.lan.reading }) || tt.HasText(asks) {
			t.Fatal("two questions at once")
		}
		app.admin.ask = false
		if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText(asks) }) {
			t.Fatal("not asked")
		}
		snap(t, tt, "lan-firewall-ask.png")
		button := "不放行"
		if yes {
			button = "放行"
		}
		if err := tt.Click(button); err != nil {
			t.Fatal(err)
		}
		if !pump(t, tt, 3*time.Second, func() bool { return !tt.HasText(asks) && (app.lan.state == platform.LANOpen) == yes }) {
			t.Fatalf("yes=%v: still asked, or state %v", yes, app.lan.state)
		}
		if !app.settings.LANFirewallAsked || (f.calls.Load() == 1) != yes {
			t.Errorf("yes=%v: answered %v, asked Windows %d times", yes, app.settings.LANFirewallAsked, f.calls.Load())
		}
	}

	f := &fakeFirewall{}
	f.state.Store(int32(platform.LANClosed))
	f.install(t)
	app, tt := adminApp(t)
	app.lan.ask = true
	app.readLAN()
	if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText(asks) }) {
		t.Fatal("not asked")
	}
	f.state.Store(int32(platform.LANOpen)) // answered in Windows' own window
	if !pump(t, tt, adminEvery+3*time.Second, func() bool { return !tt.HasText(asks) }) {
		t.Error("still asked with nothing in the way")
	}
	if app.settings.LANFirewallAsked {
		t.Error("taken for an answer")
	}
}

// TestLANFirewallSetting: 设置 says so while the firewall is in the way, and only then.
func TestLANFirewallSetting(t *testing.T) {
	const title = "已受 Windows 防火墙拦截"
	f := &fakeFirewall{}
	f.state.Store(int32(platform.LANClosed))
	f.install(t)
	app, tt := adminApp(t)
	app.OpenPreferences()
	app.prefsSub = "connections"
	if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText(title) }) {
		t.Fatalf("not said: %v", tt.Texts())
	}
	f.fail.Store(errors.New("代码 1"))
	app.openLAN()
	if !pump(t, tt, 3*time.Second, func() bool { return !app.lan.busy && app.lan.err != "" }) {
		t.Error("a failure isn't said")
	}
	snap(t, tt, "lan-firewall-setting.png")
	app.settings.LANAskOff = true
	if !pump(t, tt, 3*time.Second, func() bool { return !tt.HasText(title) }) {
		t.Error("said though nobody there may ask")
	}
	app.settings.LANAskOff = false
	f.state.Store(int32(platform.LANOpen))
	app.lan.read = time.Time{}
	if !pump(t, tt, 3*time.Second, func() bool { return app.lan.state == platform.LANOpen && !tt.HasText(title) }) {
		t.Error("still said with nothing in the way")
	}
}
