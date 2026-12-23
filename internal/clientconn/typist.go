package clientconn

import (
	"crypto/rand"
	"encoding/hex"
	"slices"
	"sync"
	"time"

	"anyremote/internal/protocol"
)

// A key that was sent isn't a key that arrived: what the direct connection still had under way is gone
// when the phone changes networks. So the computer answers for keys and text, and what it doesn't answer
// for is sent again, over the next connection too.

const (
	typedKeep  = 60 * time.Second       // typed longer ago than this, it would surprise more than help
	typedMost  = 2000                   // events kept
	typedAgain = 700 * time.Millisecond // at least this long without an answer before sending again
)

type typed struct {
	ev   protocol.InputEvent
	at   time.Time // typed
	sent time.Time
}

// typist numbers what is typed on one computer, over all connections to it.
type typist struct {
	mu      sync.Mutex
	id      string
	seq     uint64
	waiting []typed // not answered for, in order
	cli     *Client // sends them again
	busy    bool    // watch runs
}

var (
	typistsMu sync.Mutex
	typists   = map[string]*typist{} // by host ID
)

func typistFor(host string) *typist {
	typistsMu.Lock()
	defer typistsMu.Unlock()
	t := typists[host]
	if t == nil {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		t = &typist{id: hex.EncodeToString(b)}
		typists[host] = t
	}
	return t
}

// TypeLater keeps a key or text for the next connection to a computer that was connected to before
// and answers for them. Anything else is dropped.
func TypeLater(host string, ev protocol.InputEvent) {
	typistsMu.Lock()
	t := typists[host]
	typistsMu.Unlock()
	if t != nil && ev.Typed() {
		t.add(ev, nil)
	}
}

// ForgetTyped drops what wasn't answered for: the user left the computer.
func ForgetTyped(host string) {
	typistsMu.Lock()
	t := typists[host]
	typistsMu.Unlock()
	if t != nil {
		t.mu.Lock()
		t.waiting = nil
		t.mu.Unlock()
	}
}

// add numbers an event about to be sent over cli, or later when that is nil.
func (t *typist) add(ev protocol.InputEvent, cli *Client) protocol.InputEvent {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	t.prune(now)
	t.seq++
	ev.Typist, ev.Seq = t.id, t.seq
	w := typed{ev: ev, at: now}
	if cli != nil {
		t.cli = cli
		w.sent = now
	}
	t.waiting = append(t.waiting, w)
	ev.From = t.waiting[0].ev.Seq
	if !t.busy {
		t.busy = true
		go t.watch()
	}
	return ev
}

func (t *typist) prune(now time.Time) {
	t.waiting = slices.DeleteFunc(t.waiting, func(w typed) bool { return now.Sub(w.at) > typedKeep })
	if over := len(t.waiting) - typedMost + 1; over > 0 {
		t.waiting = slices.Delete(t.waiting, 0, over)
	}
}

func (t *typist) acked(a protocol.InputAck) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if a.Typist == t.id {
		t.waiting = slices.DeleteFunc(t.waiting, func(w typed) bool { return w.ev.Seq <= a.Seq })
	}
}

// resume sends what waits over a new connection.
func (t *typist) resume(cli *Client) {
	t.mu.Lock()
	t.cli = cli
	t.mu.Unlock()
	t.again(0)
}

// watch sends again what isn't answered for, until nothing waits.
func (t *typist) watch() {
	after, first := typedAgain, uint64(0)
	for {
		time.Sleep(100 * time.Millisecond)
		t.mu.Lock()
		t.prune(time.Now())
		if len(t.waiting) == 0 {
			t.busy = false
			t.mu.Unlock()
			return
		}
		if s := t.waiting[0].ev.Seq; s != first {
			first, after = s, typedAgain
		}
		least := typedAgain
		if t.cli != nil {
			least = max(least, 3*time.Duration(t.cli.rttMs.Load())*time.Millisecond)
		}
		t.mu.Unlock()
		// Less often each time, on a line that is slow rather than broken.
		if t.again(max(after, least)) {
			after = min(2*after, 5*time.Second)
		}
	}
}

// again sends everything waiting when the oldest was sent longer than d ago. Over the WebSocket: the
// direct connection may be what lost them.
func (t *typist) again(d time.Duration) bool {
	t.mu.Lock()
	cli := t.cli
	now := time.Now()
	if cli == nil || len(t.waiting) == 0 || now.Sub(t.waiting[0].sent) < d {
		t.mu.Unlock()
		return false
	}
	from := t.waiting[0].ev.Seq
	out := make([]protocol.InputEvent, len(t.waiting))
	for i := range t.waiting {
		t.waiting[i].sent = now
		out[i] = t.waiting[i].ev
		out[i].From = from
	}
	t.mu.Unlock()
	for _, ev := range out {
		if cli.sendControl(protocol.MsgInputEvent, ev) != nil {
			return false // the next connection takes them
		}
	}
	return true
}
