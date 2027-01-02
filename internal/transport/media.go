package transport

import (
	"encoding/binary"
	"math/bits"
	"slices"
	"sync"
	"time"

	"anyremote/internal/protocol"
)

// The picture's own way over a direct connection: RTP packets instead of the "frames" data channel
// (and over Tailscale, UDP packets instead of the WebSocket: tailnet_media.go).
// A data channel is SCTP, which halves its window for every lost packet and holds everything behind
// one: at 1% loss pictures came a second late. Here
//   - a lost packet is sent again as soon as the ones after it are reported (mediaSender.onReport);
//   - on a network that loses packets and is far away, parity makes up for them without the trip;
//   - only a growing delay, or heavy loss, slows the sending down, not a stray lost packet;
//   - packets leave evenly rather than in a burst per picture;
//   - a keyframe overtakes the pictures before it that are still missing.
//
// A media packet is: kind (1) number (4) send time in µs (4), then for a picture's chunk: window (4)
// picture (4) its length (4) chunk (2) flags (1). A report is described at mediaReport.
const (
	mediaProbe  = 0 // asks whether the other side takes media at all
	mediaData   = 1
	mediaParity = 2

	mediaHead      = 9
	mediaChunkHead = 15
	mediaChunk     = 1080 // with every header and both seals still under a 1280-byte packet
	mediaBlock     = 32   // data chunks sharing parity, at most
	mediaMaxFrame  = 24 << 20
	mediaKeyFlag   = 1

	mediaRing     = 8192 // packets remembered for sending again
	mediaSeen     = 512  // packets a report covers
	mediaGiveUp   = time.Second
	mediaSilence  = 3 * time.Second
	mediaMinRate  = 40e3 // bytes a second
	mediaMaxRate  = 40e6
	mediaRate0    = 4e6
	mediaLANRate0 = 16e6                   // uncongested <10ms LAN floor so Retina keyframes & boost bursts don't stall 50-180ms in pacer
	mediaTelling  = 320e3                  // with less than this arriving, too little was sent to tell what the network takes
	mediaMaxQueue = 200 * time.Millisecond // of pictures waiting to leave: more are skipped
)

// blocks says how a picture of n chunks is split for parity: chunk i is number i/nb of block i%nb.
func mediaBlocks(n int) int { return (n + mediaBlock - 1) / mediaBlock }

func mediaBlockLen(n, nb, b int) int { return (n - b + nb - 1) / nb }

type mediaPkt struct {
	win, frame uint32
	kind       byte
	body       []byte // chunk header and chunk
	born       time.Time
}

type mediaSent struct {
	seq  uint32
	p    *mediaPkt // only while open; the retry queue owns any retransmission
	at   time.Time
	open bool // neither reported nor given up
}

type mediaSender struct {
	write func(plain []byte) // seals and sends one packet
	start time.Time

	mu      sync.Mutex
	closed  bool
	wake    chan struct{}
	stop    chan struct{}
	seq     uint32
	frames  map[uint32]uint32 // per window: the last picture queued
	next    map[uint32]uint32 // per window: the picture the other side waits for
	queue   []*mediaPkt
	again   []*mediaPkt
	waiting int // bytes in both
	ring    [mediaRing]mediaSent
	low     uint32 // every packet before it is settled

	asked     time.Time // the last probe
	heard     time.Time // the last report
	unheard   time.Time // the first packet since then
	rtt       time.Duration
	rttKnown  bool
	rate      float64
	tokens    float64
	paidAt    time.Time
	delay0    uint32 // one-way delays are told from the first one
	delays    bool
	base      float64 // ms: the least delay in this window and the one before
	prevBase  float64
	baseAt    time.Time
	highSince time.Time // the delay has been high since
	cutAt     time.Time
	loss      float64 // recent share of packets lost: up at once, down slowly
	lossN     int
	lostN     int
	toldN     int // the same two since the last takeLoss
	toldLost  int
	ackBytes  int
	ackAt     time.Time
	asks      []mediaAsk // the last ones, see look.go
	ask       bool       // one is to be sent
	got       float64    // bytes a second arriving
	lately    [5]float64 // got over the last second, newest first
	goodRate  float64    // last delivery rate on this path without a queue
	goodRTT   time.Duration
}

func newMediaSender(write func([]byte)) *mediaSender {
	now := time.Now()
	s := &mediaSender{
		write: write, start: now, wake: make(chan struct{}, 1), stop: make(chan struct{}),
		frames: map[uint32]uint32{}, next: map[uint32]uint32{}, low: 1,
		rate: mediaRate0, paidAt: now, ackAt: now, rtt: 50 * time.Millisecond,
	}
	go s.run()
	return s
}

func (s *mediaSender) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		close(s.stop)
	}
}

// live says whether the other side takes media: it answered, and hasn't fallen silent.
func (s *mediaSender) live() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.closed && !s.heard.IsZero() && (s.unheard.IsZero() || time.Since(s.unheard) < mediaSilence)
}

func (s *mediaSender) buffered() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.waiting
}

// send queues a picture (an encoded video frame), or returns ErrFrameSkipped with too much waiting.
func (s *mediaSender) send(win uint32, raw []byte, key bool) error {
	n := (len(raw) + mediaChunk - 1) / mediaChunk
	if n == 0 || len(raw) > mediaMaxFrame {
		return ErrFrameSkipped
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if key {
		s.resumeAfterStandby(now)
		for _, p := range s.queue {
			if p.win == win && p.body[14]&mediaKeyFlag != 0 {
				return ErrFrameSkipped // the last keyframe is still leaving: replacing it, none would ever get there
			}
		}
		// The other side goes on from this one: what is left of the pictures before it needn't go.
		s.queue, s.again = s.without(s.queue, win), s.without(s.again, win)
	}
	if s.waiting > 64*1024 && float64(s.waiting) > s.rate*mediaMaxQueue.Seconds() {
		return ErrFrameSkipped
	}
	s.frames[win]++
	frame := s.frames[win]
	flags := byte(0)
	if key {
		flags = mediaKeyFlag
	}
	add := func(kind byte, idx int, chunk []byte) {
		body := make([]byte, mediaChunkHead, mediaChunkHead+len(chunk))
		binary.BigEndian.PutUint32(body, win)
		binary.BigEndian.PutUint32(body[4:], frame)
		binary.BigEndian.PutUint32(body[8:], uint32(len(raw)))
		binary.BigEndian.PutUint16(body[12:], uint16(idx))
		body[14] = flags
		s.queue = append(s.queue, &mediaPkt{win: win, frame: frame, kind: kind, body: append(body, chunk...), born: now})
		s.waiting += len(body) + len(chunk)
	}
	queueBefore := s.waiting
	chunk := func(i int) []byte { return raw[i*mediaChunk : min(len(raw), (i+1)*mediaChunk)] }
	for i := 0; i < n; i++ {
		add(mediaData, i, chunk(i))
	}
	nb := mediaBlocks(n)
	for b := 0; b < nb; b++ {
		k := mediaBlockLen(n, nb, b)
		m := s.parity(k, n, key, queueBefore, now)
		if m == 0 {
			continue
		}
		data := make([][]byte, k)
		for j := range data {
			data[j] = chunk(b + j*nb)
		}
		for i := 0; i < m; i++ {
			add(mediaParity, b+i*nb, fecParity(data, i, mediaChunk))
		}
	}
	s.kick()
	return nil
}

// A congested path can spend seconds on standby at its last reduced rate.
// On the first keyframe back, start no faster than this path has delivered
// before, and never above the normal startup rate. Probes alone cannot
// establish bandwidth, so require a previous sample and a full idle period.
func (s *mediaSender) resumeAfterStandby(now time.Time) {
	if s.rate >= s.goodRate || s.waiting != 0 || s.low != s.seq+1 || now.Sub(s.ackAt) < mediaSilence {
		return
	}
	replies := 0
	for i := len(s.asks) - 1; i >= 0; i-- {
		a := s.asks[i]
		age := now.Sub(a.at)
		if age > time.Second {
			break
		}
		if a.took == 0 && age < AskEvery && i == len(s.asks)-1 {
			continue // newest probe may still be in flight
		}
		if a.took == 0 || a.took > s.goodRTT+20*time.Millisecond {
			return
		}
		replies++
	}
	if replies >= 3 {
		s.rate = s.goodRate
		s.ackAt, s.ackBytes = now, 0
	}
}

// parity is how many parity chunks go with k chunks:
//   - none right after congestion (cutAt within 2s), when parity would only add to the queue;
//   - at least 1 for small frames (total <= 4) or keyframes when the queue is light, so an isolated
//     packet drop recovers in 0 RTT without waiting for retransmission (for a 1-chunk frame this is
//     equivalent to sending the packet twice);
//   - otherwise scaled with measured loss when RTT >= 15ms.
func (s *mediaSender) parity(k, total int, key bool, queueBefore int, now time.Time) int {
	if now.Sub(s.cutAt) < 2*time.Second {
		return 0
	}
	base := 0
	if (key || total <= 4) && queueBefore <= 32*1024 {
		base = 1
	}
	if s.loss < 0.001 || s.rtt < 15*time.Millisecond {
		return base
	}
	return max(base, min(k, 1+int(float64(k)*min(3*s.loss, 0.5))))
}

func (s *mediaSender) without(q []*mediaPkt, win uint32) []*mediaPkt {
	out := q[:0]
	for _, p := range q {
		if p.win == win {
			s.waiting -= len(p.body)
		} else {
			out = append(out, p)
		}
	}
	clear(q[len(out):])
	return out
}

func (s *mediaSender) kick() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *mediaSender) clock(t time.Time) uint32 { return uint32(t.Sub(s.start).Microseconds()) }

func (s *mediaSender) head(kind byte, seq uint32, now time.Time, body []byte) []byte {
	out := make([]byte, mediaHead, mediaHead+len(body))
	out[0] = kind
	binary.BigEndian.PutUint32(out[1:], seq)
	binary.BigEndian.PutUint32(out[5:], s.clock(now))
	return append(out, body...)
}

// run sends what is queued at the pace the network takes, and probes while there is no answer.
func (s *mediaSender) run() {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-s.wake:
		case <-timer.C:
		}
		for {
			out, wait := s.take(time.Now())
			if out == nil {
				timer.Reset(wait)
				break
			}
			s.write(out)
		}
	}
}

// take is the next packet to send now, or how long until there may be one.
func (s *mediaSender) take(now time.Time) ([]byte, time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	burst := max(4*mediaChunk, s.rate*0.004)
	s.tokens = min(burst, s.tokens+s.rate*now.Sub(s.paidAt).Seconds())
	s.paidAt = now
	s.overdue(now)
	if s.ask {
		return s.asking(now), 0
	}
	var p *mediaPkt
	for p == nil {
		q := &s.again
		if len(*q) == 0 {
			q = &s.queue
		}
		if len(*q) == 0 {
			switch {
			case s.heard.IsZero(), !s.unheard.IsZero() && now.Sub(s.unheard) > mediaSilence/4:
				if now.Sub(s.asked) < 100*time.Millisecond {
					return nil, 100 * time.Millisecond
				}
				s.asked = now
				return s.head(mediaProbe, 0, now, nil), 0
			case s.low != s.seq+1:
				return nil, 10 * time.Millisecond // packets out there that may need sending again
			case !s.unheard.IsZero():
				return nil, 100 * time.Millisecond
			}
			return nil, time.Hour
		}
		if s.tokens < 0 {
			return nil, max(500*time.Microsecond, time.Duration(-s.tokens/s.rate*float64(time.Second)))
		}
		p = (*q)[0]
		(*q)[0] = nil
		*q = (*q)[1:]
		s.waiting -= len(p.body)
		if p.frame < s.next[p.win] {
			p = nil // the picture is there by now
		}
	}
	s.tokens -= float64(len(p.body) + 80)
	s.seq++
	s.ring[s.seq%mediaRing] = mediaSent{seq: s.seq, p: p, at: now, open: true}
	if s.seq-s.low >= mediaRing {
		s.low = s.seq - mediaRing + 1
	}
	if s.unheard.IsZero() {
		s.unheard = now
	}
	return s.head(p.kind, s.seq, now, p.body), 0
}

// overdue sends again what no report has spoken of for too long: the last packets before a pause
// have none after them to show they were lost.
func (s *mediaSender) overdue(now time.Time) {
	pto := max(s.rtt*3/2, s.rtt+30*time.Millisecond)
	left := 2 // a silent network isn't sent everything over and over
	for s.low != s.seq+1 {
		e := &s.ring[s.low%mediaRing]
		if e.seq == s.low && e.open {
			if now.Sub(e.at) < pto || left == 0 {
				return
			}
			if s.heard.Before(e.at) {
				left--
			}
			e.open = false
			s.resend(e.p, now)
			e.p = nil
		}
		s.low++
	}
}

func (s *mediaSender) resend(p *mediaPkt, now time.Time) {
	if p.kind != mediaData || p.frame < s.next[p.win] || now.Sub(p.born) > mediaGiveUp {
		return
	}
	s.again = append(s.again, p)
	s.waiting += len(p.body)
}

// takeLoss is how many packets were lost, of how many settled, since it was last asked.
func (s *mediaSender) takeLoss() (lost, of int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lost, of = s.toldLost, s.toldN
	s.toldLost, s.toldN = 0, 0
	return lost, of
}

// mediaReport is what the receiving side tells, some 60 times a second while packets come: the
// newest packet (4), its send time (4), how long ago it came in µs (4), the least one-way delay
// since the last report (4), which of the last mediaSeen packets came (64), then per window the
// picture waited for (4+4 each), and mediaEcho with the send time of the probe it answers.
const mediaReportHead = 16 + mediaSeen/8

func (s *mediaSender) noteRTT(rtt time.Duration) {
	if rtt <= 0 || rtt >= 10*time.Second {
		return
	}
	if !s.rttKnown {
		s.rtt, s.rttKnown = rtt, true
	} else {
		s.rtt = (7*s.rtt + rtt) / 8
	}
	if s.rtt <= 10*time.Millisecond && s.cutAt.IsZero() && s.loss < 0.005 && s.rate < mediaLANRate0 {
		s.rate = mediaLANRate0
	}
}

func (s *mediaSender) onReport(r []byte) {
	if len(r) < mediaReportHead {
		return
	}
	now := time.Now()
	top := binary.BigEndian.Uint32(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.heard, s.unheard = now, time.Time{}
	answer := s.answered(r[mediaReportHead:], now)
	for w := r[mediaReportHead:]; len(w) >= 8; w = w[8:] {
		if binary.BigEndian.Uint32(w) == mediaEcho {
			probeRTT := time.Duration(int32(s.clock(now)-binary.BigEndian.Uint32(w[4:]))) * time.Microsecond
			s.noteRTT(probeRTT)
		}
	}
	if top == 0 || top > s.seq { // only probes so far
		s.kick()
		return
	}
	for w := r[mediaReportHead:]; len(w) >= 8; w = w[8:] {
		win, next := binary.BigEndian.Uint32(w), binary.BigEndian.Uint32(w[4:])
		if win != mediaEcho && next > s.next[win] {
			s.next[win] = next
		}
	}
	rtt := time.Duration(int32(s.clock(now)-binary.BigEndian.Uint32(r[4:])-binary.BigEndian.Uint32(r[8:]))) * time.Microsecond
	s.noteRTT(rtt)
	settled := false
	for back := uint32(0); back < mediaSeen && back < top; back++ {
		e := &s.ring[(top-back)%mediaRing]
		if e.seq != top-back || !e.open {
			continue
		}
		if r[16+back/8]&(1<<(back%8)) != 0 {
			e.open, settled = false, true
			s.lossN++
			s.toldN++
			s.ackBytes += len(e.p.body)
			e.p = nil
		} else if back >= 3 || now.Sub(e.at) > s.rtt+15*time.Millisecond {
			e.open = false
			s.lossN++
			s.lostN++
			s.toldN++
			s.toldLost++
			s.resend(e.p, now)
			e.p = nil
		}
	}
	for s.low != s.seq+1 && (s.ring[s.low%mediaRing].seq != s.low || !s.ring[s.low%mediaRing].open) {
		s.low++
	}
	if settled || !answer { // else no picture went this way since: it tells nothing of what the network takes
		s.pace(binary.BigEndian.Uint32(r[12:]), now)
	}
	s.kick()
}

// pace sets the sending rate from the one-way delay (it grows when a queue builds up on the way)
// and the loss.
func (s *mediaSender) pace(delay uint32, now time.Time) {
	if !s.delays {
		s.delays, s.delay0 = true, delay
	}
	ms := float64(int32(delay-s.delay0)) / 1000
	if s.baseAt.IsZero() {
		s.base, s.prevBase, s.baseAt = ms, ms, now
	} else if now.Sub(s.baseAt) > 15*time.Second {
		s.prevBase, s.base, s.baseAt = s.base, ms, now
	}
	s.base = min(s.base, ms)
	queued := ms - min(s.base, s.prevBase)

	heavy := false
	dt := now.Sub(s.ackAt)
	if dt >= 200*time.Millisecond {
		s.got = float64(s.ackBytes) / dt.Seconds()
		copy(s.lately[1:], s.lately[:])
		s.lately[0] = s.got
		if s.lossN >= 10 {
			l := float64(s.lostN) / float64(s.lossN)
			if l > s.loss {
				// Packets a full network throws away say nothing of how lossy it is: parity for
				// them would only fill it more.
				if queued < 20 && now.Sub(s.cutAt) > time.Second {
					s.loss = (s.loss + l) / 2
				}
			} else {
				s.loss += (l - s.loss) * 0.03 // a loss is remembered for some ten seconds
			}
			heavy = l > 0.2 && s.lossN >= 30
			s.lossN, s.lostN = 0, 0
		}
		if !heavy && queued < 20 && s.got >= mediaTelling && dt < mediaSilence && now.Sub(s.cutAt) > time.Second {
			s.goodRate, s.goodRTT = min(s.got, mediaRate0), s.rtt
		}
		s.ackBytes, s.ackAt = 0, now
	}

	if queued < 40 {
		s.highSince = time.Time{}
	} else if s.highSince.IsZero() {
		s.highSince = now
	}
	// A hiccup (Wi-Fi scanning, a busy computer) is over by then; a full network isn't.
	full := !s.highSince.IsZero() && now.Sub(s.highSince) > 120*time.Millisecond
	switch {
	case full || heavy:
		if now.Sub(s.cutAt) < s.rtt+200*time.Millisecond {
			return
		}
		least := s.rate * 0.3
		if full && now.Sub(s.cutAt) < time.Second && min(s.lately[0], s.lately[1]) > mediaTelling {
			// Still full after a cut: not a hiccup. The rate may be far above what the network
			// takes, having grown while there was little to send, so go straight to what came through.
			least = min(least, 0.9*slices.Max(s.lately[:]))
		}
		s.cutAt = now
		s.rate = max(mediaMinRate, min(s.rate*0.85, max(s.got*0.9, least)))
	case queued < 20 && now.Sub(s.cutAt) > 500*time.Millisecond:
		// Back up: gently right after a cut, quicker once it has held.
		perSec := 0.4
		if now.Sub(s.cutAt) > 8*time.Second {
			perSec = 1.0
		}
		s.rate = min(mediaMaxRate, s.rate*(1+perSec*min(dt.Seconds(), 0.05)))
	}
}

type mediaFrame struct {
	size, n int
	key     bool
	have    int
	data    [][]byte
	parity  map[int]map[int][]byte // by block, by number
	since   time.Time
}

type mediaStream struct {
	next   uint32
	frames map[uint32]*mediaFrame
	active time.Time
}

type mediaReceiver struct {
	report  func([]byte) // seals and sends one report
	deliver func([]byte)
	start   time.Time

	mu       sync.Mutex
	top      uint32
	topSent  uint32
	topAt    time.Time
	seen     [mediaSeen / 64]uint64 // bit 0: top, bit 1: the one before…
	minDelay int32
	hasDelay bool
	first    uint32
	begun    bool
	due      bool
	last     time.Time
	streams  map[uint32]*mediaStream
}

func newMediaReceiver(report, deliver func([]byte)) *mediaReceiver {
	return &mediaReceiver{report: report, deliver: deliver, start: time.Now(), streams: map[uint32]*mediaStream{}}
}

// onPacket takes one opened packet. It isn't safe for use by several goroutines at once.
func (m *mediaReceiver) onPacket(b []byte) {
	if len(b) < mediaHead {
		return
	}
	now := time.Now()
	if b[0] == mediaProbe {
		m.sendReport(now, binary.BigEndian.Uint32(b[5:]))
		return
	}
	if len(b) <= mediaHead+mediaChunkHead {
		return
	}
	m.mu.Lock()
	seq, sent := binary.BigEndian.Uint32(b[1:]), binary.BigEndian.Uint32(b[5:])
	gap := m.note(seq, sent, now)
	ready := m.chunk(b[0], b[mediaHead:], now)
	quick := gap && now.Sub(m.last) > 4*time.Millisecond || now.Sub(m.last) > 15*time.Millisecond
	if !quick && !m.due {
		m.due = true
		time.AfterFunc(8*time.Millisecond, func() { m.sendReport(time.Now(), 0) })
	}
	m.mu.Unlock()
	if quick {
		m.sendReport(now, 0)
	}
	for _, f := range ready {
		m.deliver(f)
	}
}

// note marks a packet as here; it reports whether the ones before it are missing.
func (m *mediaReceiver) note(seq, sent uint32, now time.Time) (gap bool) {
	d := uint32(now.Sub(m.start).Microseconds()) - sent
	if !m.begun {
		m.begun, m.first = true, d
	}
	if rel := int32(d - m.first); !m.hasDelay || rel < m.minDelay {
		m.hasDelay, m.minDelay = true, rel
	}
	if seq <= m.top {
		if back := m.top - seq; back < mediaSeen {
			m.seen[back/64] |= 1 << (back % 64)
		}
		return false
	}
	by := seq - m.top
	gap = by > 1
	for ; by >= 64; by -= 64 {
		copy(m.seen[1:], m.seen[:len(m.seen)-1])
		m.seen[0] = 0
		if by > mediaSeen+64 {
			m.seen = [mediaSeen / 64]uint64{}
			by = 64
		}
	}
	if by > 0 {
		for i := len(m.seen) - 1; i > 0; i-- {
			m.seen[i] = m.seen[i]<<by | m.seen[i-1]>>(64-by)
		}
		m.seen[0] <<= by
	}
	m.seen[0] |= 1
	m.top, m.topSent, m.topAt = seq, sent, now
	// Four later packets settle that one is lost: report it then, not at the next turn.
	return gap || bits.OnesCount64(m.seen[0]&0x1f) == 4
}

// sendReport tells what came; echo is the time in the probe it answers, or 0.
func (m *mediaReceiver) sendReport(now time.Time, echo uint32) {
	m.mu.Lock()
	m.due, m.last = false, now
	r := make([]byte, mediaReportHead, mediaReportHead+32)
	if m.top != 0 {
		binary.BigEndian.PutUint32(r, m.top)
		binary.BigEndian.PutUint32(r[4:], m.topSent)
		binary.BigEndian.PutUint32(r[8:], uint32(max(0, now.Sub(m.topAt).Microseconds())))
		binary.BigEndian.PutUint32(r[12:], uint32(m.minDelay))
		for i, w := range m.seen {
			binary.LittleEndian.PutUint64(r[16+8*i:], w)
		}
		m.hasDelay = false
	}
	for win, st := range m.streams {
		if now.Sub(st.active) < 2*time.Second && len(r) < mediaReportHead+64 {
			r = binary.BigEndian.AppendUint32(r, win)
			r = binary.BigEndian.AppendUint32(r, st.next)
		}
	}
	m.mu.Unlock()
	if echo != 0 {
		r = binary.BigEndian.AppendUint32(r, mediaEcho)
		r = binary.BigEndian.AppendUint32(r, echo)
	}
	m.report(r)
}

// chunk puts a chunk in its picture and returns the pictures that can now be shown, in order.
func (m *mediaReceiver) chunk(kind byte, b []byte, now time.Time) [][]byte {
	win, num := binary.BigEndian.Uint32(b), binary.BigEndian.Uint32(b[4:])
	size, idx, flags := int(binary.BigEndian.Uint32(b[8:])), int(binary.BigEndian.Uint16(b[12:])), b[14]
	body := b[mediaChunkHead:]
	if size <= 0 || size > mediaMaxFrame {
		return nil
	}
	st := m.streams[win]
	if st == nil {
		st = &mediaStream{next: 1, frames: map[uint32]*mediaFrame{}}
		m.streams[win] = st
	}
	st.active = now
	if num < st.next {
		return nil
	}
	n := (size + mediaChunk - 1) / mediaChunk
	f := st.frames[num]
	if f == nil {
		f = &mediaFrame{size: size, n: n, key: flags&mediaKeyFlag != 0, data: make([][]byte, n), since: now}
		st.frames[num] = f
	}
	nb := mediaBlocks(n)
	if f.size != size || f.have == n {
		return nil
	}
	length := func(i int) int { return min(size, (i+1)*mediaChunk) - i*mediaChunk }
	block := idx % nb
	switch kind {
	case mediaData:
		if idx >= n || f.data[idx] != nil || len(body) != length(idx) {
			return nil
		}
		f.data[idx] = append([]byte(nil), body...)
		f.have++
	case mediaParity:
		if len(body) != mediaChunk || idx/nb >= mediaBlock {
			return nil
		}
		if f.parity == nil {
			f.parity = map[int]map[int][]byte{}
		}
		if f.parity[block] == nil {
			f.parity[block] = map[int][]byte{}
		}
		f.parity[block][idx/nb] = append([]byte(nil), body...)
	default:
		return nil
	}
	if par := f.parity[block]; f.have < n && len(par) > 0 {
		data := make([][]byte, mediaBlockLen(n, nb, block))
		missing := 0
		for j := range data {
			if data[j] = f.data[block+j*nb]; data[j] == nil {
				missing++
			}
		}
		if missing > 0 && missing <= len(par) && fecRecover(data, par, mediaChunk) {
			for j := range data {
				if i := block + j*nb; f.data[i] == nil {
					f.data[i] = data[j][:length(i)]
					f.have++
				}
			}
		}
	}
	if f.have < n {
		return nil
	}
	return st.ready(now)
}

// ready takes the pictures that can be shown: the next ones, or from the newest whole keyframe on.
func (st *mediaStream) ready(now time.Time) (out [][]byte) {
	jump := uint32(0)
	var oldest uint32
	for num, f := range st.frames {
		if f.have < f.n {
			continue
		}
		if f.key && num > jump {
			jump = num
		}
		if oldest == 0 || num < oldest {
			oldest = num
		}
	}
	if jump == 0 && oldest > st.next && now.Sub(st.frames[oldest].since) > mediaGiveUp {
		jump = oldest // the missing one won't come any more; the gap asks for a keyframe
	}
	if jump > st.next {
		for num := range st.frames {
			if num < jump {
				delete(st.frames, num)
			}
		}
		st.next = jump
	}
	for {
		f := st.frames[st.next]
		if f == nil || f.have < f.n {
			return out
		}
		raw := make([]byte, 0, f.size)
		for _, c := range f.data {
			raw = append(raw, c...)
		}
		out = append(out, raw)
		delete(st.frames, st.next)
		st.next++
	}
}

// mediaIsKey says whether a picture can be shown without the ones before it.
func mediaIsKey(vf protocol.VideoFrame) bool {
	return !protocol.IsVideo(vf.Codec) || protocol.VideoIsKeyframe(vf.Codec, vf.Data)
}
