package host

import (
	"sync"
	"time"

	"anyremote/internal/transport"
)

// Compare two physical paths by latency and loss. A Tailscale path is a
// standby while WebRTC is healthy, even if its probes are faster. Probe
// both to detect a stalled direct path and to switch back on recovery.
const (
	// Leave room for jitter between failing over and preferring P2P again.
	wayDegraded  = 150 * time.Millisecond // RTT plus probe loss penalty
	wayRecovered = 125 * time.Millisecond
	wayNeeds     = 12                    // answers from both before they are compared
	wayGain      = 15 * time.Millisecond // the other must be this much quicker, and a quarter
	wayFor       = 3 * time.Second       // all this time
	wayHold      = 10 * time.Second      // after a move, twice as long after each
	wayHolds     = 2 * time.Minute       // but no longer
	wayCalm      = 5 * time.Minute       // without a move the holding begins anew
	waySilent    = 5                     // probes in a row without an answer: that way is dead
)

// wayPicker says which of two ways to take, the first unless the second did better.
type wayPicker struct {
	mu     sync.Mutex
	of     [2]any // what was compared; with others it begins anew
	other  bool   // the second
	better time.Time
	moved  time.Time
	hold   time.Duration
}

func (w *wayPicker) second() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.other
}

// pause forgets how long one was the better, as nothing is measured now.
func (w *wayPicker) pause() {
	w.mu.Lock()
	w.better = time.Time{}
	w.mu.Unlock()
}

// compare takes how both do now, and reports whether it changed its mind.
func (w *wayPicker) compare(now time.Time, of [2]any, first, second transport.Look, standby bool) (moved bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.of != of {
		w.of, w.other, w.better, w.moved, w.hold = of, false, time.Time{}, time.Time{}, wayHold
	}
	cur, alt := first, second
	if w.other {
		cur, alt = second, first
	}
	move := func() bool {
		if !w.moved.IsZero() {
			w.hold = min(2*w.hold, wayHolds)
			if now.Sub(w.moved) > wayCalm {
				w.hold = wayHold
			}
		}
		w.other, w.better, w.moved = !w.other, time.Time{}, now
		return true
	}
	if cur.N > 0 && cur.Missed >= waySilent && alt.N > 0 && alt.Missed < waySilent/2 {
		return move()
	}
	a, b := cur.Cost(), alt.Cost()
	quicker := a-b >= wayGain && b <= a*3/4
	if standby {
		if w.other {
			quicker = quicker || max(b, first.RecentRTT) <= wayRecovered
		} else {
			quicker = quicker && max(a, first.RecentRTT) >= wayDegraded
		}
	}
	if cur.N < wayNeeds || alt.N < wayNeeds || alt.Missed >= waySilent/2 && alt.Missed > cur.Missed || !quicker {
		w.better = time.Time{}
		return false
	}
	if w.better.IsZero() {
		w.better = now
	}
	if now.Sub(w.better) < wayFor || !w.moved.IsZero() && now.Sub(w.moved) < w.hold {
		return false
	}
	return move()
}
