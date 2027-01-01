package host

import (
	"context"
	"time"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// While the computer puts windows in place for a phone (making its phone-shaped screen, filling it,
// 跟随手机 of one window), what is under a finger isn't what the phone still shows. The phone is told,
// and its clicks are dropped until that is over.

// resizeSettle is how long a window takes to draw itself at a size it was given; resizeMost is how
// long an app may take to answer.
const (
	resizeSettle = 500 * time.Millisecond
	resizeMost   = 3 * time.Second
)

// arrangeMost is the longest the phone is held back without a break. Making and reshaping a screen
// takes seconds at most; one that keeps being made over (an app whose window never fits, a screen
// that won't take a shape) would otherwise leave the phone behind "正在调整窗口…" for good.
var arrangeMost = 12 * time.Second

// holdWindow notes that a window's size changes for at most d from now.
func (s *Server) holdWindow(id uint32, d time.Duration) {
	s.holdMu.Lock()
	defer s.holdMu.Unlock()
	if s.holds == nil {
		s.holds = map[uint32]time.Time{}
	}
	now := time.Now()
	for w, until := range s.holds {
		if now.After(until) {
			delete(s.holds, w)
		}
	}
	s.holds[id] = now.Add(d)
	if s.holdWake != nil {
		close(s.holdWake)
		s.holdWake = make(chan struct{})
	}
}

func (s *Server) windowHoldState(id uint32) (until time.Time, wake <-chan struct{}) {
	s.holdMu.Lock()
	defer s.holdMu.Unlock()
	if s.holdWake == nil {
		s.holdWake = make(chan struct{})
	}
	return s.holds[id], s.holdWake
}

// arranging reports whether a window, or a display's windows, are being put in place.
func (s *Server) arranging(id uint32) bool {
	if protocol.IsDisplayStream(id) {
		a, ok := s.plat.(platform.Arranger)
		on := ok && a.Arranging()
		s.holdMu.Lock()
		defer s.holdMu.Unlock()
		now := time.Now()
		switch {
		case !on:
			s.arrangeFrom = time.Time{}
		case s.arrangeFrom.IsZero():
			s.arrangeFrom = now
		case now.Sub(s.arrangeFrom) > arrangeMost:
			return false // taking too long: the phone goes on as it is
		}
		return on
	}
	s.holdMu.Lock()
	defer s.holdMu.Unlock()
	return time.Now().Before(s.holds[id])
}

// watchArranging tells the phone when that starts and ends for a stream. What it was told is kept
// for the connection: a stream started again goes on from where the last one left it.
func (c *clientConn) watchArranging(ctx context.Context, id uint32) {
	defer func() {
		c.streamMu.Lock()
		_, again := c.streams[id]
		c.streamMu.Unlock()
		if !again {
			c.tellArranging(id, false)
		}
	}()

	if !protocol.IsDisplayStream(id) {
		// Single-window holds are purely driven by holdWindow(id, d): zero polling when idle.
		for {
			until, wake := c.srv.windowHoldState(id)
			remaining := time.Until(until)
			if remaining > 0 {
				c.tellArranging(id, true)
				timer := time.NewTimer(remaining)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-wake:
					timer.Stop()
				case <-timer.C:
				}
				continue
			}
			c.tellArranging(id, false)
			select {
			case <-ctx.Done():
				return
			case <-wake:
			}
		}
	}

	// Whole-display arranging only exists on platforms implementing platform.Arranger.
	if _, ok := c.srv.plat.(platform.Arranger); !ok {
		c.tellArranging(id, false)
		return
	}

	const (
		activePoll = 50 * time.Millisecond
		idlePoll   = 200 * time.Millisecond
	)
	interval := activePoll
	tk := time.NewTicker(interval)
	defer tk.Stop()
	for {
		on := c.srv.arranging(id)
		c.tellArranging(id, on)
		want := idlePoll
		if on {
			want = activePoll
		}
		if want != interval {
			interval = want
			tk.Reset(interval)
		}
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
		}
	}
}

func (c *clientConn) tellArranging(id uint32, on bool) {
	c.arrangeMu.Lock()
	defer c.arrangeMu.Unlock()
	if c.arrangeTold[id] == on {
		return
	}
	if c.arrangeTold == nil {
		c.arrangeTold = map[uint32]bool{}
	}
	c.arrangeTold[id] = on
	out, _ := protocol.NewEnvelope(protocol.MsgArranging, "", protocol.Arranging{WindowID: id, On: on})
	_ = c.sendEnvelope(out)
}

// takesInput reports whether an event goes to the computer now. Keys do: they go to the window
// wherever it is (a phone holds its own back). A button let go does when it was pressed before.
func (c *clientConn) takesInput(ev protocol.InputEvent) bool {
	switch ev.Kind {
	case protocol.InputMouseUp:
		dropped := c.droppedPress
		c.droppedPress = false
		return !dropped
	case protocol.InputMouseDown:
		c.droppedPress = c.srv.arranging(ev.WindowID)
		return !c.droppedPress
	case protocol.InputMouseMove, protocol.InputMouseDrag, protocol.InputMouseScroll:
		return !c.srv.arranging(ev.WindowID)
	}
	return true
}
