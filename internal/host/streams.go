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
	ctrl       platform.StreamController
	showCursor bool

	seq        atomic.Uint32 // this window's frame numbers, so the device can spot one lost
	needKey    atomic.Bool   // a video picture was lost: send nothing until a keyframe
	lastKeyReq atomic.Int64  // when a keyframe was last asked for (unix ms)
	lastHash   atomic.Uint64 // JPEG: the last picture, to skip an identical one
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
