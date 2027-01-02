package transport

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand"
	"slices"
	"sort"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pion/logging"
	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/vnet"

	"anyremote/internal/protocol"
)

func TestFECGivesLostChunksBack(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	for try := 0; try < 200; try++ {
		k, m := 1+rnd.Intn(mediaBlock), 1+rnd.Intn(8)
		data := make([][]byte, k)
		for j := range data {
			data[j] = make([]byte, 100)
			rnd.Read(data[j])
		}
		data[k-1] = data[k-1][:1+rnd.Intn(100)] // a picture's last chunk is short
		parity := map[int][]byte{}
		for i := 0; i < m; i++ {
			parity[i] = fecParity(data, i, 100)
		}
		lost := append([][]byte(nil), data...)
		gone := rnd.Perm(k)[:min(m, k)]
		for _, j := range gone {
			lost[j] = nil
		}
		if !fecRecover(lost, parity, 100) {
			t.Fatalf("k=%d m=%d: not recovered", k, m)
		}
		for j := range data {
			if !bytes.Equal(lost[j][:len(data[j])], data[j]) {
				t.Fatalf("k=%d m=%d: chunk %d differs", k, m, j)
			}
		}
		if len(gone) == m && m < k {
			delete(parity, 0)
			for _, j := range gone {
				lost[j] = nil
			}
			if fecRecover(lost, parity, 100) {
				t.Fatal("recovered from too little parity")
			}
		}
	}
}

// link is two peers on a made-up network.
type link struct {
	host, phone *Peer
	mu          sync.Mutex
	late        []float64 // ms from sending a picture to having it
	settling    []float64 // the same of the pictures sent before settled
	settled     time.Time
	gaps        int // pictures the phone was not given in order
	last        uint32
	bad         int
}

type netShape struct {
	oneWay time.Duration
	loss   int // of 1000
	bps    int // towards the phone, with 300 ms of room for what waits; 0: unlimited
}

func dial(t *testing.T, shape netShape) *link {
	t.Helper()
	wan, err := vnet.NewRouter(&vnet.RouterConfig{CIDR: "10.0.0.0/24", MinDelay: shape.oneWay, QueueSize: 4000, LoggerFactory: logging.NewDefaultLoggerFactory()})
	if err != nil {
		t.Fatal(err)
	}
	rnd := rand.New(rand.NewSource(7))
	var mu sync.Mutex
	lossy := false
	wan.AddChunkFilter(func(c vnet.Chunk) bool {
		mu.Lock()
		defer mu.Unlock()
		return !lossy || rnd.Intn(1000) >= shape.loss
	})
	// A chunk filter can only drop packets. The narrow way has to hold them back as well, or a queue
	// building up there never shows as delay, which is what the sender goes by.
	narrow := func(n vnet.NIC) vnet.NIC {
		q, err := vnet.NewQueue(n, vnet.NewTBFQueue(shape.bps, 6000, int64(shape.bps/8*3/10)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = q.Close() })
		return q
	}
	env := func(ip string, narrowed bool) peerEnv {
		n, err := vnet.NewNet(&vnet.NetConfig{StaticIPs: []string{ip}})
		if err != nil {
			t.Fatal(err)
		}
		var nic vnet.NIC = n
		if narrowed {
			nic = narrow(n)
		}
		if err := wan.AddNet(nic); err != nil {
			t.Fatal(err)
		}
		return peerEnv{net: func() (transport.Net, error) { return n, nil }, nats: &natCache{}, gate: &sprayGate{}}
	}
	phoneEnv, hostEnv := env("10.0.0.1", shape.bps > 0), env("10.0.0.2", false)
	if err := wan.Start(); err != nil {
		t.Fatal(err)
	}

	l := &link{}
	phone, offer, err := newOfferPeer(phoneEnv, nil, PeerCallbacks{
		HoldTrickle: true,
		OnCandidate: func(c protocol.WebRTCCandidatePayload) { _ = l.host.AddCandidate(c) },
		OnFrame: func(vf protocol.VideoFrame) {
			l.mu.Lock()
			defer l.mu.Unlock()
			ms := float64(time.Now().UnixMicro()-int64(vf.TimestampUs)) / 1000
			if int64(vf.TimestampUs) < l.settled.UnixMicro() {
				l.settling = append(l.settling, ms)
			} else {
				l.late = append(l.late, ms)
			}
			if vf.FrameSeq != l.last+1 {
				l.gaps++
			}
			l.last = vf.FrameSeq
			for i, b := range vf.Data[5:] {
				if b != byte(int(vf.FrameSeq)+i) {
					l.bad++
					break
				}
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	host, answer, err := newAnswerPeer(hostEnv, offer, nil, PeerCallbacks{
		HoldTrickle: true,
		OnCandidate: func(c protocol.WebRTCCandidatePayload) { _ = l.phone.AddCandidate(c) },
	})
	if err != nil {
		t.Fatal(err)
	}
	l.host, l.phone = host, phone
	if err := phone.ApplyAnswer(answer); err != nil {
		t.Fatal(err)
	}
	host.StartTrickle()
	phone.StartTrickle()
	t.Cleanup(func() { _ = host.Close(); _ = phone.Close(); _ = wan.Stop() })
	for deadline := time.Now().Add(20 * time.Second); !host.media.live(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("media never came up")
		}
	}
	mu.Lock()
	lossy = true
	mu.Unlock()
	return l
}

// picture is an H.264 frame whose contents tell whether it came through whole.
func picture(seq uint32, size int, key bool) protocol.VideoFrame {
	d := make([]byte, size)
	copy(d, []byte{0, 0, 0, 1, 0x41})
	if key {
		d[4] = 0x65
	}
	for i := range d[5:] {
		d[5+i] = byte(int(seq) + i)
	}
	return protocol.VideoFrame{Codec: protocol.CodecH264, WindowID: 9, Width: 100, Height: 100, FrameSeq: seq, TimestampUs: uint64(time.Now().UnixMicro()), Data: d}
}

// stream sends pictures of size bytes 60 times a second and says how late they came (the median and
// the slowest 5%), and how many weren't sent for want of room.
// With adapt, pictures get smaller when there is no room, as the host's controller has them.
func (l *link) stream(t *testing.T, d time.Duration, size int, adapt bool) (p50, p95 float64, sent, skipped int) {
	tick := time.NewTicker(time.Second / 60)
	defer tick.Stop()
	seq, need := uint32(0), true
	changed := time.Now()
	for end := time.Now().Add(d); time.Now().Before(end); <-tick.C {
		if since := time.Since(changed); adapt && since > 600*time.Millisecond {
			if l.host.BufferedFramesBytes() > 64*1024 {
				size, changed = size*6/10, time.Now()
			} else if since > 2500*time.Millisecond {
				size, changed = size*12/10, time.Now()
			}
		}
		n := size
		if need {
			n = 6 * size
		}
		if l.host.TrySendVideoFrame(picture(seq+1, n, need)) != nil {
			skipped++
			need = true
			continue
		}
		seq++
		sent++
		need = false
	}
	time.Sleep(700 * time.Millisecond)
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.late) == 0 {
		t.Fatal("no picture came")
	}
	if l.bad > 0 {
		t.Fatalf("%d pictures came damaged", l.bad)
	}
	sort.Float64s(l.late)
	return l.late[len(l.late)/2], l.late[len(l.late)*95/100], sent, skipped
}

// A lost packet costs its picture a moment, not a queue of a second behind it.
func TestPicturesStayQuickOnALossyNetwork(t *testing.T) {
	for _, c := range []struct {
		shape    netShape
		p50, p95 float64
	}{
		{netShape{5 * time.Millisecond, 0, 0}, 30, 60},
		{netShape{5 * time.Millisecond, 10, 0}, 30, 80},
		{netShape{20 * time.Millisecond, 10, 0}, 50, 150},
		{netShape{20 * time.Millisecond, 50, 0}, 70, 250},
		{netShape{80 * time.Millisecond, 20, 0}, 130, 450},
	} {
		t.Run(fmt.Sprintf("%v_%d", 2*c.shape.oneWay, c.shape.loss), func(t *testing.T) {
			l := dial(t, c.shape)
			p50, p95, sent, skipped := l.stream(t, 8*time.Second, 29000, false)
			t.Logf("p50 %.0f ms, p95 %.0f ms, sent %d, skipped %d, came %d, gaps %d", p50, p95, sent, skipped, len(l.late), l.gaps)
			if p50 > c.p50 || p95 > c.p95 {
				t.Errorf("too late: want at most %.0f and %.0f ms", c.p50, c.p95)
			}
			if skipped > sent/20 || len(l.late) < sent*9/10 {
				t.Errorf("sent %d, skipped %d, came %d", sent, skipped, len(l.late))
			}
		})
	}
}

// With less bandwidth than the pictures want, the sending gives way: what does go isn't seconds late.
// It starts at 14 Mbit/s over 8 with a keyframe on top, so a queue at first is a given: the pictures
// can't get smaller before 600 ms. After that one may only build up for a moment, as they try a
// bigger size again (some 14 s in they are over 8 Mbit/s once more).
// The clock is made up: on the real one a busy computer sends and receives late, which counts as a queue.
func TestPicturesGiveWayOnANarrowNetwork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := dial(t, netShape{20 * time.Millisecond, 0, 8e6})
		const start = 3 * time.Second
		l.mu.Lock()
		l.settled = time.Now().Add(start)
		l.mu.Unlock()
		p50, p95, sent, skipped := l.stream(t, 20*time.Second, 29000, true)
		came := len(l.settling) + len(l.late)
		t.Logf("p50 %.0f ms, p95 %.0f ms, at most %.0f ms at the start and %.0f ms later, sent %d, skipped %d, came %d, gaps %d",
			p50, p95, slices.Max(l.settling), l.late[len(l.late)-1], sent, skipped, came, l.gaps)
		if p50 > 80 || p95 > 200 {
			t.Error("a queue built up")
		}
		if slices.Max(l.settling) > 2000 {
			t.Error("the queue at the start got too long")
		}
		if came < 900 {
			t.Error("too few pictures came")
		}
	})
}

// A keyframe is shown at once, whatever is still missing before it.
func TestKeyframeOvertakesMissingPictures(t *testing.T) {
	var got []uint32
	m := newMediaReceiver(func([]byte) {}, func(raw []byte) {
		vf, err := protocol.DecodeVideoFrame(raw)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, vf.FrameSeq)
	})
	seq := uint32(0)
	put := func(num uint32, key bool) {
		raw := protocol.EncodeVideoFrame(picture(num, 500, key))
		seq++
		b := make([]byte, mediaHead+mediaChunkHead, 700)
		b[0] = mediaData
		binary.BigEndian.PutUint32(b[1:], seq)
		c := b[mediaHead:]
		binary.BigEndian.PutUint32(c, 9)
		binary.BigEndian.PutUint32(c[4:], num)
		binary.BigEndian.PutUint32(c[8:], uint32(len(raw)))
		if key {
			c[14] = mediaKeyFlag
		}
		m.onPacket(append(b, raw...))
	}
	put(1, true)
	put(3, false) // 2 is missing
	put(4, true)
	put(5, false)
	put(2, false) // too late
	if fmt.Sprint(got) != "[1 4 5]" {
		t.Fatalf("shown: %v", got)
	}
}

func TestParityProtectsSmallFramesAndKeyframes(t *testing.T) {
	now := time.Now()
	s := &mediaSender{rtt: 5 * time.Millisecond}

	if got := s.parity(1, 1, false, 0, now); got != 1 {
		t.Fatalf("1-chunk delta frame on idle link: got %d parity, want 1", got)
	}
	if got := s.parity(4, 4, false, 0, now); got != 1 {
		t.Fatalf("4-chunk small delta frame on idle link: got %d parity, want 1", got)
	}
	if got := s.parity(16, 16, true, 0, now); got != 1 {
		t.Fatalf("keyframe on idle link: got %d parity, want 1", got)
	}
	if got := s.parity(16, 16, false, 0, now); got != 0 {
		t.Fatalf("large delta frame with 0 loss: got %d parity, want 0", got)
	}
	if got := s.parity(1, 1, false, 64*1024, now); got != 0 {
		t.Fatalf("backed-up queue should disable baseline parity: got %d, want 0", got)
	}
	s.cutAt = now.Add(-time.Second)
	if got := s.parity(1, 1, true, 0, now); got != 0 {
		t.Fatalf("recent congestion cut should disable parity: got %d, want 0", got)
	}
}
