package discovery

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"sync"
	"testing"

	"golang.org/x/net/dns/dnsmessage"

	"anyremote/internal/devicegroup"
	"anyremote/internal/protocol"
	"anyremote/internal/securechan"
)

func TestVirtualInterfaceAndLANPriority(t *testing.T) {
	if DiscoveryUDPPort != 24947 {
		t.Fatalf("DiscoveryUDPPort = %d, want 24947", DiscoveryUDPPort)
	}
	if !isValidBeaconMagic("SNOWREMOTE_V1") || !isValidBeaconMagic("ANYREMOTE_V1") {
		t.Fatal("expected both SNOWREMOTE_V1 and legacy ANYREMOTE_V1 beacon magics to be accepted")
	}
	for _, virt := range []string{
		"lo0", "utun4", "tun0", "wintun", "wg0", "Tailscale",
		"vEthernet (WSL (Hyper-V firewall))", "docker0", "Clash", "Mihomo", "awdl0", "llw0",
	} {
		if !IsVirtualInterfaceName(virt) {
			t.Fatalf("expected virtual interface: %q", virt)
		}
	}
	for _, phys := range []string{"en0", "en1", "eth0", "wlan0", "Wi-Fi", "Ethernet"} {
		if IsVirtualInterfaceName(phys) {
			t.Fatalf("expected physical interface: %q", phys)
		}
	}

	local := []netip.Prefix{netip.MustParsePrefix("192.168.31.42/24")}
	got := PrioritizeLANIPv4s([]string{
		"198.18.0.1",
		"100.88.1.2",
		"172.25.160.1",
		"169.254.10.20",
		"127.0.0.1",
		"10.0.0.5",
		"192.168.31.100",
	}, local)
	want := []string{"192.168.31.100", "10.0.0.5", "172.25.160.1"}
	if !slices.Equal(got, want) {
		t.Fatalf("PrioritizeLANIPv4s = %v, want %v", got, want)
	}

	eps := PrioritizeLANEndpoints([]string{
		"172.25.160.1:24946",
		"198.18.0.2:24946",
		"100.100.1.2:24946",
		"192.168.31.88:24946",
		"8.8.8.8:24946",
	}, local)
	wantEps := []string{"192.168.31.88:24946", "172.25.160.1:24946"}
	if !slices.Equal(eps, wantEps) {
		t.Fatalf("PrioritizeLANEndpoints = %v, want %v", eps, wantEps)
	}
}

func TestMDNSAnswerAndParseRoundTrip(t *testing.T) {
	info := protocol.HostInfo{
		HostID:   "0123456789abcdef",
		Hostname: "书房台式机.local",
		Port:     24946,
		HasGUI:   true,
	}
	snap, ok := buildMDNSSnapshot(info, []string{protocol.BonjourType, protocol.LegacyBonjourType})
	if !ok {
		t.Fatal("buildMDNSSnapshot failed")
	}
	// Inject deterministic LAN IPs so test works offline without active Wi-Fi.
	snap.ipv4s = [][4]byte{{172, 25, 160, 1}, {192, 168, 31, 77}}
	for i, kv := range snap.txt {
		if len(kv) >= 6 && kv[:6] == "addrs=" {
			snap.txt[i] = "addrs=172.25.160.1,192.168.31.77"
		}
	}

	for _, svcType := range []string{protocol.BonjourType + ".local.", protocol.LegacyBonjourType + ".local."} {
		q := dnsmessage.Message{
			Questions: []dnsmessage.Question{{
				Name:  dnsmessage.MustNewName(svcType),
				Type:  dnsmessage.TypePTR,
				Class: mdnsClassQU,
			}},
		}
		qRaw, err := q.Pack()
		if err != nil {
			t.Fatal(err)
		}
		resp, unicast, multicast := answerMDNSQuery(qRaw, snap)
		if len(resp) == 0 || !unicast || multicast {
			t.Fatalf("query %s: len=%d unicast=%v multicast=%v", svcType, len(resp), unicast, multicast)
		}
		local := []netip.Prefix{netip.MustParsePrefix("192.168.31.15/24")}
		hosts := parseMDNSDiscoveredHosts(resp, net.IPv4(192, 168, 31, 77), local)
		if len(hosts) != 1 {
			t.Fatalf("query %s: got %d hosts, want 1", svcType, len(hosts))
		}
		h := hosts[0]
		if h.Host.HostID != info.HostID || h.Host.Hostname != "书房台式机.local" || !h.Host.HasGUI {
			t.Fatalf("unexpected host metadata: %+v", h)
		}
		if h.Endpoint != "192.168.31.77:24946" || !slices.Equal(h.Others, []string{"172.25.160.1:24946"}) {
			t.Fatalf("expected same-subnet IPv4 first: endpoint=%s others=%v", h.Endpoint, h.Others)
		}
	}
}

func TestVerifiedLANProbeUpgradesGroupAndRejectsSpoof(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	hostID, err := securechan.HostIDForKey(pubB64)
	if err != nil {
		t.Fatal(err)
	}

	otherPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	otherPubB64 := base64.StdEncoding.EncodeToString(otherPub)

	validSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(protocol.HostInfo{
			HostID:    hostID,
			Hostname:  "Studio-PC",
			OS:        "windows",
			HasGUI:    true,
			PublicKey: pubB64,
		})
	}))
	defer validSrv.Close()

	spoofSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Claims hostID, but serves another key.
		_ = json.NewEncoder(w).Encode(protocol.HostInfo{
			HostID:    hostID,
			Hostname:  "Spoof-PC",
			PublicKey: otherPubB64,
		})
	}))
	defer spoofSrv.Close()

	lanClient := newDirectLANProbeClient(true)
	validEP := validSrv.Listener.Addr().String()
	spoofEP := spoofSrv.Listener.Addr().String()

	if _, err := probeVerifiedLANHost(context.Background(), lanClient, spoofEP, ""); err == nil {
		t.Fatal("expected spoofed PublicKey to be rejected")
	}
	info, err := probeVerifiedLANHost(context.Background(), lanClient, validEP, hostID)
	if err != nil || info.Hostname != "Studio-PC" {
		t.Fatalf("expected valid host to pass verification: info=%+v err=%v", info, err)
	}

	sc := NewScanner()
	sc.SetGroup(devicegroup.State{
		Connected: true,
		Devices: []devicegroup.Device{{
			ID:       hostID,
			Name:     "Studio-PC",
			Platform: "windows",
			Key:      pubB64,
			Online:   true,
			Host:     true,
			GUI:      true,
			LANAddrs: []string{"192.168.50.10:24946"},
		}},
	})
	// Simulate the verified local probe succeeding on LAN while group relay is also present.
	sc.Upsert(DiscoveredHost{Host: info, Endpoint: "192.168.50.10:24946", Source: "lan"})
	list := sc.MobileList()
	if len(list) != 1 {
		t.Fatalf("got %d hosts, want 1", len(list))
	}
	if list[0].Source != "lan" || list[0].Endpoint != "192.168.50.10:24946" {
		t.Fatalf("expected LAN route primary: %+v", list[0])
	}
	if !slices.Contains(list[0].Others, devicegroup.Endpoint(hostID)) {
		t.Fatalf("expected group relay preserved as fallback in Others: %+v", list[0].Others)
	}
}

func TestWebNearbyFetchAndAnnounce(t *testing.T) {
	var mu sync.Mutex
	var stored []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != webNearbyPath {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodPost {
			var req struct {
				ID        string   `json:"id"`
				Endpoints []string `json:"endpoints"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			stored = slices.Clone(req.Endpoints)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"endpoints": stored})
	}))
	defer srv.Close()

	t.Setenv("ANYREMOTE_NEARBY_URL", srv.URL)
	if got := NearbyService(); got != srv.URL {
		t.Fatalf("NearbyService() = %q, want %q", got, srv.URL)
	}

	mu.Lock()
	stored = []string{"192.168.1.66:24946"}
	mu.Unlock()

	eps, err := fetchWebNearbyCandidates(context.Background(), newWebNearbyHTTPClient(), srv.URL)
	if err != nil || !slices.Equal(eps, []string{"192.168.1.66:24946"}) {
		t.Fatalf("fetchWebNearbyCandidates = %v, %v", eps, err)
	}
}
