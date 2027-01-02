package transport

import (
	"encoding/binary"
	"fmt"
	"slices"
	"time"
)

// Which of two ways is the quicker, the one in use and the one kept beside it? Both are asked at the
// same moments with a probe, which the other side answers at once with a report that has the probe's
// time in it (mediaEcho). A way nobody uses is measured like that too. Older versions don't
// send the time back; then nothing is known.
const (
	AskEvery = 250 * time.Millisecond

	mediaEcho = 0xffffffff // in place of a window in a report

	askKept  = 32 // 8 s of them
	askGone  = time.Second
	lossCost = 300 * time.Millisecond // of a way that loses every packet: each costs its picture another trip or more
)

type mediaAsk struct {
	clock uint32
	at    time.Time
	took  time.Duration // 0: no answer yet
}

// Look is how a way did lately.
type Look struct {
	MediaRTT  time.Duration // smoothed packet feedback, including when only one path exists
	N         int           // probes answered
	Lost      int           // and not
	Missed    int           // the newest ones, in a row, without an answer yet
	RTT       time.Duration // between a usual one and a slow one
	RecentRTT time.Duration // the most recent second of replies, to notice new congestion
}

func (l Look) String() string {
	return fmt.Sprintf("%d ms (%d of %d lost)", l.RTT.Milliseconds(), l.Lost, l.N+l.Lost)
}

// Cost is how late the way makes pictures, as far as ways are compared.
func (l Look) Cost() time.Duration {
	if l.N == 0 {
		return time.Hour
	}
	lost := max(0, l.Lost-1) // one says little
	return l.RTT + lossCost*time.Duration(lost)/time.Duration(l.N+l.Lost)
}

func (s *mediaSender) askNow() {
	s.mu.Lock()
	s.ask = true
	s.mu.Unlock()
	s.kick()
}

func (s *mediaSender) asking(now time.Time) []byte {
	s.ask = false
	if len(s.asks) >= askKept {
		s.asks = append(s.asks[:0], s.asks[len(s.asks)-askKept+1:]...)
	}
	s.asks = append(s.asks, mediaAsk{clock: s.clock(now), at: now})
	return s.head(mediaProbe, 0, now, nil)
}

// answered looks for a probe's time in the last part of a report.
func (s *mediaSender) answered(r []byte, now time.Time) (yes bool) {
	for ; len(r) >= 8; r = r[8:] {
		if binary.BigEndian.Uint32(r) != mediaEcho {
			continue
		}
		yes = true
		for i := range s.asks {
			if a := &s.asks[i]; a.clock == binary.BigEndian.Uint32(r[4:]) && a.took == 0 {
				a.took = max(1, now.Sub(a.at))
			}
		}
	}
	return yes
}

func (s *mediaSender) look(now time.Time) (l Look) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed && s.rttKnown && now.Sub(s.heard) <= 3*time.Second {
		l.MediaRTT = s.rtt
	}
	var took []time.Duration
	for _, a := range s.asks {
		if now.Sub(a.at) > (askKept+4)*AskEvery {
			continue // from before a pause
		}
		switch {
		case a.took != 0:
			took = append(took, a.took)
			l.Missed = 0
			continue
		case now.Sub(a.at) > askGone:
			l.Lost++
		}
		l.Missed++
	}
	if l.N = len(took); l.N > 0 {
		recent := took[max(0, len(took)-int(time.Second/AskEvery)):]
		for _, d := range recent {
			l.RecentRTT += d
		}
		l.RecentRTT /= time.Duration(len(recent))
		slices.Sort(took)
		l.RTT = (took[l.N/2] + took[l.N*9/10]) / 2
	}
	return l
}
