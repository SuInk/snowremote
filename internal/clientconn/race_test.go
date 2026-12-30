package clientconn

import (
	"context"
	"net"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"anyremote/internal/auth"
)

func TestDialAddrDefaultAndExplicitPorts(t *testing.T) {
	for raw, want := range map[string]string{
		"mac.local":            "mac.local:24946",
		"ws://mac.local/ws":    "mac.local:24946",
		"mac.local:7890":       "mac.local:7890",
		"wss://relay.local/ws": "relay.local:443",
	} {
		if got, ok := DialAddr(raw); !ok || got != want {
			t.Errorf("DialAddr(%q) = %q, %v, want %q, true", raw, got, ok, want)
		}
	}
}

func TestRaceEndpointsReturnsWinnerImmediatelyAndClosesLosers(t *testing.T) {
	// Slow blackhole listener: accepts nothing until test ends (or use an unaccepted backlog=0? Better:
	// dial an unused port vs a fast listener, and also test two live listeners where one delays).
	fastLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer fastLn.Close()

	var fastAccepts atomic.Int32
	go func() {
		for {
			c, err := fastLn.Accept()
			if err != nil {
				return
			}
			fastAccepts.Add(1)
			defer c.Close()
		}
	}()

	start := time.Now()
	// 127.0.0.1:1 refuses fast, fastLn.Addr() accepts in <5ms.
	winEP, conn, _ := RaceEndpoints(context.Background(), []string{"127.0.0.1:1", fastLn.Addr().String()})
	elapsed := time.Since(start)
	if conn == nil {
		t.Fatalf("expected live pre-dialed conn, got nil (ep=%s)", winEP)
	}
	defer conn.Close()
	if winEP != fastLn.Addr().String() {
		t.Fatalf("winner = %q, want %q", winEP, fastLn.Addr().String())
	}
	if elapsed > 300*time.Millisecond {
		t.Fatalf("RaceEndpoints took %v, expected <300ms", elapsed)
	}
	time.Sleep(20 * time.Millisecond)
	if got := fastAccepts.Load(); got != 1 {
		t.Fatalf("expected 1 TCP accept from RaceEndpoints, got %d", got)
	}
}

func TestConnectConsumesPreDialedConnWithoutSecondDial(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var accepts atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepts.Add(1)
			// Close immediately to terminate the HTTP upgrade; we only verify Connect didn't dial a second socket.
			_ = c.Close()
		}
	}()

	st, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	pre, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_, _, _ = Connect(ConnectOptions{
		Endpoint:      ln.Addr().String(),
		Store:         st,
		PreDialedConn: pre,
	})
	if got := accepts.Load(); got != 1 {
		t.Fatalf("Connect dialed %d TCP connections, want 1 (reusing PreDialedConn)", got)
	}
}

// TestPatience: a computer that never answers is told of soon, and a far relay keeps its time.
func TestPatience(t *testing.T) {
	const lan, ts = "192.168.1.9:7890", "100.101.102.103:7890"
	for _, c := range []struct {
		name             string
		ep               string
		raced, connected bool
		dial, tcp        time.Duration
	}{
		{"local, alone", lan, false, false, 0, lanAnswer},
		{"local, after the race", lan, true, false, 0, lanAnswer},
		{"local, answered", lan, true, true, lanUpgrade, 0},
		{"Tailscale's own app, 1.5 s in the race", ts, true, false, 0, overlayRaceTimeout},
		{"Tailscale, answered", ts, true, true, 0, 0},
		{"on the internet", "203.0.113.7:7890", false, false, 0, 0},
		{"by name", "wss://relay.example.com/x", false, false, 0, 0},
	} {
		if dial, tcp := Patience(c.ep, c.raced, c.connected); dial != c.dial || tcp != c.tcp {
			t.Errorf("%s: %v, %v; want %v, %v", c.name, dial, tcp, c.dial, c.tcp)
		}
	}
}

// TestTCPTimeoutLeavesTheRest: it ends a dial nobody answers, not a slow answer to the upgrade.
func TestTCPTimeoutLeavesTheRest(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		time.Sleep(400 * time.Millisecond)
		_ = c.Close()
	}()
	st, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	_, _, err = Connect(ConnectOptions{Endpoint: ln.Addr().String(), Store: st, TCPTimeout: 100 * time.Millisecond})
	if took := time.Since(began); err == nil || took < 350*time.Millisecond {
		t.Errorf("ended after %v: %v", took, err)
	}
}

func TestMoreTime(t *testing.T) {
	const lan, ts = "192.168.1.9:7890", "100.101.102.103:7890"
	for _, c := range []struct {
		cands []string
		want  string
	}{{[]string{lan, ts}, ts}, {[]string{lan, "10.0.0.9:7890"}, lan}, {[]string{ts, lan}, ts}} {
		if got := moreTime(c.cands); got != c.want {
			t.Errorf("%v: %s, want %s", c.cands, got, c.want)
		}
	}
}

func TestRacePreferredRemembersButFallsBack(t *testing.T) {
	a, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	preferred := b.Addr().String()
	live := a.Addr().String()
	cands := []string{live, preferred}
	check := func(want string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		win, c, _ := RacePreferred(ctx, cands, preferred)
		if c != nil {
			defer c.Close()
		}
		if c == nil || win != want {
			t.Fatalf("got %q, wanted %q", win, want)
		}
	}
	check(preferred)
	b.Close()
	check(live)
}

func TestResumeAfterPortUpgrade(t *testing.T) {
	original := []string{"192.168.1.8:7890", "[fd00::2]:7890", "100.64.0.1:1234", "0123456789abcdef.group.invalid:7890", "wss://example.org:7890/ws", "192.168.1.8:24946"}
	if got := ResumeEndpoints(original, "", nil); !slices.Equal(got, original) {
		t.Fatal("added endpoints to unpinned dial", got)
	}
	want := append(slices.Clone(original), "[fd00::2]:24946")
	if got := ResumeEndpoints(original, "0123456789abcdef", nil); !slices.Equal(got, want) {
		t.Fatal(got)
	}
}
