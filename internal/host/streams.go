package host

import (
	"context"
	"sync/atomic"

	"anyremote/internal/platform"
)

// winStream is one window's picture going to a device. A device may watch several windows at
// once (split screen): each has its own capture, frame numbers and keyframe state.
type winStream struct {
	winID      uint32
	cancel     context.CancelFunc
	ctrl       platform.StreamController // set once the capture runs, under streamMu: read it with control
	showCursor atomic.Bool

	// Under optsMu: the settings asked for, and as last sent to ctrl (clientConn.tune).
	opts, sent platform.StreamOptions

	seq        atomic.Uint32 // this window's frame numbers, so the device can spot one lost
	needKey    atomic.Bool   // a video picture was lost: send nothing until a keyframe
	lastKeyReq atomic.Int64  // when a keyframe was last asked for (unix ms)
	way        atomic.Int32  // how the last video picture went (pictureWay)
	lastHash   atomic.Uint64 // JPEG: the last picture, to skip an identical one
}

// control is the stream's controller, or nil while the capture is still starting.
func (c *clientConn) control(ws *winStream) platform.StreamController {
	if ws == nil {
		return nil
	}
	c.streamMu.Lock()
	defer c.streamMu.Unlock()
	return ws.ctrl
}

// streamOp is one thing a device asked of its streams: starting, changing or stopping them.
type streamOp struct {
	run func()
	// starts: it starts a stream; replaces: it ends every stream there was, so starts that are
	// still waiting before it needn't be made at all.
	starts, replaces bool
}

// queueStreamOp runs the device's stream requests one after another, in order, apart from its other
// messages: a whole display's stream can take the computer seconds to start (its virtual screen),
// and a connection that answered nothing meanwhile was taken for a lost one.
func (c *clientConn) queueStreamOp(op streamOp) {
	c.streamOpMu.Lock()
	defer c.streamOpMu.Unlock()
	if op.replaces {
		kept := c.streamOps[:0]
		for _, o := range c.streamOps {
			if !o.starts {
				kept = append(kept, o)
			}
		}
		c.streamOps = kept
	}
	c.streamOps = append(c.streamOps, op)
	if !c.streamOpBusy {
		c.streamOpBusy = true
		go c.runStreamOps()
	}
}

func (c *clientConn) runStreamOps() {
	for {
		c.streamOpMu.Lock()
		if len(c.streamOps) == 0 {
			c.streamOpBusy = false
			c.streamOpMu.Unlock()
			return
		}
		op := c.streamOps[0]
		c.streamOps = append([]streamOp(nil), c.streamOps[1:]...)
		c.streamOpMu.Unlock()
		if c.isClosed() {
			continue // close stopped the streams
		}
		op.run()
		if op.starts && c.isClosed() {
			c.stopStream() // the device left while it started: close may have come too early to stop it
		}
	}
}

func (c *clientConn) isClosed() bool {
	select {
	case <-c.closed:
		return true
	default:
		return false
	}
}

// stream is the window's stream, or nil. Callers don't hold streamMu.
func (c *clientConn) stream(winID uint32) *winStream {
	c.streamMu.Lock()
	defer c.streamMu.Unlock()
	return c.streams[winID]
}

// primaryStream is the window opened first (or alone): the one ABR and popups follow.
func (c *clientConn) primaryStream() *winStream {
	c.streamMu.Lock()
	defer c.streamMu.Unlock()
	return c.streams[c.primary]
}

func (c *clientConn) streaming() bool {
	c.streamMu.Lock()
	defer c.streamMu.Unlock()
	return len(c.streams) > 0
}

// stopWindowStream stops one window's stream (0: all of them).
func (c *clientConn) stopWindowStream(winID uint32) {
	c.streamMu.Lock()
	var stop []*winStream
	for id, s := range c.streams {
		if winID == 0 || id == winID {
			stop = append(stop, s)
			delete(c.streams, id)
		}
	}
	if _, ok := c.streams[c.primary]; !ok {
		c.primary = 0
		for id := range c.streams {
			c.primary = id
			break
		}
	}
	c.streamMu.Unlock()
	for _, s := range stop {
		s.cancel()
	}
	if len(stop) > 0 {
		c.srv.syncSleepAssertion()
	}
}
