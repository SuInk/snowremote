package uiapp

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo"
)

// Closing the window puts the app away, unless it is quitting, 设置 says to quit, or there is no menu
// bar icon to come back from (Linux minimizes instead, and needs none). Put away, it draws nothing and stays reachable.
func TestCloseStaysInMenuBar(t *testing.T) {
	a, srv, tt := macApp(t)
	if a.closeHides(false) == (runtime.GOOS == "windows" || runtime.GOOS == "darwin") {
		t.Fatal("put away without a menu bar icon, or not minimized where there is none")
	}
	a.tray = &mygo.Tray{}
	if !a.closeHides(false) || a.closeHides(true) {
		t.Fatal("closing should put it away, quitting should not")
	}
	a.settings.QuitOnClose = true
	if a.closeHides(false) {
		t.Fatal("put away though 设置 says to quit")
	}

	tt.Frame()
	if !tt.HasText("设备互联") {
		t.Fatalf("texts: %v", tt.Texts())
	}
	t.Cleanup(func() { windowHidden.Store(false) })
	a.hideWindow()
	redraw := tt.Frame
	redraw()
	if len(tt.Texts()) > 0 || a.localHost != srv {
		t.Fatalf("still drawing, or not reachable; texts: %v", tt.Texts())
	}
	windowHidden.Store(false)
	redraw()
	if !tt.HasText("设备互联") {
		t.Fatalf("not back; texts: %v", tt.Texts())
	}
}

// Before the MyGo event loop starts the application records the policy
// without sending it to AppKit, so this also runs on a headless builder.
func TestMenuBarDock(t *testing.T) {
	hidden, quitAfter, policy := windowHidden.Load(), besides.quitAfter, mygo.App.ActivationPolicy()
	t.Cleanup(func() {
		windowHidden.Store(hidden)
		besides.quitAfter = quitAfter
		mygo.App.SetActivationPolicy(policy)
	})
	a := &App{win: &mygo.Window{}}
	check := func(step string, want mygo.ActivationPolicy) {
		t.Helper()
		if got := mygo.App.ActivationPolicy(); got != want {
			t.Fatalf("%s: Dock policy = %s, want %s", step, got, want)
		}
	}
	windowHidden.Store(true)
	a.syncMenuBarDock()
	check("no tray yet", mygo.ActivationPolicyRegular)
	a.tray = &mygo.Tray{}
	a.settings.QuitOnClose = true
	a.syncMenuBarDock()
	check("quit on close", mygo.ActivationPolicyRegular)
	a.settings.QuitOnClose = false
	a.syncMenuBarDock()
	want := mygo.ActivationPolicyRegular
	if runtime.GOOS == "darwin" {
		want = mygo.ActivationPolicyAccessory
	}
	check("only the menu bar remains", want)
	a.mainWindowShown()
	check("reopened", mygo.ActivationPolicyRegular)
	if windowHidden.Load() {
		t.Fatal("reopened window still treated as hidden")
	}
}
