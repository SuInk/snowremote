package host

import (
	"os"
	"sync"
	"time"

	"anyremote/internal/platform"
)

const (
	// boostWait is how long pictures must come through quickly before more is sent: by then the
	// sender's own pace (transport/media.go) has grown to what the boost needs.
	boostWait    = 4 * time.Second
	boostMaxWait = 10 * time.Minute
	boostQueueMs = 60.0 // pictures usually waiting longer than this on their way: the network is full
	maxFPS       = 60
	maxBoostFPS  = platform.MaxStreamFPS
	maxPhoneHz   = 120 // of a phone-shaped screen: no phone shows more
)

// streamBoost says when a device gets more than usual: a higher bitrate, and up to 144 pictures a second
// where its screen shows them. Any network may, near or far, once pictures come through without
// queueing. It ends as soon as they queue, and each time that happens the next try waits longer.
type streamBoost struct {
	mu     sync.Mutex
	may    bool // the device wants it: it isn't on a metered network or a relay
	on     bool
	since  time.Time // of the last trouble, or of the start
	onAt   time.Time
	wait   time.Duration
	recent ackWindow
	base   baseDelay
}

// allow says whether the device wants it. The caller retunes the streams.
func (b *streamBoost) allow(on bool, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if on && !b.may {
		b.since, b.wait = now, boostWait
	}
	b.may = on
	b.on = b.on && on
}

func (b *streamBoost) allowed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.may
}

func (b *streamBoost) active() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.on
}

// observe takes one acknowledged picture and reports whether the boost began or ended.
func (b *streamBoost) observe(now time.Time, deliveryMs float64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.may {
		return false
	}
	usual, _, ok := b.recent.usual(abrSample{at: now, deliveryMs: deliveryMs})
	queue := b.base.queueMs(deliveryMs, usual, now)
	switch {
	case !ok:
		return false
	case queue > boostQueueMs:
		return b.troubleLocked(now)
	case !b.on && now.Sub(b.since) >= b.wait:
		b.on, b.onAt = true, now
		return true
	}
	return false
}

// trouble notes that a picture couldn't be sent, and reports whether that ended the boost.
func (b *streamBoost) trouble(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.may && b.troubleLocked(now)
}

func (b *streamBoost) troubleLocked(now time.Time) bool {
	b.since = now
	if !b.on {
		return false
	}
	b.on = false
	b.recent = b.recent[:0]
	if now.Sub(b.onAt) < time.Minute {
		b.wait = min(3*b.wait, boostMaxWait)
	} else {
		b.wait = boostWait
	}
	return true
}

// screen120 (ANYREMOTE_SCREEN_120=1) has phone-shaped screens made at 120 Hz. Off until that was
// tried on a real Mac: one that didn't take it would leave the phone without its screen for seconds.
func screen120() bool { return os.Getenv("ANYREMOTE_SCREEN_120") == "1" }

// tune is opts with what the network allows on top.
func (c *clientConn) tune(opts platform.StreamOptions) platform.StreamOptions {
	want := int(c.wantFPS.Load())
	opts.Boost = c.boost.active()
	switch {
	case !opts.Boost:
		opts.MaxFPS = min(opts.MaxFPS, maxFPS)
	case opts.MaxFPS >= maxFPS && want > maxFPS:
		opts.MaxFPS = min(want, maxBoostFPS)
	}
	if want > 0 && opts.MaxFPS > want {
		opts.MaxFPS = want
	}
	return opts
}

// setOptions gives a stream new settings, and keeps them for when the boost begins or ends.
func (c *clientConn) setOptions(ws *winStream, opts platform.StreamOptions) {
	c.optsMu.Lock()
	defer c.optsMu.Unlock()
	ws.opts = opts
	if ctrl := c.control(ws); ctrl != nil {
		ws.sent = c.tune(opts)
		ctrl.Update(ws.sent)
	}
}

// retune gives the streams whose settings the boost changed the new ones.
func (c *clientConn) retune() {
	c.streamMu.Lock()
	list := make([]*winStream, 0, len(c.streams))
	for _, ws := range c.streams {
		list = append(list, ws)
	}
	c.streamMu.Unlock()
	c.optsMu.Lock()
	defer c.optsMu.Unlock()
	for _, ws := range list {
		ctrl := c.control(ws)
		if ctrl == nil {
			continue // startStream does it once the capture runs
		}
		if o := c.tune(ws.opts); o != ws.sent {
			ws.sent = o
			ctrl.Update(o)
		}
	}
}
