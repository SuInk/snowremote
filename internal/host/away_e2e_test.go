package host_test

import (
	"context"
	"errors"
	"math/rand"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/tun"
	"golang.zx2c4.com/wireguard/tun/netstack"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
	"anyremote/internal/tailnet"
)

// Away from home: the phone and the computer reach each other over the tailnet only. Two network
// stacks like the ones tsnet runs, joined by a link that delays and loses packets of 1280 bytes.

type awayLink struct {
	loss    atomic.Int32 // of 1000
	noUDP   atomic.Bool
	closed  atomic.Bool
	udp     atomic.Int64 // pictures' packets carried
	largest atomic.Int64
	port    netip.AddrPort // the computer's WebSocket
	host    *netstack.Net
	phone   *netstack.Net
}

func newAwayLink(t *testing.T, oneWay time.Duration) *awayLink {
	t.Helper()
	return newLink(t, oneWay, "100.64.0.1:7890", "100.64.0.2")
}

func newLink(t *testing.T, oneWay time.Duration, computer, phone string) *awayLink {
	t.Helper()
	l := &awayLink{port: netip.MustParseAddrPort(computer)}
	phoneIP := netip.MustParseAddr(phone)
	a, hostNet, err := netstack.CreateNetTUN([]netip.Addr{l.port.Addr()}, nil, 1280)
	if err != nil {
		t.Fatal(err)
	}
	b, phoneNet, err := netstack.CreateNetTUN([]netip.Addr{phoneIP}, nil, 1280)
	if err != nil {
		t.Fatal(err)
	}
	l.host, l.phone = hostNet, phoneNet
	go l.carry(a, b, oneWay, 1)
	go l.carry(b, a, oneWay, 2)
	t.Cleanup(func() { l.closed.Store(true); _ = a.Close(); _ = b.Close() })
	return l
}

func (l *awayLink) carry(from, to tun.Device, oneWay time.Duration, seed int64) {
	type late struct {
		at time.Time
		b  []byte
	}
	way := make(chan late, 20000)
	defer close(way)
	go func() {
		// A stack closed at the end of the test panics on a packet that was still on its way to it.
		defer func() {
			if e := recover(); e != nil && !l.closed.Load() {
				panic(e)
			}
		}()
		for p := range way {
			time.Sleep(time.Until(p.at))
			_, _ = to.Write([][]byte{p.b}, 0)
		}
	}()
	rnd := rand.New(rand.NewSource(seed))
	bufs, sizes := [][]byte{make([]byte, 2048)}, []int{0}
	for {
		if _, err := from.Read(bufs, sizes, 0); err != nil {
			return
		}
		p := append([]byte(nil), bufs[0][:sizes[0]]...)
		if p[9] == 17 {
			if l.noUDP.Load() {
				continue
			}
			l.udp.Add(1)
			l.largest.Store(max(l.largest.Load(), int64(len(p))))
		}
		if rnd.Intn(1000) < int(l.loss.Load()) {
			continue
		}
		select {
		case way <- late{time.Now().Add(oneWay), p}:
		default:
		}
	}
}

// movie streams H.264 pictures of 29 KB (14 Mbit/s at 60 a second), keyframes six times that.
type movie struct {
	fitProvider
	want atomic.Bool
}

func (*movie) InjectInput(protocol.InputEvent) error { return nil }

type movieCtrl struct {
	platform.StreamController
	m *movie
}

func (c movieCtrl) RequestKeyframe() { c.m.want.Store(true) }

func (m *movie) StartWindowStream(ctx context.Context, opts platform.StreamOptions, f func(platform.CapturedFrame)) (platform.StreamController, error) {
	ctrl, err := m.fitProvider.StartWindowStream(ctx, opts, f)
	if err != nil {
		return nil, err
	}
	m.want.Store(true)
	go func() {
		tick := time.NewTicker(time.Second / 60)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			key := m.want.Swap(false)
			d := make([]byte, 29000)
			if key {
				d = make([]byte, 6*29000)
			}
			copy(d, []byte{0, 0, 0, 1, 0x41})
			if key {
				d[4] = 0x65
			}
			f(platform.CapturedFrame{TimestampUs: uint64(time.Now().UnixMicro()), Codec: protocol.CodecH264, WindowID: opts.WindowID, Width: 100, Height: 100, Keyframe: key, Data: d})
		}
	}()
	return movieCtrl{ctrl, m}, nil
}

// watcher is a phone, noting how late each picture it can show comes.
type watcher struct {
	stats       protocol.StreamStats
	cli         *clientconn.Client
	mu          sync.Mutex
	late        []float64
	gaps        int
	seq         uint32
	wait        bool
	via         string
	lastPicture time.Time
	longestGap  time.Duration
}

func (w *watcher) onVideo(vf protocol.VideoFrame) {
	key := protocol.VideoIsKeyframe(vf.Codec, vf.Data)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.seq != 0 && vf.FrameSeq != w.seq+1 && !key {
		w.gaps++
		w.wait = true
	}
	w.seq = vf.FrameSeq
	if w.wait && !key {
		_ = w.cli.RequestKeyframe(vf.WindowID)
		return
	}
	w.wait = false
	now := time.Now()
	if !w.lastPicture.IsZero() {
		w.longestGap = max(w.longestGap, now.Sub(w.lastPicture))
	}
	w.lastPicture = now
	w.late = append(w.late, float64(time.Now().UnixMicro()-int64(vf.TimestampUs))/1000)
}

func (w *watcher) reset() {
	w.mu.Lock()
	w.late, w.gaps = nil, 0
	w.longestGap = 0
	w.mu.Unlock()
}

func (w *watcher) result() (p50, p95 float64, n, gaps int, via string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.late) == 0 {
		return 1e9, 1e9, 0, w.gaps, w.via
	}
	s := append([]float64(nil), w.late...)
	sort.Float64s(s)
	return s[len(s)/2], s[len(s)*95/100], len(s), w.gaps, w.via
}

// noteStats keeps the numbers of the last second with pictures that came: over a WebSocket losing
// packets a whole second may have none, and then there is no delay to tell.
func (w *watcher) noteStats(st protocol.StreamStats) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.via = st.Via
	if st.FPS > 0 && st.DeliveryMs > 0 {
		w.stats = st
	}
}

func (w *watcher) viaIs(want string) func() bool {
	return func() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.via == want }
}

// goAway connects a phone to a computer over l and starts watching.
func goAway(t *testing.T, l *awayLink, hostUDP bool) *watcher {
	t.Helper()
	t.Setenv("ANYREMOTE_NO_DIRECT", "1")
	return goAwayAnyWay(t, l, hostUDP)
}

// goAwayAnyWay leaves WebRTC to find its way as well.
func goAwayAnyWay(t *testing.T, l *awayLink, hostUDP bool) *watcher {
	t.Helper()
	srv, err := host.NewServer(host.Config{ConfigDir: t.TempDir(), FixedPIN: "246810", Platform: &movie{}})
	if err != nil {
		t.Fatal(err)
	}
	srv.SetListenUDP(func(local netip.AddrPort) (net.PacketConn, error) {
		if !hostUDP {
			return nil, errors.New("no UDP here")
		}
		return l.host.ListenUDPAddrPort(local)
	})
	ln, err := l.host.ListenTCPAddrPort(l.port)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", srv.ServeWS)
	hs := &http.Server{Handler: mux}
	go func() { _ = hs.Serve(ln) }()
	t.Cleanup(func() { _ = hs.Close() })

	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	tcp, err := l.phone.DialTCPAddrPort(l.port)
	if err != nil {
		t.Fatal(err)
	}
	w := &watcher{}
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: l.port.String(), PIN: "246810", Store: store,
		PreDialedConn: tcp, PreDialedViaTailnet: true,
		DialUDP: func(_ context.Context, to netip.AddrPort, _ bool) (net.Conn, error) {
			return l.phone.DialUDPAddrPort(netip.AddrPort{}, to)
		},
		Callbacks: clientconn.Callbacks{
			OnVideoFrame:  w.onVideo,
			OnStreamStats: w.noteStats,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.cli = cli
	t.Cleanup(func() {
		_ = cli.Close()
		// The computer notes the end of the connection in its folder, which is deleted next.
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if log := srv.ConnectionLog(); len(log) > 0 && !log[0].End.IsZero() {
				return
			}
		}
		t.Error("the computer didn't notice that the phone left")
	})
	time.Sleep(500 * time.Millisecond)
	cli.SetStreamCodec("h264")
	if err := cli.StartWindowStreamEx(fakeDisplay, 60, 1200, 80, false, false); err != nil {
		t.Fatal(err)
	}
	return w
}

// A lost packet on the tailnet delays its own picture a little, where the WebSocket had everything
// after it wait.
func TestPicturesStayQuickOverALossyTailnet(t *testing.T) {
	run := func(t *testing.T, udp bool) (p50, p95 float64, n int) {
		l := newAwayLink(t, 20*time.Millisecond)
		w := goAway(t, l, udp)
		time.Sleep(1500 * time.Millisecond)
		l.loss.Store(10)
		w.reset()
		time.Sleep(8 * time.Second)
		p50, p95, n, gaps, via := w.result()
		t.Logf("%s: p50 %.0f ms, p95 %.0f ms, %d pictures in 8 s, %d gaps, largest packet %d", via, p50, p95, n, gaps, l.largest.Load())
		want := "tailnet-udp"
		if !udp {
			want = "websocket"
		}
		if via != want {
			t.Errorf("pictures went over %s, want %s", via, want)
		}
		w.mu.Lock()
		st := w.stats
		w.mu.Unlock()
		if st.Codec != "h264" || st.Encoder != "hardware" || st.FrameMs <= 0 || st.FrameMs > st.DeliveryMs || !st.Sealed || st.Route != "tailnet" || st.System == "" ||
			st.HostIP != l.port.Addr().String() || !tailnet.IsTailnetHost(st.ClientIP) || st.ClientIP == st.HostIP {
			t.Errorf("the numbers tell the wrong things: %+v", st)
		}
		if udp && (st.LossPct == nil || *st.LossPct > 8) || !udp && st.LossPct != nil {
			told := -1.0
			if st.LossPct != nil {
				told = *st.LossPct
			}
			t.Errorf("one packet in a hundred is lost, UDP %v, told %.1f%%", udp, told)
		}
		if l.largest.Load() > 1280 {
			t.Errorf("a packet of %d bytes is too large for a tailnet", l.largest.Load())
		}
		return p50, p95, n
	}
	var tcp50 float64
	t.Run("websocket", func(t *testing.T) { tcp50, _, _ = run(t, false) })
	t.Run("udp", func(t *testing.T) {
		p50, p95, n := run(t, true)
		if p50 > 50 || p95 > 150 || n < 430 {
			t.Errorf("p50 %.0f ms, p95 %.0f ms, %d pictures: want at most 50 and 150 ms, and 430 pictures", p50, p95, n)
		}
		if p50 > tcp50 {
			t.Errorf("no quicker than the WebSocket's %.0f ms", tcp50)
		}
	})
}

func TestInputToPictureOverUDP(t *testing.T) {
	w := goAway(t, newLink(t, 8*time.Millisecond, "192.168.1.10:7890", "192.168.1.20"), true)
	awaitAway(t, 5*time.Second, "UDP video", w.viaIs("tailnet-udp"))
	for range 3 {
		if err := w.cli.SendInput(protocol.InputEvent{WindowID: fakeDisplay, Kind: protocol.InputMouseMove, RX: 0.5, RY: 0.5}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(250 * time.Millisecond)
	}
	awaitAway(t, 4*time.Second, "input and return frame", func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.stats.MediaRTTMs >= 15 && w.stats.ResponseMs >= 16 && len(w.stats.InputFrames) == 0
	})
}

// On the local network too, when WebRTC finds no way though the connection has one.
func TestPicturesGoOverUDPOnTheLocalNetworkWithoutWebRTC(t *testing.T) {
	l := newLink(t, 3*time.Millisecond, "192.168.1.10:7890", "192.168.1.20")
	w := goAway(t, l, true)
	time.Sleep(3 * time.Second)
	_, _, n, _, via := w.result()
	w.mu.Lock()
	st := w.stats
	w.mu.Unlock()
	if via != "tailnet-udp" || n == 0 || st.Route != "direct" || !st.Sealed {
		t.Errorf("%d pictures over %s, route %q, sealed %v", n, via, st.Route, st.Sealed)
	}
}

// Start on a relay with no UDP path, then allow WebRTC without opening
// another desktop or replacing the control connection.
func TestPicturesUpgradeFromWebSocketToWebRTC(t *testing.T) {
	w := goAway(t, newAwayLink(t, 10*time.Millisecond), false)
	awaitAway(t, 5*time.Second, "relay", w.viaIs("websocket"))
	w.reset()
	t.Setenv("ANYREMOTE_NO_DIRECT", "")
	w.cli.ResumeDirect()
	for end := time.Now().Add(6 * time.Second); !w.cli.IsRTCConnected(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Skip("WebRTC finds no direct path on this machine")
		}
	}
	awaitAway(t, 5*time.Second, "direct video with WebRTC RTT", func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.stats.Via == "webrtc" && w.stats.MediaRTTMs > 0
	})
	w.mu.Lock()
	defer w.mu.Unlock()
	t.Logf("WebSocket to WebRTC: %d pictures, %d sequence gaps, longest interval %s", len(w.late), w.gaps, w.longestGap)
	if len(w.late) == 0 || w.longestGap > 500*time.Millisecond {
		t.Error("video stalled during handoff")
	}
}

// Where UDP doesn't get through, or stops to, the pictures go over the WebSocket; and back.
func TestPicturesFallBackWhenTheTailnetTakesNoUDP(t *testing.T) {
	l := newAwayLink(t, 5*time.Millisecond)
	l.noUDP.Store(true)
	w := goAway(t, l, true)
	flowing := func(what, via string) {
		t.Helper()
		awaitAway(t, 12*time.Second, what+": pictures over "+via, w.viaIs(via))
		w.reset()
		time.Sleep(time.Second)
		if _, _, n, gaps, _ := w.result(); n < 45 {
			t.Fatalf("%s: %d pictures in a second, %d gaps", what, n, gaps)
		}
	}
	flowing("no UDP", "websocket")
	l.noUDP.Store(false)
	flowing("UDP gets through", "tailnet-udp")
	l.noUDP.Store(true)
	flowing("UDP stopped", "websocket")
	l.noUDP.Store(false)
	flowing("UDP is back", "tailnet-udp")
	w.cli.SetForceTCP(true)
	flowing("the person wants TCP", "websocket")
	w.cli.SetForceTCP(false)
	flowing("and no longer", "tailnet-udp")
}

func awaitAway(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(d); !cond(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}
