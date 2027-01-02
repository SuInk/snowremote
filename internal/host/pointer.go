package host

import (
	"bytes"
	"time"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// pointerEvery is how often to look whether the pointer changed its looks.
var pointerEvery = 60 * time.Millisecond

// watchPointer tells the phone what the mouse pointer looks like, now and whenever it changes, while
// the phone watches anything. A later watch (turn, c.pointers) takes over from this one. A pointer
// that is hidden, as while typing, keeps its last looks: the phone still has to show where it is.
func (c *clientConn) watchPointer(turn uint32) {
	ps, ok := c.srv.plat.(platform.PointerShaper)
	if !ok {
		return
	}
	ticker := time.NewTicker(pointerEvery)
	defer ticker.Stop()
	var told protocol.PointerShape
	for c.pointers.Load() == turn && c.streaming() {
		if s, ok := ps.PointerShape(); ok && !samePointer(s, told) {
			env, _ := protocol.NewEnvelope(protocol.MsgPointerShape, "", s)
			if c.sendEnvelope(env) == nil {
				told = s
			}
		}
		select {
		case <-c.closed:
			return
		case <-ticker.C:
		}
	}
}

func samePointer(a, b protocol.PointerShape) bool {
	return a.Hidden == b.Hidden && a.Width == b.Width && a.Height == b.Height && a.HotX == b.HotX && a.HotY == b.HotY && bytes.Equal(a.PNG, b.PNG)
}
