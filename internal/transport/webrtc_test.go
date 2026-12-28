package transport

import (
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"anyremote/internal/protocol"
)

func TestICEInterfaceAndIPFilters(t *testing.T) {
	for _, badIface := range []string{"utun0", "utun4", "tun0", "tailscale0", "wg0", "docker0", "veth9a1", "br-1234", "awdl0", "llw0", "clash"} {
		if isPhysicalICEInterface(badIface) {
			t.Errorf("expected virtual/tunnel interface %q to be filtered out", badIface)
		}
	}
	for _, goodIface := range []string{"en0", "en1", "eth0", "wlan0", "pdp_ip0", "rmnet_data0", "bridge100"} {
		if !isPhysicalICEInterface(goodIface) {
			t.Errorf("expected physical interface %q to be kept", goodIface)
		}
	}

	// Local carrier CGNAT 100.64.x.y must be allowed locally (for 4G/5G UDPv4 STUN srflx binding),
	// while rejected as a direct remote host candidate target (avoiding Tailscale CGNAT double-tunneling).
	cgnatIP := net.ParseIP("100.71.61.108")
	if !isLocalICEIP(cgnatIP) {
		t.Fatal("expected 100.64/10 to be allowed locally for cellular STUN binding")
	}
	if isRemoteICEIP(cgnatIP) {
		t.Fatal("expected 100.64/10 to be rejected as remote direct ICE host candidate")
	}

	// Proxy fake-IPs (198.18.0.0/15) and Tailscale/ULA IPv6 (fd7a::/48) are rejected on both ends.
	for _, badIP := range []string{"198.18.0.1", "198.19.255.1", "fe80::1", "fd7a:115c:a1e0::1", "fc00::1"} {
		ip := net.ParseIP(badIP)
		if isLocalICEIP(ip) || isRemoteICEIP(ip) {
			t.Errorf("expected %s to be filtered out", badIP)
		}
	}

	// LAN IPv4, public IPv4, and native global unicast IPv6 (2408/2409/240e) must pass both filters.
	for _, goodIP := range []string{"192.168.1.25", "10.0.0.8", "223.5.5.5", "240e:3b0:1234::88", "2409:8a00:1000::1"} {
		ip := net.ParseIP(goodIP)
		if !isLocalICEIP(ip) || !isRemoteICEIP(ip) {
			t.Errorf("expected %s to pass ICE IP filters", goodIP)
		}
	}
}

func TestTrickleICECandidateGatingAndEarlyRemoteBuffer(t *testing.T) {
	var offerEmitted atomic.Int32
	var ansEmitted atomic.Int32
	offerConnected := make(chan struct{}, 1)
	ansConnected := make(chan struct{}, 1)

	var offerPeer, ansPeer *Peer
	var candMu sync.Mutex
	var ansCands []protocol.WebRTCCandidatePayload
	forwardToOfer := false

	var err error
	var offerSDP protocol.WebRTCSDPPayload
	offerPeer, offerSDP, err = NewOfferPeer(nil, PeerCallbacks{
		HoldTrickle: true,
		OnCandidate: func(c protocol.WebRTCCandidatePayload) {
			offerEmitted.Add(1)
			if ansPeer != nil {
				_ = ansPeer.AddCandidate(c)
			}
		},
		OnState: func(connected bool) {
			if connected {
				select {
				case offerConnected <- struct{}{}:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatalf("NewOfferPeer: %v", err)
	}
	defer offerPeer.Close()

	// Give SetLocalDescription's gatherer a moment; HoldTrickle must hold all candidates until StartTrickle.
	time.Sleep(30 * time.Millisecond)
	if got := offerEmitted.Load(); got != 0 {
		t.Fatalf("expected 0 candidates emitted before StartTrickle, got %d", got)
	}

	var ansSDP protocol.WebRTCSDPPayload
	ansPeer, ansSDP, err = NewAnswerPeer(offerSDP, nil, PeerCallbacks{
		HoldTrickle: true,
		OnCandidate: func(c protocol.WebRTCCandidatePayload) {
			ansEmitted.Add(1)
			candMu.Lock()
			if forwardToOfer {
				candMu.Unlock()
				_ = offerPeer.AddCandidate(c)
				return
			}
			ansCands = append(ansCands, c)
			candMu.Unlock()
		},
		OnState: func(connected bool) {
			if connected {
				select {
				case ansConnected <- struct{}{}:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatalf("NewAnswerPeer: %v", err)
	}
	defer ansPeer.Close()

	if got := ansEmitted.Load(); got != 0 {
		t.Fatalf("expected 0 answer candidates emitted before StartTrickle, got %d", got)
	}

	// Simulate answer candidates arriving at offerPeer BEFORE ApplyAnswer (early trickle arrival):
	// AddCandidate must buffer them cleanly instead of failing with ErrNoRemoteDescription.
	ansPeer.StartTrickle()
	offerPeer.StartTrickle()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		candMu.Lock()
		n := len(ansCands)
		candMu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	candMu.Lock()
	early := append([]protocol.WebRTCCandidatePayload(nil), ansCands...)
	forwardToOfer = true
	candMu.Unlock()

	for _, c := range early {
		if err := offerPeer.AddCandidate(c); err != nil {
			t.Fatalf("early AddCandidate before ApplyAnswer failed: %v", err)
		}
	}

	if err := offerPeer.ApplyAnswer(ansSDP); err != nil {
		t.Fatalf("ApplyAnswer: %v", err)
	}

	select {
	case <-offerConnected:
	case <-time.After(5 * time.Second):
		t.Fatal("offerPeer did not connect after gated Trickle ICE")
	}
	select {
	case <-ansConnected:
	case <-time.After(5 * time.Second):
		t.Fatal("ansPeer did not connect after gated Trickle ICE")
	}

	// Once data channels have opened the check also works on a still screen.
	for until := time.Now().Add(2 * time.Second); !offerPeer.TakesFrames() && time.Now().Before(until); {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	if !offerPeer.CheckPath(550 * time.Millisecond) {
		t.Fatal("idle direct connection discarded on resume")
	}
	if !offerPeer.CheckPath(550 * time.Millisecond) {
		t.Fatal("second check lost the same connection")
	}
	offerPeer.Close()
	if offerPeer.CheckPath(550 * time.Millisecond) {
		t.Fatal("closed connection treated as direct")
	}
}
