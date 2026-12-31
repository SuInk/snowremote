package host_test

import (
	"math/rand"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	piontransport "github.com/pion/transport/v5"

	"anyremote/internal/transport"
)

// slowNet has what ICE sends arrive later, or not at all.
type slowNet struct{ piontransport.Net }

var slowBy, slowLoss atomic.Int64 // ns; of 1000

type slowConn struct {
	piontransport.UDPConn
	out chan slowPkt
}

type slowPkt struct {
	at time.Time
	b  []byte
	to net.Addr
}

func (n slowNet) ListenUDP(network string, a *net.UDPAddr) (piontransport.UDPConn, error) {
	u, err := n.Net.ListenUDP(network, a)
	if err != nil {
		return nil, err
	}
	c := &slowConn{u, make(chan slowPkt, 20000)}
	go func() {
		for p := range c.out {
			time.Sleep(time.Until(p.at))
			_, _ = u.WriteTo(p.b, p.to)
		}
	}()
	return c, nil
}

func (c *slowConn) WriteTo(b []byte, to net.Addr) (int, error) {
	if int64(rand.Intn(1000)) >= slowLoss.Load() {
		select {
		case c.out <- slowPkt{time.Now().Add(time.Duration(slowBy.Load())), append([]byte(nil), b...), to}:
		default:
		}
	}
	return len(b), nil
}

// A faster tunnel stays on standby until WebRTC degrades. In a process of its
// own, as WebRTC's network is made once.
func TestPicturesTakeTheQuickerWay(t *testing.T) {
	if os.Getenv("ANYREMOTE_TEST_WAYS") == "" {
		cmd := exec.Command(os.Args[0], "-test.run", "^TestPicturesTakeTheQuickerWay$", "-test.v")
		cmd.Env = append(os.Environ(), "ANYREMOTE_TEST_WAYS=1")
		out, err := cmd.CombinedOutput()
		for _, line := range strings.Split(string(out), "\n") {
			if strings.Contains(line, "_test.go") || strings.Contains(line, "[pictures]") {
				t.Log(strings.TrimSpace(line))
			}
		}
		if err != nil {
			t.Fatalf("%v\n%s", err, out[max(0, len(out)-3000):])
		}
		if strings.Contains(string(out), "--- SKIP") {
			t.Skip("no local network")
		}
		return
	}
	transport.OverNet = func(n piontransport.Net) piontransport.Net { return slowNet{n} }
	slowBy.Store(int64(10 * time.Millisecond))
	l := newAwayLink(t, 20*time.Millisecond)
	w := goAwayAnyWay(t, l, true)
	until := func(via string, limit time.Duration) time.Duration {
		t.Helper()
		start := time.Now()
		for !w.viaIs(via)() {
			if time.Since(start) > limit {
				return -1
			}
			time.Sleep(20 * time.Millisecond)
		}
		return time.Since(start)
	}
	if until("webrtc", 10*time.Second) < 0 {
		t.Skip("WebRTC finds no way on this machine")
	}
	phase := func(name, via string, limit time.Duration) {
		t.Helper()
		w.reset()
		took := until(via, limit)
		if took < 0 {
			t.Fatalf("%s: not over %s after %v", name, via, limit)
		}
		_, _, _, gaps, _ := w.result()
		w.reset()
		time.Sleep(3 * time.Second)
		p50, p95, n, more, now := w.result()
		t.Logf("%s: over %s after %.1f s, p50 %.0f ms, p95 %.0f ms, %d pictures in 3 s, %d gaps", name, via, took.Seconds(), p50, p95, n, gaps+more)
		if now != via || p50 > 60 || n < 150 {
			t.Errorf("%s: it didn't last, or is slow", name)
		}
	}
	phase("direct 20 ms, tailnet 40 ms", "webrtc", time.Second)
	w.mu.Lock()
	route := w.stats.Route
	w.mu.Unlock()
	if route != "direct" || w.cli.Route() != "tailnet" {
		t.Fatalf("picture route %q, signaling route %q", route, w.cli.Route())
	}
	slowBy.Store(int64(90 * time.Millisecond))
	phase("direct 180 ms", "tailnet-udp", 9*time.Second)
	slowBy.Store(int64(2 * time.Millisecond))
	phase("direct 4 ms again", "webrtc", 25*time.Second)
	slowLoss.Store(1000)
	phase("direct dead", "tailnet-udp", 4*time.Second)
}
