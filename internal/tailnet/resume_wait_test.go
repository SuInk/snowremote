package tailnet

import (
	"context"
	"net/netip"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tailcfg"
	"testing"
	"time"
)

// Coming back from the background that hangs doesn't hold a dial forever.
func TestWaitResumedEnds(t *testing.T) {
	resuming.Lock()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	began := time.Now()
	waitResumed(ctx)
	if d := time.Since(began); d < 90*time.Millisecond || d > 2*time.Second {
		t.Fatalf("waited %v", d)
	}
	resuming.Unlock()
	waitResumed(context.Background())
	if !resuming.TryLock() {
		t.Fatal("left locked")
	}
	resuming.Unlock()
}

func TestResumePeer(t *testing.T) {
	st := Status{State: StateRunning, Peers: []Peer{{DNSName: "desk.home.ts.net", IPs: []string{"100.75.1.5"}}}}
	for addr, want := range map[string]string{"desk.home.ts.net:5900": "100.75.1.5", "100.72.1.4:2222": "100.72.1.4", "[fd7a:115c:a1e0::1]:3389": "fd7a:115c:a1e0::1", "192.168.1.1:5900": "", "not-here.ts.net:443": "", "invalid": ""} {
		ip := resumePeer(st, addr)
		if ip.IsValid() != (want != "") || (want != "" && ip.String() != want) {
			t.Fatalf("%s gave %v, want %s", addr, ip, want)
		}
	}
	st.State = StateOff
	if resumePeer(st, "100.75.1.5:22").IsValid() {
		t.Fatal("inactive node probed")
	}
}

type routeProbe struct {
	replies []*ipnstate.PingResult
	tries   int
}

func (p *routeProbe) Ping(ctx context.Context, ip netip.Addr, typ tailcfg.PingType) (*ipnstate.PingResult, error) {
	p.tries++
	if len(p.replies) == 0 {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	r := p.replies[0]
	p.replies = p.replies[1:]
	return r, nil
}
func TestConfirmDirect(t *testing.T) {
	direct := &ipnstate.PingResult{Endpoint: "192.0.2.2:41642"}
	relay := &ipnstate.PingResult{DERPRegionID: 1}
	for _, tc := range []struct {
		name    string
		replies []*ipnstate.PingResult
		keep    bool
		tries   int
	}{
		{"healthy", []*ipnstate.PingResult{direct}, true, 1},
		{"late direct", []*ipnstate.PingResult{relay, direct}, true, 2},
		{"relay only", []*ipnstate.PingResult{relay, relay}, false, 2},
		{"expired", []*ipnstate.PingResult{{Err: "expired"}}, false, 1},
		{"timeout", nil, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 350*time.Millisecond)
			defer cancel()
			p := &routeProbe{replies: tc.replies}
			if got := confirmDirect(ctx, p, netip.MustParseAddr("100.64.1.2")); got != tc.keep || p.tries != tc.tries {
				t.Fatalf("kept=%v, attempts=%d", got, p.tries)
			}
		})
	}
}
