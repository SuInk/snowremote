package platform

import (
	"sync"
	"time"
)

// Windows can leave our process running on a disconnected desktop. A usable
// handle from OpenInputDesktop doesn't tell us whether anyone is attached.
type winAttachment uint8

const (
	winUnknown winAttachment = iota
	winLocal
	winRDP
	winDisconnected
)

type winSession struct {
	attachment winAttachment
	generation uint64 // also catches a disconnect and return between two frames
}

const sessionPoll = 250 * time.Millisecond

// Share WTS queries between streams, input and the host's lock watcher.
type winSessionCache struct {
	mu      sync.Mutex
	next    time.Time
	session winSession
}

func (c *winSessionCache) current(now time.Time, query func() winAttachment) winSession {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !now.Before(c.next) {
		c.next = now.Add(sessionPoll)
		// During a switch WTS can fail or report a transitional state.
		// Before the first successful query, keep ordinary capture working.
		if a := query(); a != winUnknown && a != c.session.attachment {
			c.session = winSession{a, c.session.generation + 1}
		}
	}
	return c.session
}
