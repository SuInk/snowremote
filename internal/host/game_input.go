package host

import (
	"sync"

	"anyremote/internal/protocol"
)

// The network reader and WebRTC can race with disconnect. Serialize the
// actual injection with cleanup so a late press cannot outlive the session.
type gameHolds struct {
	mu sync.Mutex
	up map[string]protocol.InputEvent
}

func (g *gameHolds) input(c *clientConn, ev protocol.InputEvent) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if c.isClosed() {
		return
	}
	var id string
	switch ev.Kind {
	case protocol.InputMouseMove:
		if !c.srv.arranging(ev.WindowID) {
			c.applyInput(ev)
		}
		return
	case protocol.InputMouseDown, protocol.InputMouseUp:
		if ev.Button < 0 || ev.Button > 2 {
			return
		}
		id = "mouse" + string(rune('0'+ev.Button))
	case protocol.InputKeyDown, protocol.InputKeyUp:
		if len(ev.Key) == 0 || len(ev.Key) > 12 {
			return
		}
		id = "key" + ev.Key
	default:
		return
	}
	up, held := g.up[id]
	if ev.Kind == protocol.InputMouseUp || ev.Kind == protocol.InputKeyUp {
		if held {
			delete(g.up, id)
			c.applyInput(up)
		}
		return
	}
	if held || len(g.up) >= 64 || c.srv.arranging(ev.WindowID) {
		return
	}
	if g.up == nil {
		g.up = make(map[string]protocol.InputEvent)
	}
	ev.Modifiers = nil
	up = ev
	if ev.Kind == protocol.InputMouseDown {
		up.Kind = protocol.InputMouseUp
	} else {
		up.Kind = protocol.InputKeyUp
	}
	g.up[id] = up
	c.applyInput(ev)
}

func (g *gameHolds) release(c *clientConn) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, up := range g.up {
		c.applyInput(up)
	}
	g.up = nil
}
