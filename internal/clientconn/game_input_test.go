package clientconn

import (
	"testing"

	"anyremote/internal/protocol"
	"github.com/gorilla/websocket"
)

func TestGameMotionAccumulatesUntilButtonOrTargetChange(t *testing.T) {
	c := &Client{ws: &websocket.Conn{}}
	move := protocol.InputEvent{WindowID: 1, Kind: protocol.InputMouseMove, Game: true, DeltaX: 4, DeltaY: -3}
	for _, ev := range []protocol.InputEvent{move, move, {Kind: protocol.InputMouseDown, Game: true}, move, {WindowID: 2, Kind: protocol.InputMouseMove, Game: true, DeltaX: 2}, {WindowID: 2, Kind: protocol.InputMouseMove, RX: 0.5}} {
		if err := c.SendInput(ev); err != nil {
			t.Fatal(err)
		}
	}
	q := c.urgentInputs
	if len(q) != 4 || q[0].DeltaX != 8 || q[0].DeltaY != -6 || q[1].Kind != protocol.InputMouseDown || q[2].DeltaX != 4 || q[3].DeltaX != 2 || c.pendingMove.RX != 0.5 {
		t.Fatalf("queue %+v, pending %+v", q, c.pendingMove)
	}
}
