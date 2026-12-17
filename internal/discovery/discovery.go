package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"anyremote/internal/protocol"
	"anyremote/internal/tailnet"
	"anyremote/internal/wgnet"
)

const (
	DiscoveryUDPPort = 7891
	BeaconMagic      = "ANYREMOTE_V1"
)

type BeaconPacket struct {
	Magic string            `json:"magic"`
	Kind  string            `json:"kind"` // "announce" or "query"
	Host  protocol.HostInfo `json:"host,omitempty"`
}

// DiscoveredHost represents a reachable anyremoted host on LAN or Tailscale.
type DiscoveredHost struct {
	Host     protocol.HostInfo `json:"host"`
	Endpoint string            `json:"endpoint"` // host:port
	Source   string            `json:"source"`   // "lan", "tailscale", "manual"
	LastSeen time.Time         `json:"last_seen"`
}

// LocalIPv4Addresses returns non-loopback IPv4 addresses (including Tailscale 100.x.y.z).
func LocalIPv4Addresses() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			s := ip4.String()
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	sort.Strings(out)
	return out
}

// StartAdvertiser broadcasts UDP presence beacons on LAN and answers active queries.
func StartAdvertiser(ctx context.Context, infoProvider func() protocol.HostInfo) error {
	addr := &net.UDPAddr{IP: net.IPv4zero, Port: DiscoveryUDPPort}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		return err
	}

	sendAnnounce := func(dst *net.UDPAddr) {
		pkt := BeaconPacket{
			Magic: BeaconMagic,
			Kind:  "announce",
			Host:  infoProvider(),
		}
		raw, err := json.Marshal(pkt)
		if err != nil {
			return
		}
		_, _ = conn.WriteToUDP(raw, dst)
	}

	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	// Respond to active query broadcasts immediately.
	go func() {
		buf := make([]byte, 4096)
		for {
			n, remote, err := conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			var pkt BeaconPacket
			if json.Unmarshal(buf[:n], &pkt) == nil && pkt.Magic == BeaconMagic && pkt.Kind == "query" {
				sendAnnounce(remote)
			}
		}
	}()

	// Periodic LAN broadcast every 3 seconds.
	go func() {
		bcast := &net.UDPAddr{IP: net.IPv4bcast, Port: DiscoveryUDPPort}
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		sendAnnounce(bcast)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				sendAnnounce(bcast)
			}
		}
	}()

	return nil
}

// Scanner discovers hosts via UDP LAN broadcast and Tailscale peer probing.
type Scanner struct {
	mu    sync.RWMutex
	hosts map[string]DiscoveredHost // keyed by HostID
}

func NewScanner() *Scanner {
	return &Scanner{
		hosts: make(map[string]DiscoveredHost),
	}
}

func (s *Scanner) List() []DiscoveredHost {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cutoff := time.Now().Add(-30 * time.Second)
	out := make([]DiscoveredHost, 0, len(s.hosts))
	for _, h := range s.hosts {
		if h.Source == "manual" || h.LastSeen.After(cutoff) {
			out = append(out, h)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Host.Hostname < out[j].Host.Hostname
	})
	return out
}

func (s *Scanner) Upsert(h DiscoveredHost) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h.LastSeen = time.Now()
	s.hosts[h.Host.HostID] = h
}

func (s *Scanner) Start(ctx context.Context, defaultPort int) {
	go s.listenAndQueryLAN(ctx)
	go s.pollTailscaleAndLoopback(ctx, defaultPort)
}

func (s *Scanner) listenAndQueryLAN(ctx context.Context) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return
	}
	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	go func() {
		buf := make([]byte, 8192)
		for {
			n, remote, err := conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			var pkt BeaconPacket
			if json.Unmarshal(buf[:n], &pkt) == nil && pkt.Magic == BeaconMagic && pkt.Kind == "announce" && pkt.Host.HostID != "" {
				port := pkt.Host.Port
				if port == 0 {
					port = protocol.DefaultPort
				}
				s.Upsert(DiscoveredHost{
					Host:     pkt.Host,
					Endpoint: fmt.Sprintf("%s:%d", remote.IP.String(), port),
					Source:   "lan",
				})
			}
		}
	}()

	sendQuery := func() {
		raw, _ := json.Marshal(BeaconPacket{Magic: BeaconMagic, Kind: "query"})
		_, _ = conn.WriteToUDP(raw, &net.UDPAddr{IP: net.IPv4bcast, Port: DiscoveryUDPPort})
	}
	sendQuery()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sendQuery()
		}
	}
}

func (s *Scanner) pollTailscaleAndLoopback(ctx context.Context, defaultPort int) {
	probe := func() {
		// Always probe localhost so local testing/control works immediately even when Wi-Fi blocks broadcast.
		if info, err := ProbeHTTPInfo(ctx, fmt.Sprintf("127.0.0.1:%d", defaultPort)); err == nil {
			s.Upsert(DiscoveredHost{
				Host:     info,
				Endpoint: fmt.Sprintf("127.0.0.1:%d", defaultPort),
				Source:   "lan",
			})
		}
		// Every peer at once: one that doesn't answer mustn't hold up the rest. Upserts keep the
		// order tailnetPeerIPs gives (the built-in node's address last, so it's the one kept).
		ips := tailnetPeerIPs()
		found := make([]*protocol.HostInfo, len(ips))
		var wg sync.WaitGroup
		for i, ip := range ips {
			wg.Add(1)
			go func(i int, ip string) {
				defer wg.Done()
				if info, err := ProbeHTTPInfo(ctx, fmt.Sprintf("%s:%d", ip, defaultPort)); err == nil {
					found[i] = &info
				}
			}(i, ip)
		}
		wg.Wait()
		for i, info := range found {
			if info != nil {
				s.Upsert(DiscoveredHost{
					Host:     *info,
					Endpoint: fmt.Sprintf("%s:%d", ips[i], defaultPort),
					Source:   "tailscale",
				})
			}
		}
	}
	// The built-in node coming up (or its peers changing) is a reason to look again at once,
	// not at the next tick.
	kick := make(chan struct{}, 1)
	var mu sync.Mutex
	lastPeers := ""
	unwatch := tailnet.Watch(func(st tailnet.Status) {
		mu.Lock()
		defer mu.Unlock()
		peers := ""
		if st.State == tailnet.StateRunning {
			peers = strings.Join(tailnet.OnlinePeerIPs(), ",")
		}
		if peers != lastPeers {
			lastPeers = peers
			select {
			case kick <- struct{}{}:
			default:
			}
		}
	})
	defer unwatch()
	lastWG := ""
	unwatchWG := wgnet.Watch(func(st wgnet.Status) {
		mu.Lock()
		defer mu.Unlock()
		peers := ""
		if st.State == wgnet.StateRunning {
			peers = strings.Join(wgnet.PeerHosts(), ",")
		}
		if peers != lastWG {
			lastWG = peers
			select {
			case kick <- struct{}{}:
			default:
			}
		}
	})
	defer unwatchWG()
	probe()
	ticker := time.NewTicker(8 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			probe()
		case <-kick:
			probe()
			ticker.Reset(8 * time.Second)
		}
	}
}

// ProbeHTTPInfo queries GET http://<endpoint>/api/v1/info to verify a host.
func ProbeHTTPInfo(ctx context.Context, endpoint string) (protocol.HostInfo, error) {
	cctx, cancel := context.WithTimeout(ctx, 900*time.Millisecond)
	defer cancel()
	url := endpoint
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		url = "http://" + url
	}
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, strings.TrimRight(url, "/")+"/api/v1/info", nil)
	if err != nil {
		return protocol.HostInfo{}, err
	}
	resp, err := tailnet.HTTPClient.Do(req)
	if err != nil {
		return protocol.HostInfo{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return protocol.HostInfo{}, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	var info protocol.HostInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return protocol.HostInfo{}, err
	}
	return info, nil
}

// tailnetPeerIPs lists the peers of the Tailscale app and of the in-process Tailscale node
// (internal/tailnet), each address once. A computer running both answers on each; the built-in
// node's address comes last, so its probe is the one a computer is listed under (Upsert keeps the
// last), as the way AnyRemote itself runs.
func tailnetPeerIPs() []string {
	seen := map[string]bool{}
	var out []string
	for _, ip := range append(append(tailscalePeerIPs(), tailnet.OnlinePeerIPs()...), wgnet.PeerHosts()...) {
		if !seen[ip] {
			seen[ip] = true
			out = append(out, ip)
		}
	}
	return out
}

func tailscalePeerIPs() []string {
	bins := []string{
		"tailscale",
		"/usr/local/bin/tailscale",
		"/opt/homebrew/bin/tailscale",
		"/Applications/Tailscale.app/Contents/MacOS/Tailscale",
	}
	var raw []byte
	var err error
	for _, b := range bins {
		cmd := exec.Command(b, "status", "--json")
		raw, err = cmd.Output()
		if err == nil && len(raw) > 0 {
			break
		}
	}
	if len(raw) == 0 {
		return nil
	}
	var parsed struct {
		Peer map[string]struct {
			Online       bool     `json:"Online"`
			TailscaleIPs []string `json:"TailscaleIPs"`
		} `json:"Peer"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return nil
	}
	var ips []string
	for _, peer := range parsed.Peer {
		if !peer.Online {
			continue
		}
		for _, ip := range peer.TailscaleIPs {
			if strings.Contains(ip, ".") {
				ips = append(ips, ip)
				break
			}
		}
	}
	return ips
}
