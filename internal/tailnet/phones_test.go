package tailnet

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"tailscale.com/ipn/ipnstate"
	"tailscale.com/types/key"
	"tailscale.com/types/views"
)

type phoneStatus struct{ st *ipnstate.Status }

func (s phoneStatus) Status(context.Context) (*ipnstate.Status, error) { return s.st, nil }

type noticeSink struct {
	net.PacketConn
	destinations []string
}

func (s *noticeSink) WriteTo(b []byte, addr net.Addr) (int, error) {
	s.destinations = append(s.destinations, addr.String()+" "+string(b))
	return len(b), nil
}

func TestPhoneNoticeUsesOwningInterface(t *testing.T) {
	status := phoneStatus{&ipnstate.Status{
		BackendState: "Running", Self: &ipnstate.PeerStatus{UserID: 1},
		TailscaleIPs: []netip.Addr{netip.MustParseAddr("100.70.1.1")},
		Peer: map[key.NodePublic]*ipnstate.PeerStatus{
			key.NewNode().Public(): {UserID: 1, Online: true, OS: "iOS", TailscaleIPs: []netip.Addr{netip.MustParseAddr("100.70.1.2")}},
		},
	}}
	var sink noticeSink
	listen := func(network, addr string) (net.PacketConn, error) {
		if network != "udp4" || addr != "100.70.1.1:0" {
			t.Fatalf("unexpected bind: %s %s", network, addr)
		}
		conn, err := net.ListenPacket(network, "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		sink.PacketConn = conn
		return &sink, nil
	}
	var schedule phoneSchedule
	schedule.notifyVia(t.Context(), time.Now(), status, listen, 24947, []byte("notice"), nil)
	if !slices.Equal(sink.destinations, []string{"100.70.1.2:24947 notice"}) {
		t.Fatalf("unexpected packets: %v", sink.destinations)
	}
}

func TestPhoneTargets(t *testing.T) {
	ip := netip.MustParseAddr
	st := &ipnstate.Status{BackendState: "Running", Self: &ipnstate.PeerStatus{UserID: 8},
		TailscaleIPs: []netip.Addr{ip("100.70.1.1")}, Peer: map[key.NodePublic]*ipnstate.PeerStatus{}}
	add := func(os, addr string) *ipnstate.PeerStatus {
		p := &ipnstate.PeerStatus{UserID: 8, OS: os, Online: true, TailscaleIPs: []netip.Addr{ip(addr)}}
		st.Peer[key.NewNode().Public()] = p
		return p
	}
	add("iOS", "100.70.1.2")
	add("android", "100.70.1.3")
	add("iOS", "100.70.1.4").UserID = 9
	add("android", "100.70.1.5").Online = false
	add("windows", "100.70.1.6")
	add("iOS", "100.70.1.7").AltSharerUserID = 9
	tags := views.SliceOf([]string{"tag:work"})
	add("android", "100.70.1.8").Tags = &tags
	add("android", "100.100.100.100")
	add("iOS", "203.0.113.9")
	add("iOS", "100.70.1.1")
	src, got := phoneTargets(st)
	if src != ip("100.70.1.1") || len(got) != 2 || !slices.Contains(got, ip("100.70.1.2")) || !slices.Contains(got, ip("100.70.1.3")) {
		t.Fatalf("unexpected targets %v -> %v", src, got)
	}
	st.Self.Tags = &tags
	if _, got := phoneTargets(st); len(got) != 0 {
		t.Fatalf("tagged host should not announce: %v", got)
	}
	st.Self.Tags = nil
	st.BackendState = "Stopped"
	if _, got := phoneTargets(st); len(got) != 0 {
		t.Fatalf("stopped network: %v", got)
	}
}

func TestPhoneSchedule(t *testing.T) {
	src := netip.MustParseAddr("100.70.1.1")
	a := netip.MustParseAddr("100.70.1.2")
	b := netip.MustParseAddr("100.70.1.3")
	var schedule phoneSchedule
	start := time.Unix(100, 0)
	var sent []int
	for sec := 0; sec <= 150; sec += 3 {
		now := start.Add(time.Duration(sec) * time.Second)
		if sec == 30 {
			now = now.Add(-time.Millisecond)
		}
		if len(schedule.due(now, src, []netip.Addr{a}, nil)) > 0 {
			sent = append(sent, sec)
		}
	}
	if !slices.Equal(sent, []int{0, 3, 6, 9, 12, 15, 18, 21, 24, 27, 30, 90, 150}) {
		t.Fatalf("unexpected notice times %v", sent)
	}
	check := func(sec int, online []netip.Addr, muted netip.Addr, want ...netip.Addr) {
		t.Helper()
		got := schedule.due(start.Add(time.Duration(sec)*time.Second), src, online, func(ip netip.Addr) bool { return ip == muted })
		if !slices.Equal(got, want) {
			t.Fatalf("at %ds: got %v, want %v", sec, got, want)
		}
	}
	both := []netip.Addr{a, b}
	check(153, both, netip.Addr{}, b) // B joins without restarting A's burst
	check(156, []netip.Addr{b}, b)
	check(159, both, b, a) // A came back online
	check(162, both, a, b) // B was unpaired
	check(165, both, a, b)
	src = netip.MustParseAddr("100.70.1.9")
	check(166, both, netip.Addr{}, a, b)
}
