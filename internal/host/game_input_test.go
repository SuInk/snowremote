package host

import (
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
	"testing"
)

type gameRecorder struct {
	platform.Provider
	events []protocol.InputEvent
}

func (r *gameRecorder) InjectInput(ev protocol.InputEvent) error {
	r.events = append(r.events, ev)
	return nil
}

func TestGameHoldsEndOnDisconnect(t *testing.T) {
	r := &gameRecorder{}
	c := &clientConn{srv: &Server{plat: r}, closed: make(chan struct{})}
	key := protocol.InputEvent{Game: true, Kind: protocol.InputKeyDown, Key: "shift"}
	if key.Typed() {
		t.Fatal("game holds must not replay")
	}
	c.injectInput(key)
	c.injectInput(key)
	c.injectInput(protocol.InputEvent{Game: true, Kind: protocol.InputMouseDown, Button: 1})
	c.injectInput(protocol.InputEvent{Game: true, Kind: protocol.InputMouseUp, Button: 1})
	close(c.closed)
	c.game.release(c)
	c.injectInput(key)
	c.game.release(c)
	if len(r.events) != 4 || r.events[2].Kind != protocol.InputMouseUp || r.events[3].Kind != protocol.InputKeyUp || r.events[3].Key != "shift" {
		t.Fatalf("%+v", r.events)
	}
}
