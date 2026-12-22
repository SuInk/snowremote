package host

import (
	"testing"
	"time"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

type arrangingMac struct {
	platform.Provider
	on bool
}

func (m *arrangingMac) Arranging() bool { return m.on }

// Clicks are dropped while windows are put in place, but nothing stays pressed.
func TestNoInputWhileArranging(t *testing.T) {
	mac := &arrangingMac{}
	c := &clientConn{srv: &Server{plat: mac}}
	const display = protocol.DisplayStreamFlag | 5
	takes := func(id uint32, k protocol.InputEventKind) bool {
		return c.takesInput(protocol.InputEvent{WindowID: id, Kind: k})
	}
	check := func(what string, got, want bool) {
		t.Helper()
		if got != want {
			t.Errorf("%s: taken %v, want %v", what, got, want)
		}
	}
	check("press", takes(display, protocol.InputMouseDown), true)
	mac.on = true
	check("letting go of an earlier press", takes(display, protocol.InputMouseUp), true)
	check("press while arranging", takes(display, protocol.InputMouseDown), false)
	mac.on = false
	check("letting go of a dropped press", takes(display, protocol.InputMouseUp), false)
	check("the next press", takes(display, protocol.InputMouseDown), true)
	check("and letting go", takes(display, protocol.InputMouseUp), true)

	c.srv.holdWindow(7, time.Minute)
	check("press in a window being resized", takes(7, protocol.InputMouseDown), false)
	takes(7, protocol.InputMouseUp)
	check("key in it", takes(7, protocol.InputKeyShortcut), true)
	check("scroll in another window", takes(8, protocol.InputMouseScroll), true)
	c.srv.holdWindow(7, -time.Second)
	check("press once resized", takes(7, protocol.InputMouseDown), true)
}
