package wgnet

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

// States of the network.
const (
	StateOff      = "off"
	StateStarting = "starting"
	StateRunning  = "running"
	StateError    = "error"
)

// Peer is one of the configuration's peers, as it is now.
type Peer struct {
	Name       string   `json:"name"`
	PublicKey  string   `json:"publicKey"`
	AllowedIPs []string `json:"allowedIPs"`
	Endpoint   string   `json:"endpoint,omitempty"`
	// Online: a handshake in the last three minutes.
	Online        bool  `json:"online"`
	LastHandshake int64 `json:"lastHandshake,omitempty"` // unix seconds
	RxBytes       int64 `json:"rxBytes,omitempty"`
	TxBytes       int64 `json:"txBytes,omitempty"`
}

// Status is the network as it is now.
type Status struct {
	State     string   `json:"state"`
	Error     string   `json:"error,omitempty"`
	Addresses []string `json:"addresses,omitempty"`
	PublicKey string   `json:"publicKey,omitempty"` // this device's
	Peers     []Peer   `json:"peers,omitempty"`
}

type serving struct {
	http.Handler
}

type node struct {
	mu       sync.Mutex
	cfg      *Config
	dev      *device.Device
	net      *netstack.Net
	status   Status
	serves   map[int]*serving
	servers  map[int]*http.Server // one listener per port for the life of this network
	watch    map[int]func(Status)
	watchID  int
	stopPoll chan struct{}
	// conns made to this device through the network, by remote address: who made them (Owner).
	inbound map[string]string
}

var n = &node{serves: map[int]*serving{}, watch: map[int]func(Status){}, inbound: map[string]string{}, status: Status{State: StateOff}}

// Start joins the network the configuration describes, leaving the one before.
func Start(text string) error {
	cfg, err := Parse(text)
	if err != nil {
		n.setStatus(Status{State: StateError, Error: err.Error()})
		return err
	}
	Stop()
	n.setStatus(Status{State: StateStarting})

	addrs := make([]netip.Addr, 0, len(cfg.Addresses))
	for _, p := range cfg.Addresses {
		addrs = append(addrs, p.Addr())
	}
	mtu := cfg.MTU
	if mtu <= 0 {
		mtu = 1420
	}
	tun, tnet, err := netstack.CreateNetTUN(addrs, nil, mtu)
	if err != nil {
		n.fail(fmt.Errorf("网络栈：%w", err))
		return err
	}
	level := device.LogLevelError
	if os.Getenv("ANYREMOTE_WG_DEBUG") != "" {
		level = device.LogLevelVerbose
	}
	dev := device.NewDevice(tun, conn.NewDefaultBind(), device.NewLogger(level, "[wgnet] "))
	uapi, err := uapiConfig(cfg)
	if err != nil {
		dev.Close()
		n.fail(err)
		return err
	}
	if err := dev.IpcSet(uapi); err != nil {
		dev.Close()
		n.fail(fmt.Errorf("配置 WireGuard：%w", err))
		return err
	}
	if err := dev.Up(); err != nil {
		dev.Close()
		n.fail(fmt.Errorf("启动 WireGuard：%w", err))
		return err
	}

	n.mu.Lock()
	n.cfg, n.dev, n.net = cfg, dev, tnet
	n.servers = make(map[int]*http.Server)
	for port := range n.serves {
		n.listenLocked(port)
	}
	stop := make(chan struct{})
	n.stopPoll = stop
	n.mu.Unlock()
	log.Printf("[wgnet] up at %v with %d peers", addrs, len(cfg.Peers))
	n.refresh()
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				n.refresh()
			}
		}
	}()
	return nil
}

// Stop leaves the network.
func Stop() {
	n.mu.Lock()
	dev := n.dev
	if n.stopPoll != nil {
		close(n.stopPoll)
		n.stopPoll = nil
	}
	servers := n.servers
	n.servers = nil
	n.cfg, n.dev, n.net = nil, nil, nil
	n.inbound = map[string]string{}
	n.mu.Unlock()
	// Server.Close waits for Accept and closes idle tracked connections.
	// Both paths take n.mu, so close only after detaching the network.
	for _, srv := range servers {
		_ = srv.Close()
	}
	if dev != nil {
		dev.Close()
		n.setStatus(Status{State: StateOff})
	}
}

func (n *node) fail(err error) {
	log.Printf("[wgnet] %v", err)
	n.setStatus(Status{State: StateError, Error: err.Error()})
}

// uapiConfig is the configuration in wireguard-go's own form, endpoints resolved.
func uapiConfig(c *Config) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "private_key=%s\n", hexKey(c.PrivateKey))
	if c.ListenPort > 0 {
		fmt.Fprintf(&b, "listen_port=%d\n", c.ListenPort)
	}
	b.WriteString("replace_peers=true\n")
	for _, p := range c.Peers {
		fmt.Fprintf(&b, "public_key=%s\n", hexKey(p.PublicKey))
		if p.HasPSK {
			fmt.Fprintf(&b, "preshared_key=%s\n", hexKey(p.PresharedKey))
		}
		if p.Endpoint != "" {
			ua, err := net.ResolveUDPAddr("udp", p.Endpoint)
			if err != nil {
				return "", fmt.Errorf("找不到 %s 的地址 %s：%w", p.label(), p.Endpoint, err)
			}
			// UDPAddr.String renders mapped IPv4 as IPv4. Passing an IPv6
			// mapped address to wireguard-go selects its IPv6-only socket.
			fmt.Fprintf(&b, "endpoint=%s\n", ua.String())
		}
		if p.Keepalive > 0 {
			fmt.Fprintf(&b, "persistent_keepalive_interval=%d\n", p.Keepalive)
		}
		b.WriteString("replace_allowed_ips=true\n")
		for _, a := range p.AllowedIPs {
			fmt.Fprintf(&b, "allowed_ip=%s\n", a.String())
		}
	}
	return b.String(), nil
}

// refresh reads the peers' handshakes from the device.
func (n *node) refresh() {
	n.mu.Lock()
	dev, cfg := n.dev, n.cfg
	n.mu.Unlock()
	if dev == nil || cfg == nil {
		return
	}
	text, err := dev.IpcGet()
	if err != nil {
		return
	}
	type stats struct {
		hs       int64
		rx, tx   int64
		endpoint string
	}
	byKey := map[string]*stats{}
	var cur *stats
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}
		switch k {
		case "public_key":
			cur = &stats{}
			byKey[v] = cur
		case "last_handshake_time_sec":
			if cur != nil {
				cur.hs, _ = strconv.ParseInt(v, 10, 64)
			}
		case "rx_bytes":
			if cur != nil {
				cur.rx, _ = strconv.ParseInt(v, 10, 64)
			}
		case "tx_bytes":
			if cur != nil {
				cur.tx, _ = strconv.ParseInt(v, 10, 64)
			}
		case "endpoint":
			if cur != nil {
				cur.endpoint = v
			}
		}
	}
	st := Status{State: StateRunning, PublicKey: KeyString(publicKey(cfg.PrivateKey))}
	for _, a := range cfg.Addresses {
		st.Addresses = append(st.Addresses, a.Addr().String())
	}
	now := time.Now().Unix()
	for _, p := range cfg.Peers {
		peer := Peer{Name: p.label(), PublicKey: KeyString(p.PublicKey), Endpoint: p.Endpoint}
		for _, a := range p.AllowedIPs {
			peer.AllowedIPs = append(peer.AllowedIPs, a.String())
		}
		if s := byKey[hexKey(p.PublicKey)]; s != nil {
			peer.LastHandshake, peer.RxBytes, peer.TxBytes = s.hs, s.rx, s.tx
			peer.Online = s.hs > 0 && now-s.hs < 180
			if s.endpoint != "" {
				peer.Endpoint = s.endpoint
			}
		}
		st.Peers = append(st.Peers, peer)
	}
	n.setStatus(st)
}

func (n *node) setStatus(st Status) {
	n.mu.Lock()
	n.status = st
	fns := make([]func(Status), 0, len(n.watch))
	for _, f := range n.watch {
		fns = append(fns, f)
	}
	n.mu.Unlock()
	for _, f := range fns {
		f(st)
	}
}

// Current is the network as it is now.
func Current() Status {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.status
}

// Running reports whether the network is up.
func Running() bool { return Current().State == StateRunning }

// Watch calls fn with the status now and on every change, until the returned func is called.
func Watch(fn func(Status)) func() {
	n.mu.Lock()
	n.watchID++
	id := n.watchID
	n.watch[id] = fn
	st := n.status
	n.mu.Unlock()
	fn(st)
	return func() {
		n.mu.Lock()
		delete(n.watch, id)
		n.mu.Unlock()
	}
}

// peerFor is the peer whose allowed IPs hold ip.
func (n *node) peerFor(ip netip.Addr) (PeerConfig, bool) {
	if n.cfg == nil {
		return PeerConfig{}, false
	}
	best, bits, found := PeerConfig{}, -1, false
	for _, p := range n.cfg.Peers {
		for _, a := range p.AllowedIPs {
			if a.Contains(ip) && a.Bits() > bits {
				best, bits, found = p, a.Bits(), true
			}
		}
	}
	return best, found
}

func hostIP(addr string) (netip.Addr, bool) {
	host := addr
	if h, _, err := net.SplitHostPort(addr); err == nil {
		host = h
	}
	ip, err := netip.ParseAddr(strings.Trim(host, "[]"))
	return ip.Unmap(), err == nil
}

// Usable reports whether addr (host:port) is reached through the network: it runs and a peer's
// allowed IPs hold the host.
func Usable(addr string) bool {
	ip, ok := hostIP(addr)
	if !ok {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.net == nil {
		return false
	}
	_, found := n.peerFor(ip)
	return found
}

// Dial connects to addr through the network.
func Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	n.mu.Lock()
	tnet := n.net
	n.mu.Unlock()
	if tnet == nil {
		return nil, fmt.Errorf("WireGuard 没有开")
	}
	ap, err := netip.ParseAddrPort(addr)
	if err != nil {
		return nil, err
	}
	return tnet.DialContextTCPAddrPort(ctx, ap)
}

// PeerHosts is the address of every peer that is one host (a /32 or /128 allowed IP) and can be
// reached now: it has an endpoint to send to, or shook hands lately. Where computers may be, to
// look for; a phone that is away (no endpoint, no handshake) isn't asked every few seconds.
func PeerHosts() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.cfg == nil {
		return nil
	}
	online := map[string]bool{}
	for _, p := range n.status.Peers {
		online[p.PublicKey] = p.Online
	}
	var out []string
	for _, p := range n.cfg.Peers {
		if p.Endpoint == "" && !online[KeyString(p.PublicKey)] {
			continue
		}
		for _, a := range p.AllowedIPs {
			if a.IsSingleIP() {
				out = append(out, a.Addr().String())
			}
		}
	}
	return out
}

// Owner is the peer that made a connection to this device through the network, by the
// connection's remote address: ok only for connections that came in that way, which only that
// peer, holding its key, can have made.
func Owner(remoteAddr string) (name string, ok bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	name, ok = n.inbound[remoteAddr]
	return name, ok
}

// Serve serves h on port of this device's network addresses, while the network runs, until
// the returned func is called.
func Serve(port int, h http.Handler) func() {
	sv := &serving{Handler: h}
	n.mu.Lock()
	n.serves[port] = sv
	if n.net != nil && n.servers[port] == nil {
		n.listenLocked(port)
	}
	n.mu.Unlock()
	return func() {
		n.mu.Lock()
		if n.serves[port] == sv {
			delete(n.serves, port)
		}
		n.mu.Unlock()
	}
}

// The userspace stack can reject a rebind while old connections are in
// TIME_WAIT. Switch the handler on the existing listener instead.
func (n *node) listenLocked(port int) {
	ln, err := n.net.ListenTCP(&net.TCPAddr{Port: port})
	if err != nil {
		log.Printf("[wgnet] listen :%d: %v", port, err)
		return
	}
	network := n.net
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.mu.Lock()
		sv := n.serves[port]
		active := network == n.net && sv != nil
		n.mu.Unlock()
		if !active {
			w.Header().Set("Connection", "close")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		sv.ServeHTTP(w, r)
	})
	hs := &http.Server{Handler: handler, ReadHeaderTimeout: 15 * time.Second}
	n.servers[port] = hs
	go func() { _ = hs.Serve(&trackedListener{Listener: ln, network: network}) }()
}

// trackedListener notes who each connection came from, for Owner, while it is open.
type trackedListener struct {
	net.Listener
	network *netstack.Net
}

func (l *trackedListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	ra := c.RemoteAddr().String()
	ip, _ := hostIP(ra)
	n.mu.Lock()
	if n.net != l.network {
		n.mu.Unlock()
		_ = c.Close()
		return nil, net.ErrClosed
	}
	p, found := n.peerFor(ip)
	if found {
		n.inbound[ra] = p.label()
	}
	n.mu.Unlock()
	if !found {
		// Not one of the configuration's peers (WireGuard would not have let it in): refuse.
		_ = c.Close()
		return l.Accept()
	}
	return &trackedConn{Conn: c, ra: ra, network: l.network}, nil
}

type trackedConn struct {
	net.Conn
	ra      string
	network *netstack.Net
	once    sync.Once
}

func (c *trackedConn) Close() error {
	c.once.Do(func() {
		n.mu.Lock()
		if n.net == c.network {
			delete(n.inbound, c.ra)
		}
		n.mu.Unlock()
	})
	return c.Conn.Close()
}
