package host

import (
	"context"
	"time"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// goneEvery is how often the host looks whether a watched window is still there. It says so once two
// looks in a row agree: a window may be hidden for a moment while its app draws it anew.
var goneEvery = 500 * time.Millisecond

// watchWindowGone tells the phone when the window it watches is closed, and when it is back.
func (c *clientConn) watchWindowGone(ctx context.Context, id uint32) {
	ch, ok := c.srv.plat.(platform.WindowChecker)
	if !ok || id == 0 || protocol.IsDisplayStream(id) {
		return
	}
	tk := time.NewTicker(goneEvery)
	defer tk.Stop()
	for was := false; ; {
		gone := ch.WindowGone(id)
		if !gone || was {
			c.tellGone(ctx, id, gone)
		}
		was = gone
		select {
		case <-ctx.Done():
			return
		case <-c.closed:
			return
		case <-tk.C:
		}
	}
}

func (c *clientConn) tellGone(ctx context.Context, id uint32, gone bool) {
	c.goneMu.Lock()
	defer c.goneMu.Unlock()
	if ctx.Err() != nil || c.goneTold[id] == gone { // a stream that ended says nothing after the next one
		return
	}
	if gone {
		if c.goneTold == nil {
			c.goneTold = map[uint32]bool{}
		}
		c.goneTold[id] = true
	} else {
		delete(c.goneTold, id)
	}
	out, _ := protocol.NewEnvelope(protocol.MsgWindowGone, "", protocol.WindowGone{WindowID: id, Gone: gone})
	_ = c.sendEnvelope(out)
	snap, _ := protocol.NewEnvelope(protocol.MsgStateSnapshot, "", c.srv.Snapshot()) // its list of windows
	_ = c.sendEnvelope(snap)
}
