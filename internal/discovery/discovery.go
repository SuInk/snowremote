package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"anyremote/internal/devicegroup"
	"anyremote/internal/protocol"
	"anyremote/internal/quietexec"
	"anyremote/internal/tailnet"
	"anyremote/internal/wgnet"
)

const (
	DiscoveryUDPPort       = protocol.DefaultPort + 1 // 24947, paired with TCP DefaultPort 24946 (avoids Clash 7890/7891)
	LegacyDiscoveryUDPPort = 7891                     // kept best-effort so older <=1.0.4 peers still meet
	BeaconMagic            = "SNOWREMOTE_V1"
	LegacyBeaconMagic      = "ANYREMOTE_V1"
)

func isValidBeaconMagic(m string) bool {
	return m == BeaconMagic || m == LegacyBeaconMagic
}

type BeaconPacket struct {
	Magic string            `json:"magic"`
	Kind  string            `json:"kind"` // "announce" or "query"
	Host  protocol.HostInfo `json:"host,omitempty"`
}

// DiscoveredHost represents a reachable snowremoted host on LAN or Tailscale.
type DiscoveredHost struct {
	Host     protocol.HostInfo `json:"host"`
	Endpoint string            `json:"endpoint"` // host:port
	// Others are more addresses of the same computer found the same way (each of its Tailscale
	// nodes: the system app's and SnowRemote's own), to try alongside Endpoint.
	Others   []string  `json:"others,omitempty"`
	Source   string    `json:"source"` // "lan", "tailscale", "manual"
	LastSeen time.Time `json:"last_seen"`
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

// StartAdvertiser broadcasts UDP presence beacons on LAN (port 24947, plus best-effort legacy 7891)
// and answers active queries.
func StartAdvertiser(ctx context.Context, infoProvider func() protocol.HostInfo) error {
	addr := &net.UDPAddr{IP: net.IPv4zero, Port: DiscoveryUDPPort}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		return err
	}
	// Best-effort legacy port 7891 listener; ignored when occupied (e.g. local SOCKS5 proxy on 7891).
	legacyConn, _ := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: LegacyDiscoveryUDPPort})

	sendAnnounce := func(c *net.UDPConn, magic string, dst *net.UDPAddr) {
		if c == nil {
			return
		}
		pkt := BeaconPacket{
			Magic: magic,
			Kind:  "announce",
			Host:  infoProvider(),
		}
		raw, err := json.Marshal(pkt)
		if err != nil {
			return
		}
		_, _ = c.WriteToUDP(raw, dst)
	}

	go func() {
		<-ctx.Done()
		_ = conn.Close()
		if legacyConn != nil {
			_ = legacyConn.Close()
		}
	}()

	serveQueries := func(c *net.UDPConn, defaultMagic string) {
		if c == nil {
			return
		}
		buf := make([]byte, 4096)
		for {
			n, remote, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			var pkt BeaconPacket
			if json.Unmarshal(buf[:n], &pkt) == nil && isValidBeaconMagic(pkt.Magic) && pkt.Kind == "query" {
				replyMagic := pkt.Magic
				if replyMagic == "" {
					replyMagic = defaultMagic
				}
				sendAnnounce(c, replyMagic, remote)
			}
		}
	}
	go serveQueries(conn, BeaconMagic)
	go serveQueries(legacyConn, LegacyBeaconMagic)

	// Periodic LAN broadcast every 3 seconds on 24947 (and legacy 7891 for older controllers).
	go func() {
		bcastConn := legacyConn
		if bcastConn == nil {
			bcastConn = conn
		}
		broadcastBoth := func() {
			for _, ip := range LANBroadcastIPv4s() {
				sendAnnounce(conn, BeaconMagic, &net.UDPAddr{IP: ip, Port: DiscoveryUDPPort})
				sendAnnounce(bcastConn, LegacyBeaconMagic, &net.UDPAddr{IP: ip, Port: LegacyDiscoveryUDPPort})
			}
		}
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		broadcastBoth()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				broadcastBoth()
			}
		}
	}()

	return nil
}

// Scanner discovers hosts via UDP LAN broadcast and Tailscale peer probing.
type Scanner struct {
	mu    sync.RWMutex
	hosts map[string]DiscoveredHost // keyed by HostID
	// bySource is what each way of finding a computer (local network, Tailscale) found last, so
	// that one doesn't wipe out the other's addresses: away from home only Tailscale's work.
	bySource     map[string]map[string]DiscoveredHost // HostID → source → entry
	groupDevices []devicegroup.Device
	groupKick    chan struct{}
	knownNames   map[string]KnownName
	known        []string // see SetKnown

	subMu  sync.Mutex
	subs   map[int]chan struct{}
	nextID int
}

func NewScanner() *Scanner {
	return &Scanner{
		hosts:     make(map[string]DiscoveredHost),
		bySource:  make(map[string]map[string]DiscoveredHost),
		groupKick: make(chan struct{}, 1),
		subs:      make(map[int]chan struct{}),
	}
}

func (s *Scanner) groupKickChan() <-chan struct{} {
	s.mu.Lock()
	if s.groupKick == nil {
		s.groupKick = make(chan struct{}, 1)
	}
	ch := s.groupKick
	s.mu.Unlock()
	return ch
}

// Subscribe returns a channel signaled whenever a host is added or refreshed; call stop when done.
func (s *Scanner) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	s.subMu.Lock()
	if s.subs == nil {
		s.subs = make(map[int]chan struct{})
	}
	id := s.nextID
	s.nextID++
	s.subs[id] = ch
	s.subMu.Unlock()
	return ch, func() {
		s.subMu.Lock()
		delete(s.subs, id)
		s.subMu.Unlock()
	}
}

func (s *Scanner) notify() {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	for _, ch := range s.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// staleAfter is how long an address found once stays listed without being found again.
const staleAfter = 30 * time.Second

// merged is one entry for a computer from what every source found lately: the local network's
// addresses first (the quickest at home), then Tailscale's.
func merged(srcs map[string]DiscoveredHost, now time.Time, maxAge time.Duration) (DiscoveredHost, bool) {
	var out DiscoveredHost
	var addrs []string
	seen := map[string]bool{}
	ok := false
	for _, src := range []string{"lan", "manual", "tailscale", sourcePhone, sourceKnown, "group"} {
		h, has := srcs[src]
		if !has {
			continue
		}
		ttl := maxAge
		if src == sourcePhone {
			ttl = tailnet.PhoneIdleInterval + 15*time.Second
		}
		if src != "manual" && now.Sub(h.LastSeen) > ttl {
			continue
		}
		if !ok {
			out, ok = h, true
		}
		if h.LastSeen.After(out.LastSeen) {
			out.LastSeen = h.LastSeen
			if src != "group" {
				out.Host = h.Host
			} // Direct probes have richer metadata.
		}
		for _, a := range append([]string{h.Endpoint}, h.Others...) {
			if a != "" && !seen[a] {
				seen[a] = true
				addrs = append(addrs, a)
			}
		}
	}
	if !ok {
		return out, false
	}
	out.Endpoint, out.Others = addrs[0], addrs[1:]
	if out.Source == sourceKnown || out.Source == sourcePhone {
		out.Source = addressSource(out.Endpoint)
	}
	return out, true
}

func (s *Scanner) List() []DiscoveredHost {
	return s.list(staleAfter)
}

// MobileList drops old LAN and saved routes promptly, even when the same
// computer is still reachable via a less frequent phone notice.
func (s *Scanner) MobileList() []DiscoveredHost {
	return s.list(15 * time.Second)
}

func (s *Scanner) list(maxAge time.Duration) []DiscoveredHost {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now()
	out := make([]DiscoveredHost, 0, len(s.hosts))
	for id, h := range s.hosts {
		// Again with the time now: an address not found lately (the home network, once away) drops.
		if m, ok := merged(s.bySource[id], now, maxAge); ok {
			out = append(out, m)
		} else if h.Source == "manual" {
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
	s.upsert(h)
	s.notify()
}
func (s *Scanner) upsert(h DiscoveredHost) {
	h.LastSeen = time.Now()
	srcs := s.bySource[h.Host.HostID]
	if srcs == nil {
		srcs = map[string]DiscoveredHost{}
		s.bySource[h.Host.HostID] = srcs
	}
	srcs[h.Source] = h
	if m, ok := merged(srcs, h.LastSeen, staleAfter); ok {
		s.hosts[h.Host.HostID] = m
	} else {
		s.hosts[h.Host.HostID] = h
	}
}

func (s *Scanner) Start(ctx context.Context, defaultPort int) {
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		go s.listenForComputers(ctx)
	}
	go s.listenAndQueryLAN(ctx)
	go s.listenAndQueryMDNS(ctx)
	go s.pollWebAndGroupLAN(ctx)
	go s.pollTailscaleAndLoopback(ctx, defaultPort)
	go s.pollKnown(ctx)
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
			if json.Unmarshal(buf[:n], &pkt) == nil && isValidBeaconMagic(pkt.Magic) && pkt.Kind == "announce" && pkt.Host.HostID != "" {
				port := pkt.Host.Port
				if port == 0 {
					port = protocol.DefaultPort
				}
				s.Upsert(DiscoveredHost{
					Host:     pkt.Host,
					Endpoint: net.JoinHostPort(remote.IP.String(), strconv.Itoa(port)),
					Source:   "lan",
				})
			}
		}
	}()

	sendQuery := func() {
		raw, _ := json.Marshal(BeaconPacket{Magic: BeaconMagic, Kind: "query"})
		legacyRaw, _ := json.Marshal(BeaconPacket{Magic: LegacyBeaconMagic, Kind: "query"})
		for _, ip := range LANBroadcastIPv4s() {
			_, _ = conn.WriteToUDP(raw, &net.UDPAddr{IP: ip, Port: DiscoveryUDPPort})
			_, _ = conn.WriteToUDP(legacyRaw, &net.UDPAddr{IP: ip, Port: LegacyDiscoveryUDPPort})
		}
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
	var inFlightMu sync.Mutex
	inFlight := map[string]bool{}
	recentInfo := map[string]protocol.HostInfo{}
	recentAt := map[string]time.Time{}
	silent := map[string]silence{} // peers that didn't answer: asked less and less often

	probe := func() {
		// Probe localhost in parallel so neither localhost nor Tailscale waits on the other.
		loopEP := fmt.Sprintf("127.0.0.1:%d", defaultPort)
		inFlightMu.Lock()
		loopBusy := inFlight[loopEP]
		if !loopBusy {
			inFlight[loopEP] = true
		}
		inFlightMu.Unlock()
		if !loopBusy {
			go func() {
				defer func() {
					inFlightMu.Lock()
					delete(inFlight, loopEP)
					inFlightMu.Unlock()
				}()
				if info, err := ProbeHTTPInfo(ctx, loopEP); err == nil {
					s.Upsert(DiscoveredHost{
						Host:     info,
						Endpoint: loopEP,
						Source:   "lan",
					})
				}
			}()
		}

		// Probe every online Tailscale / WireGuard peer concurrently and publish each answering
		// computer immediately — never wait for unrelated non-SnowRemote peers to time out (8s).
		ips := tailnetPeerIPs()
		if len(ips) == 0 {
			return
		}
		publishIPs := func(changedID string) {
			inFlightMu.Lock()
			now := time.Now()
			found := make([]*protocol.HostInfo, len(ips))
			for i, ip := range ips {
				if at, ok := recentAt[ip]; ok && now.Sub(at) <= staleAfter {
					cp := recentInfo[ip]
					found[i] = &cp
				}
			}
			inFlightMu.Unlock()
			for _, h := range groupByHost(ips, found, defaultPort, tailnet.PeerPath) {
				if changedID == "" || h.Host.HostID == changedID {
					s.Upsert(h)
				}
			}
		}
		for _, ip := range ips {
			inFlightMu.Lock()
			if inFlight[ip] || time.Now().Before(silent[ip].until) {
				inFlightMu.Unlock()
				continue
			}
			inFlight[ip] = true
			inFlightMu.Unlock()
			go func(ip string) {
				defer func() {
					inFlightMu.Lock()
					delete(inFlight, ip)
					inFlightMu.Unlock()
				}()
				info, err := probeHTTPInfo(ctx, net.JoinHostPort(ip, strconv.Itoa(defaultPort)), overlayProbeTimeout)
				if err != nil {
					inFlightMu.Lock()
					if at, ok := recentAt[ip]; !ok || time.Since(at) > knownFor {
						silent[ip] = silent[ip].again(time.Now())
					}
					inFlightMu.Unlock()
					return
				}
				inFlightMu.Lock()
				delete(silent, ip)
				recentInfo[ip] = info
				recentAt[ip] = time.Now()
				inFlightMu.Unlock()
				publishIPs(info.HostID)
			}(ip)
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
			inFlightMu.Lock()
			clear(silent) // the network or its devices changed: ask everyone again
			inFlightMu.Unlock()
			probe()
			ticker.Reset(8 * time.Second)
		}
	}
}

// Most devices on a tailnet don't run SnowRemote, and asking each of them every few seconds costs a
// phone data and battery, more so through a relay. One that doesn't answer is left alone for longer
// each time, up to silentMax; a computer that answered within knownFor is always asked.
const (
	silentFirst = 10 * time.Second
	silentMax   = 30 * time.Second
	knownFor    = 5 * time.Minute
)

// silence is how long a peer that didn't answer is left alone.
type silence struct {
	wait  time.Duration
	until time.Time
}

func (s silence) again(now time.Time) silence {
	s.wait = min(max(silentFirst, s.wait*2), silentMax)
	s.until = now.Add(s.wait)
	return s
}

// overlayProbeTimeout is how long a computer on Tailscale or WireGuard gets to answer: over a phone
// network the first contact may go through a relay on another continent.
const overlayProbeTimeout = 8 * time.Second

// groupByHost makes one entry per computer from the answers to probing ips (found[i] answered for
// ips[i]): every address that reached it, one on a direct path first, then SnowRemote's own node
// (found last in ips) before the system Tailscale app's.
func groupByHost(ips []string, found []*protocol.HostInfo, port int, path func(ip string) (string, string)) []DiscoveredHost {
	type entry struct {
		info  protocol.HostInfo
		addrs []string
	}
	var order []string
	byID := map[string]*entry{}
	for i := len(ips) - 1; i >= 0; i-- {
		info := found[i]
		if info == nil || info.HostID == "" {
			continue
		}
		e := byID[info.HostID]
		if e == nil {
			e = &entry{info: *info}
			byID[info.HostID] = e
			order = append(order, info.HostID)
		}
		ep := net.JoinHostPort(ips[i], strconv.Itoa(port))
		if p, _ := path(ips[i]); p == "direct" {
			e.addrs = append([]string{ep}, e.addrs...)
		} else {
			e.addrs = append(e.addrs, ep)
		}
	}
	out := make([]DiscoveredHost, 0, len(order))
	for _, id := range order {
		e := byID[id]
		out = append(out, DiscoveredHost{Host: e.info, Endpoint: e.addrs[0], Others: e.addrs[1:], Source: "tailscale"})
	}
	return out
}

// ProbeHTTPInfo queries GET http://<endpoint>/api/v1/info to verify a host.
func ProbeHTTPInfo(ctx context.Context, endpoint string) (protocol.HostInfo, error) {
	return probeHTTPInfo(ctx, endpoint, 900*time.Millisecond)
}

func probeHTTPInfo(ctx context.Context, endpoint string, timeout time.Duration) (protocol.HostInfo, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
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
// last), as the way SnowRemote itself runs.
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

var (
	tailscaleBinOnce sync.Once
	tailscaleBinPath string
)

func tailscalePeerIPs() []string {
	if ips, ok := tailnet.SystemOnlinePeerIPs(); ok {
		return ips
	}
	tailscaleBinOnce.Do(func() {
		for _, b := range []string{
			"tailscale",
			"/usr/local/bin/tailscale",
			"/opt/homebrew/bin/tailscale",
			"/Applications/Tailscale.app/Contents/MacOS/Tailscale",
		} {
			if p, err := exec.LookPath(b); err == nil {
				tailscaleBinPath = p
				return
			}
		}
	})
	if tailscaleBinPath == "" {
		return nil
	}
	raw, err := quietexec.Command(tailscaleBinPath, "status", "--json").Output()
	if err != nil || len(raw) == 0 {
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

// SetGroup replaces the coordinator's candidates without disturbing LAN and VPN paths, and
// triggers a verified local LAN probe when any online group host advertises private LANAddrs.
func (s *Scanner) SetGroup(state devicegroup.State) {
	s.mu.Lock()
	for id, srcs := range s.bySource {
		delete(srcs, "group")
		if len(srcs) == 0 {
			delete(s.bySource, id)
			delete(s.hosts, id)
		}
	}
	hasLAN := false
	s.groupDevices = append(s.groupDevices[:0], state.Devices...)
	s.groupDevices = append(s.groupDevices, state.Relays...)
	for _, d := range s.groupDevices {
		if d.Self || !d.Host || !d.Online {
			continue
		}
		if len(d.LANAddrs) > 0 {
			hasLAN = true
		}
		s.upsert(DiscoveredHost{Host: protocol.HostInfo{HostID: d.ID, Hostname: d.Name, OS: d.Platform, HasGUI: d.GUI}, Endpoint: devicegroup.Endpoint(d.ID), Source: "group"})
	}
	if s.groupKick == nil {
		s.groupKick = make(chan struct{}, 1)
	}
	kick := s.groupKick
	s.mu.Unlock()
	if hasLAN {
		select {
		case kick <- struct{}{}:
		default:
		}
	}
	s.notify()
}
