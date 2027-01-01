package mobilecore

import (
	"sync"
	"time"

	"anyremote/internal/remotedesk"
)

type desktopDisplay struct {
	mu                   sync.Mutex
	vnc                  bool
	originalW, originalH int
	appliedW, appliedH   int
}

func validDesktopSize(w, h int) bool {
	return w >= 200 && w <= 1920 && h >= 200 && h <= 1920 && w%2 == 0 && h%2 == 0
}

// ResizeDesktop runs off the UI thread. Confirm against the actual framebuffer,
// not just a successful write. A zero pair relinquishes control of the display.
func (c *Core) ResizeDesktop(sessionID int64, w, h int) string {
	c.deskMu.Lock()
	s, d, gen := c.desk, c.deskDisplay, c.deskGen
	c.deskMu.Unlock()
	if s == nil || d == nil || int64(gen) != sessionID {
		return "closed"
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	live := func() bool {
		c.deskMu.Lock()
		defer c.deskMu.Unlock()
		return c.deskGen == gen && c.desk == s
	}
	if !live() {
		return "closed"
	}
	currentW, currentH := s.Size()
	if w == 0 && h == 0 {
		// RDP has no separate physical monitor. Keep the negotiated session.
		if !d.vnc || !d.owns(currentW, currentH) {
			return "ok"
		}
		w, h = d.originalW, d.originalH
	} else if !validDesktopSize(w, h) {
		return "invalid"
	}
	if w == currentW && h == currentH {
		return "ok"
	}
	if d.vnc && !d.owns(currentW, currentH) {
		d.originalW, d.originalH = currentW, currentH
	}
	for i := 0; !s.CanResize(); i++ {
		if !live() {
			return "closed"
		}
		if i >= 20 {
			return "unsupported"
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := s.Resize(w, h); err != nil {
		return "denied"
	}
	for i := 0; i < 40; i++ {
		if !live() {
			return "closed"
		}
		if s.ResizeDenied() {
			return "denied"
		}
		if x, y := s.Size(); x == w && y == h {
			d.appliedW, d.appliedH = w, h
			return "ok"
		}
		time.Sleep(100 * time.Millisecond)
	}
	return "timeout"
}

func (d *desktopDisplay) owns(w, h int) bool {
	return w == d.appliedW && h == d.appliedH && (w != d.originalW || h != d.originalH)
}

// Restore only our own change, never an intervening change by another viewer.
func (d *desktopDisplay) restore(s remotedesk.Session) {
	if !d.mu.TryLock() {
		return
	}
	defer d.mu.Unlock()
	if d.owns(s.Size()) && s.CanResize() {
		done := make(chan struct{})
		go func() { _ = s.Resize(d.originalW, d.originalH); close(done) }()
		select {
		case <-done:
		case <-time.After(300 * time.Millisecond):
		}
	}
}
