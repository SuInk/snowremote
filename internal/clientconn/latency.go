package clientconn

import (
	"sync"
	"time"

	"anyremote/internal/protocol"
)

// StreamStats and video travel independently. Remember only timestamps, never
// pixels or input content. Match in either order, on the client's monotonic clock.
type latencyStats struct {
	mu  sync.Mutex
	seq uint64
	streamTiming
}

type streamTiming struct {
	lastPing     time.Time
	pings        [3]int64
	count        int
	lastProbe    time.Time
	probes       [16]inputProbe
	frames       [256]arrival
	next         int
	lastResponse time.Time
	ms           float64
}

type inputProbe struct {
	id     uint64
	window uint32
	start  time.Time
	sent   uint64
}

type arrival struct {
	window uint32
	sent   uint64
	at     time.Time
}

func (l *latencyStats) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.streamTiming = streamTiming{}
}

// Three periodic pings span five seconds. Ignore one outlier without
// changing the raw RTT used by input pacing and typing retries.
func (l *latencyStats) network(ms int64, now time.Time) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastPing) > 2*clientPingInterval {
		l.count = 0
	}
	l.lastPing = now
	l.pings[l.count%3] = ms
	l.count++
	return l.median(ms)
}

func (l *latencyStats) median(fallback int64) int64 {
	if l.count < 3 {
		return fallback
	}
	a, b, c := l.pings[0], l.pings[1], l.pings[2]
	return max(min(a, b), min(max(a, b), c))
}

func (l *latencyStats) rtt(raw int64, now time.Time) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastPing) > 2*clientPingInterval {
		return raw
	}
	return l.median(raw)
}

func (l *latencyStats) sample(ev protocol.InputEvent, now time.Time) uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if ev.QueuedAt.IsZero() || now.Sub(l.lastProbe) < 200*time.Millisecond {
		return 0
	}
	l.lastProbe = now
	l.seq++
	l.probes[l.seq%16] = inputProbe{id: l.seq, window: ev.WindowID, start: ev.QueuedAt}
	return l.seq
}

func (l *latencyStats) match(p *inputProbe, f arrival) bool {
	if p.sent == 0 || p.sent != f.sent || p.window != f.window {
		return false
	}
	d := f.at.Sub(p.start)
	if d > 0 && d <= 3*time.Second && f.at.After(l.lastResponse) {
		l.ms = float64(d) / float64(time.Millisecond)
		l.lastResponse = f.at
	}
	*p = inputProbe{}
	return true
}

func (l *latencyStats) picture(v protocol.VideoFrame, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastProbe) > 3*time.Second {
		return
	}
	f := arrival{v.WindowID, v.TimestampUs, now}
	l.frames[l.next] = f
	l.next = (l.next + 1) % len(l.frames)
	for i := range l.probes {
		l.match(&l.probes[i], f)
	}
}

func (l *latencyStats) response(marks []protocol.InputFrame, now time.Time) float64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, m := range marks[:min(len(marks), 8)] {
		p := &l.probes[m.Probe%16]
		if m.Probe == 0 || p.id != m.Probe || p.window != m.WindowID {
			continue
		}
		p.sent = m.SentUs
		for _, f := range l.frames {
			if l.match(p, f) {
				break
			}
		}
	}
	if now.Sub(l.lastResponse) > 3*time.Second {
		return 0
	}
	return l.ms
}
