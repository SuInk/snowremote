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
	if a.closeHides(false) == hasTray(runtime.GOOS) {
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
	if !tt.HasText("全部设备") {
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
	if !tt.HasText("全部设备") {
		t.Fatalf("not back; texts: %v", tt.Texts())
	}
}
