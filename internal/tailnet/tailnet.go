// Package tailnet runs a Tailscale node inside this process (tailscale.com/tsnet), so a device can
// reach its computers over the person's own tailnet without the Tailscale app or a VPN permission.
//
// There is one node per process. The computer side serves its HTTP handler on it (Serve); the
// connecting side dials through it (Dial), which picks the node only for tailnet addresses
// (100.64.0.0/10, fd7a:115c:a1e0::/48, *.ts.net) and otherwise dials as usual.
package tailnet

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"tailscale.com/client/local"
	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/envknob"
	"tailscale.com/ipn"
	"tailscale.com/ipn/ipnlocal"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/ipn/store"
	"tailscale.com/tailcfg"
	"tailscale.com/tsnet"

	"anyremote/internal/wgnet"
)

// Config says how to run the node.
type Config struct {
	// Dir keeps the node's keys and login between runs.
	Dir string
	// Hostname is the name the node gets in the tailnet.
	Hostname string
	// ControlURL is a self-hosted control server (Headscale); "" is Tailscale's own.
	ControlURL string
	// Port is the preferred UDP port for WireGuard / magicsock NAT hole-punching; 0 picks a
	// deterministic per-Dir port so router UPnP mappings and peer-cached endpoints survive restarts.
	Port uint16
}

// State is where the node stands.
type State string

const (
	StateOff        State = "off"         // not running
	StateStarting   State = "starting"    // running, not yet in touch with the control server
	StateNeedsLogin State = "needs_login" // waiting for the person to sign in at AuthURL
	StateRunning    State = "running"     // signed in and on the tailnet
	StateError      State = "error"
)

// Peer is another node on the tailnet.
type Peer struct {
	NodeID  string   `json:"nodeID,omitempty"`
	Name    string   `json:"name"`
	DNSName string   `json:"dnsName,omitempty"`
	OS      string   `json:"os,omitempty"`
	IPs     []string `json:"ips"`
	Online  bool     `json:"online"`
	// Path is how traffic to it goes right now: "direct" (straight to the other device), "derp"
	// (through a Tailscale relay server), or "" when nothing has gone to it yet.
	Path     string `json:"path,omitempty"`
	PathAddr string `json:"pathAddr,omitempty"` // the address (direct) or relay region (derp)
}

// Status is a snapshot of the node.
type Status struct {
	State      State    `json:"state"`
	ControlURL string   `json:"controlURL,omitempty"`
	AuthURL    string   `json:"authURL,omitempty"`
	Name       string   `json:"name,omitempty"`
	DNSName    string   `json:"dnsName,omitempty"`
	IPs        []string `json:"ips,omitempty"`
	Tailnet    string   `json:"tailnet,omitempty"`
	Login      string   `json:"login,omitempty"` // the Tailscale account signed in, e.g. someone@github
	// DisplayName and Picture (an address) are the account's own, as its control server has them.
	DisplayName string `json:"displayName,omitempty"`
	Picture     string `json:"picture,omitempty"`
	Peers       []Peer `json:"peers,omitempty"`
	Error       string `json:"error,omitempty"`

	dir string // whose node said this (Config.Dir)
}

// NodeName is the control server's machine name, including any rename or
// conflict suffix. The local hostname is only a fallback without a DNS name.
func (s Status) NodeName() string {
	if s.State != StateRunning {
		return ""
	}
	if label, _, _ := strings.Cut(s.DNSName, "."); label != "" {
		return label
	}
	return s.Name
}

type node struct {
	mu       sync.Mutex
	cfg      Config
	srv      *tsnet.Server
	cancel   context.CancelFunc
	status   Status
	serves   map[int]*serving
	watchers map[int]func(Status)
	nextID   int
}

type serving struct {
	h   http.Handler
	srv *http.Server
	ln  net.Listener
}

var n = &node{status: Status{State: StateOff}, serves: map[int]*serving{}, watchers: map[int]func(Status){}}

// startMu lets one Start (or Stop) run at a time: two at once would each start a node, each with
// its own sign-in.
var startMu sync.Mutex

// Start runs the node with cfg, or restarts it when cfg differs from the running one.
func Start(cfg Config) error {
	startMu.Lock()
	defer startMu.Unlock()
	cfg.ControlURL = strings.TrimRight(strings.TrimSpace(cfg.ControlURL), "/")
	if cfg.Dir == "" {
		return errors.New("tailnet: no state directory")
	}
	n.mu.Lock()
	if n.srv != nil && n.cfg == cfg {
		n.mu.Unlock()
		return nil
	}
	n.mu.Unlock()
	stop()
	n.mu.Lock()
	n.cfg = cfg // before it can fail: Logout forgets this node's keys, never those of the one before
	n.mu.Unlock()

	if err := os.MkdirAll(cfg.Dir, 0o700); err != nil {
		return err
	}
	// The node's own logs stay here: nothing goes to Tailscale's log servers.
	envknob.SetNoLogsNoSupport()
	// Where Tailscale keeps its log state: its own guesses know no place on Android (it panics
	// there), so name the node's directory.
	if d := os.Getenv("TS_LOGS_DIR"); d == "" || !isDir(d) { // gone with an account that was removed
		os.Setenv("TS_LOGS_DIR", cfg.Dir)
	}
	udpPort := cfg.Port
	if udpPort == 0 {
		udpPort = pickUDPPort(cfg.Dir)
	}
	srv := &tsnet.Server{
		Dir:        cfg.Dir,
		Hostname:   cfg.Hostname,
		ControlURL: cfg.ControlURL,
		Port:       udpPort,
		Logf:       func(string, ...any) {},
		UserLogf:   func(format string, a ...any) { log.Printf("[tailnet] "+format, a...) },
	}
	if err := srv.Start(); err != nil {
		n.set(Status{State: StateError, ControlURL: cfg.ControlURL, Error: err.Error()})
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	n.mu.Lock()
	n.cfg, n.srv, n.cancel = cfg, srv, cancel
	for port, sv := range n.serves {
		n.listenLocked(port, sv)
	}
	n.mu.Unlock()
	n.set(Status{State: StateStarting, ControlURL: cfg.ControlURL})
	go n.watch(ctx, srv)
	go keepNetmap(ctx, cfg.Dir)
	return nil
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func renameRunning(dir, hostname string) error {
	startMu.Lock()
	defer startMu.Unlock()
	n.mu.Lock()
	srv, cfg := n.srv, n.cfg
	n.mu.Unlock()
	if srv == nil || cfg.Dir != dir || cfg.Hostname == hostname {
		return nil
	}
	lc, err := srv.LocalClient()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var prefs ipn.MaskedPrefs
	prefs.Hostname, prefs.HostnameSet = hostname, true
	if _, err := lc.EditPrefs(ctx, &prefs); err != nil {
		return err
	}
	n.mu.Lock()
	n.cfg.Hostname = hostname
	n.mu.Unlock()
	return nil
}

// Stop shuts the node down; it keeps its login for the next Start.
func Stop() {
	startMu.Lock()
	defer startMu.Unlock()
	stop()
}

func stop() {
	n.mu.Lock()
	srv, cancel := n.srv, n.cancel
	n.srv, n.cancel = nil, nil
	for _, sv := range n.serves {
		if sv.srv != nil {
			_ = sv.srv.Close()
		}
		sv.srv, sv.ln = nil, nil
	}
	n.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if srv != nil {
		_ = srv.Close()
	}
	n.set(Status{State: StateOff})
}

// Logout expires the login but keeps this installation's machine identity.
func Logout() error { return logoutDir("") }

func logoutDir(dir string) error {
	startMu.Lock()
	defer startMu.Unlock()
	n.mu.Lock()
	srv, active := n.srv, n.cfg.Dir
	n.mu.Unlock()
	if dir == "" {
		dir = active
	}
	if dir == "" {
		return nil
	}
	var err error
	if active == dir {
		if srv != nil {
			var lc *local.Client
			if lc, err = srv.LocalClient(); err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				err = lc.Logout(ctx)
				cancel()
			}
		}
		stop()
	}
	// Even if the node was off or the control server unreachable, never
	// leave a usable login behind. No credential is copied to another store.
	if e := clearLogin(dir); e != nil {
		return errors.Join(err, e, os.RemoveAll(dir))
	}
	return err
}

func clearLogin(dir string) error {
	if !isDir(dir) {
		return nil
	}
	state, err := store.NewFileStore(func(string, ...any) {}, filepath.Join(dir, "tailscaled.state"))
	if err != nil {
		return err
	}
	export, ok := state.(store.ExportableStore)
	if !ok {
		return errors.New("tailnet: cannot enumerate saved profiles")
	}
	// All holds the store mutex, so finish iterating before writing.
	var remove []ipn.StateKey
	for k := range export.All() {
		if k != ipn.MachineKeyStateKey && k != ipn.MachineKeySetStateKey {
			remove = append(remove, k)
		}
	}
	for _, k := range remove {
		if err := state.WriteState(k, nil); err != nil {
			return err
		}
	}
	return os.RemoveAll(filepath.Join(dir, ipnlocal.ProfileDataDir))
}

// Current is the node's latest status.
func Current() Status {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.status
}

// Running reports whether the node is signed in and on the tailnet.
func Running() bool { return Current().State == StateRunning }

// WaitRunning waits until the node is on the tailnet, as when the app comes back to the front and
// the node finds its way back; false at once when it is off, needs a login or failed, and when ctx
// ends first.
func WaitRunning(ctx context.Context) bool {
	ch := make(chan bool, 1)
	stop := Watch(func(st Status) {
		switch st.State {
		case StateRunning:
			select {
			case ch <- true:
			default:
			}
		case StateStarting:
		default:
			select {
			case ch <- false:
			default:
			}
		}
	})
	defer stop()
	select {
	case ok := <-ch:
		return ok
	case <-ctx.Done():
		return false
	}
}

// Watch calls f with every change of status (and once now); the returned func stops it.
func Watch(f func(Status)) func() {
	n.mu.Lock()
	id := n.nextID
	n.nextID++
	n.watchers[id] = f
	st := n.status
	n.mu.Unlock()
	f(st)
	return func() {
		n.mu.Lock()
		delete(n.watchers, id)
		n.mu.Unlock()
	}
}

func (n *node) set(st Status) {
	n.mu.Lock()
	same := statusEqual(n.status, st)
	n.status = st
	ws := make([]func(Status), 0, len(n.watchers))
	for _, f := range n.watchers {
		ws = append(ws, f)
	}
	n.mu.Unlock()
	if same {
		return
	}
	for _, f := range ws {
		f(st)
	}
}

func statusEqual(a, b Status) bool {
	return fmt.Sprintf("%+v", a) == fmt.Sprintf("%+v", b)
}

// watch keeps the status current: often while signing in, now and then once on the tailnet.
func (n *node) watch(ctx context.Context, srv *tsnet.Server) {
	lc, err := srv.LocalClient()
	if err != nil {
		n.set(Status{State: StateError, Error: err.Error()})
		return
	}
	for {
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		st, err := lc.Status(cctx)
		cancel()
		if ctx.Err() != nil {
			return
		}
		wait := 100 * time.Millisecond // while starting: notice Running right away
		if err == nil {
			s := convert(st)
			n.mu.Lock()
			s.ControlURL, s.dir = n.cfg.ControlURL, n.cfg.Dir
			n.mu.Unlock()
			n.set(s)
			switch s.State {
			case StateRunning:
				wait = 10 * time.Second
				// While any active peer is still relayed over DERP, poll faster so magicsock's
				// upgrade to a direct UDP hole-punch is reflected promptly in route selection & UI.
				for _, p := range s.Peers {
					if p.Path == "derp" {
						wait = 1500 * time.Millisecond
						break
					}
				}
			case StateNeedsLogin:
				wait = 300 * time.Millisecond
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func convert(st *ipnstate.Status) Status {
	s := Status{AuthURL: st.AuthURL}
	switch st.BackendState {
	case "Running":
		s.State = StateRunning
	case "NeedsLogin", "NeedsMachineAuth":
		s.State = StateNeedsLogin
	default:
		s.State = StateStarting
	}
	if s.State != StateNeedsLogin {
		s.AuthURL = ""
	}
	for _, ip := range st.TailscaleIPs {
		s.IPs = append(s.IPs, ip.String())
	}
	if st.Self != nil {
		s.Name = st.Self.HostName
		s.DNSName = strings.TrimSuffix(st.Self.DNSName, ".")
	}
	if st.CurrentTailnet != nil {
		s.Tailnet = st.CurrentTailnet.Name
	}
	if st.Self != nil && st.User != nil {
		if u, ok := st.User[st.Self.UserID]; ok {
			s.Login, s.DisplayName, s.Picture = u.LoginName, u.DisplayName, u.ProfilePicURL
		}
	}
	for _, p := range st.Peer {
		if len(p.TailscaleIPs) == 0 {
			continue // nothing to reach it at; and its "ips" would be null, which the iPhone app can't read
		}
		pe := Peer{NodeID: string(p.ID), Name: p.HostName, DNSName: strings.TrimSuffix(p.DNSName, "."), OS: p.OS, Online: p.Online}
		for _, ip := range p.TailscaleIPs {
			pe.IPs = append(pe.IPs, ip.String())
		}
		switch {
		case p.CurAddr != "":
			pe.Path, pe.PathAddr = "direct", p.CurAddr
		case p.Relay != "" && p.Active:
			pe.Path, pe.PathAddr = "derp", p.Relay
		}
		s.Peers = append(s.Peers, pe)
	}
	// Keep both generations of built-in nodes first during upgrades.
	sort.Slice(s.Peers, func(i, j int) bool {
		ai, aj := builtInName(s.Peers[i].Name), builtInName(s.Peers[j].Name)
		if ai != aj {
			return ai
		}
		return s.Peers[i].Name < s.Peers[j].Name
	})
	if len(st.Health) > 0 && s.State != StateRunning {
		s.Error = strings.Join(st.Health, "; ")
	}
	return s
}

// PeerPath says how traffic to the tailnet address ip goes right now ("direct", "derp" or "").
func PeerPath(ip string) (path, addr string) {
	for _, p := range Current().Peers {
		for _, a := range p.IPs {
			if a == ip {
				return p.Path, p.PathAddr
			}
		}
	}
	return "", ""
}

// OnlinePeerIPs lists one IPv4 tailnet address of each online peer.
func OnlinePeerIPs() []string {
	st := Current()
	if st.State != StateRunning {
		return nil
	}
	var out []string
	for _, p := range st.Peers {
		if !p.Online {
			continue
		}
		for _, ip := range p.IPs {
			if strings.Contains(ip, ".") {
				out = append(out, ip)
				break
			}
		}
	}
	return out
}

// SystemOnlinePeerIPs lists one IPv4 tailnet address of each online peer known to the machine's
// own Tailscale daemon via its LocalAPI socket (no subprocess fork).
func SystemOnlinePeerIPs() ([]string, bool) {
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		return nil, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()
	st, err := systemClient.Status(ctx)
	if err != nil || st == nil {
		return nil, false
	}
	if st.BackendState != "Running" {
		return nil, true
	}
	var out []string
	for _, p := range st.Peer {
		if !p.Online {
			continue
		}
		for _, ip := range p.TailscaleIPs {
			s := ip.String()
			if strings.Contains(s, ".") {
				out = append(out, s)
				break
			}
		}
	}
	return out, true
}

// Serve serves h on the node at port whenever it runs; the returned func stops that.
func Serve(port int, h http.Handler) func() {
	sv := &serving{h: h}
	n.mu.Lock()
	if old := n.serves[port]; old != nil && old.srv != nil {
		_ = old.srv.Close()
	}
	n.serves[port] = sv
	if n.srv != nil {
		n.listenLocked(port, sv)
	}
	n.mu.Unlock()
	return func() {
		n.mu.Lock()
		if n.serves[port] == sv {
			delete(n.serves, port)
		}
		if sv.srv != nil {
			_ = sv.srv.Close()
		}
		n.mu.Unlock()
	}
}

func (n *node) listenLocked(port int, sv *serving) {
	ln, err := n.srv.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		log.Printf("[tailnet] listen :%d: %v", port, err)
		return
	}
	hs := &http.Server{Handler: sv.h, ReadHeaderTimeout: 15 * time.Second}
	sv.srv, sv.ln = hs, ln
	go func() { _ = hs.Serve(ln) }()
}

var (
	cgnat  = netip.MustParsePrefix("100.64.0.0/10")
	ula6   = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
	dialer = &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 15 * time.Second}
)

// IsTailnetHost reports whether host (no port) is a tailnet address or MagicDNS name.
func IsTailnetHost(host string) bool {
	host = strings.Trim(host, "[]")
	if ip, err := netip.ParseAddr(host); err == nil {
		return cgnat.Contains(ip) || ula6.Contains(ip)
	}
	return strings.HasSuffix(strings.TrimSuffix(host, "."), ".ts.net")
}

// Usable reports whether Dial would send addr (host:port) through the node.
func Usable(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	return IsTailnetHost(host) && Running()
}

// Dial connects to addr: through the node when it runs and addr is on the tailnet (falling back to
// the system's own network, which may have the Tailscale app), otherwise as usual. viaNode reports
// which way the connection went.
func Dial(ctx context.Context, network, addr string) (conn net.Conn, viaNode bool, err error) {
	// The user's own WireGuard network (internal/wgnet), when the address is one of its peers'.
	if wgnet.Usable(addr) {
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		c, err := wgnet.Dial(cctx, network, addr)
		cancel()
		if err == nil {
			return c, true, nil
		}
		log.Printf("[tailnet] dial %s through WireGuard: %v; trying the system network", addr, err)
	}
	if Usable(addr) {
		waitResumed(ctx) // back from the background: not before the node has new sockets
		n.mu.Lock()
		srv := n.srv
		n.mu.Unlock()
		if srv != nil {
			// Over a phone network the first packets may go through a relay far away.
			cctx, cancel := context.WithTimeout(ctx, 12*time.Second)
			findPath(cctx, srv, addr)
			c, err := srv.Dial(cctx, network, addr)
			cancel()
			if err == nil {
				return c, true, nil
			}
			log.Printf("[tailnet] dial %s through the node: %v; trying the system network", addr, err)
		}
	}
	c, err := dialer.DialContext(ctx, network, addr)
	return c, false, err
}

// pathWait is how long findPath waits for the peer: once the relay is connected, it answers there
// too, so a peer that is online takes less.
const pathWait = time.Second

// findPath waits until the peer at addr answers a path-finding ping, unless it is already reached
// directly. A connection's first packet is the WireGuard handshake; sent before there is a path it
// goes to a relay that may not be connected yet, and once lost it is sent again only after 5
// seconds. Whatever comes of it, the caller dials.
func findPath(ctx context.Context, srv *tsnet.Server, addr string) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return
	}
	if path, _ := PeerPath(ip.String()); path == "direct" {
		return
	}
	lc, err := srv.LocalClient()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, pathWait)
	defer cancel()
	_, _ = lc.Ping(ctx, ip, tailcfg.PingDisco)
}

// DialContext is Dial without saying which way it went, for http.Transport and the like.
func DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	c, _, err := Dial(ctx, network, addr)
	return c, err
}

// HTTPClient makes plain HTTP requests that reach tailnet addresses through the node when it runs.
var HTTPClient = &http.Client{Transport: &http.Transport{
	DialContext:         DialContext,
	MaxIdleConnsPerHost: 2,
	IdleConnTimeout:     30 * time.Second,
}}

// namePrefix starts the names of the nodes SnowRemote runs.
const namePrefix = "snowremote-"

func builtInName(name string) bool {
	return strings.HasPrefix(name, namePrefix) || strings.HasPrefix(name, "anyremote-")
}

// DeviceTag distinguishes same-named devices without publishing their full ID.
// It is a display hint only. Never use a hostname to authorize a peer.
func DeviceTag(deviceID string) string {
	if deviceID == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("snowremote-tailnet:" + deviceID))
	return hex.EncodeToString(sum[:5])
}

var notHostname = regexp.MustCompile(`[^a-z0-9-]+`)

// HostnameTag reads only our generated suffix, never a DNS conflict suffix.
func HostnameTag(host string) string {
	if !strings.HasPrefix(host, namePrefix) {
		return ""
	}
	i := strings.LastIndexByte(host, '-')
	if i <= len(namePrefix) || len(host)-i-1 != 10 {
		return ""
	}
	tag := host[i+1:]
	if _, err := hex.DecodeString(tag); err != nil {
		return ""
	}
	return tag
}

// Hostname keeps the readable label separate from the stable device tag.
// A rename does not change the state directory or the Tailscale machine key.
func Hostname(name, deviceID string) string {
	name = strings.TrimSuffix(strings.TrimSuffix(name, "."), ".local")
	h := strings.Trim(notHostname.ReplaceAllString(strings.ToLower(strings.ReplaceAll(name, "'", "")), "-"), "-")
	if h == "" {
		h = "device"
	}
	if len(h) > 40 {
		h = strings.TrimRight(h[:40], "-")
	}
	if tag := DeviceTag(deviceID); tag != "" {
		return namePrefix + h + "-" + tag
	}
	return namePrefix + h
}

// Owned is a device on the tailnet, as Owner finds it.
type Owned struct {
	Login string // the Tailscale account it is on
	Same  bool   // that is this machine's account too
	// BuiltIn: it is named as the Tailscale built into SnowRemote names itself. Anyone can take such a
	// name, so it is never a reason to let a device in.
	BuiltIn bool
}

// Owner says who owns the device at remoteAddr (ip:port) on the tailnet, and whether it is the same
// Tailscale account as this machine's: the person's own device. It asks this process's node, else
// the Tailscale app on this machine when that is on the tailnet. ok is false when neither knows the
// address (not a tailnet address, or no Tailscale running).
func Owner(ctx context.Context, remoteAddr string) (p Owned, ok bool) {
	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	if !IsTailnetHost(host) {
		return Owned{}, false
	}
	n.mu.Lock()
	srv := n.srv
	n.mu.Unlock()
	if srv != nil && Running() {
		if lc, err := srv.LocalClient(); err == nil {
			if p, ok := ownerVia(ctx, lc, remoteAddr); ok {
				return p, true
			}
		}
	}
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		return Owned{}, false
	}
	return ownerVia(ctx, systemClient, remoteAddr)
}

type whoIser interface {
	WhoIs(ctx context.Context, remoteAddr string) (*apitype.WhoIsResponse, error)
	StatusWithoutPeers(ctx context.Context) (*ipnstate.Status, error)
}

func ownerVia(ctx context.Context, lc whoIser, remoteAddr string) (p Owned, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	who, err := lc.WhoIs(ctx, remoteAddr)
	if err != nil || who == nil || who.Node == nil || who.UserProfile == nil {
		return Owned{}, false
	}
	p = Owned{Login: who.UserProfile.LoginName, BuiltIn: builtIn(who.Node)}
	st, err := lc.StatusWithoutPeers(ctx)
	if err != nil || st.Self == nil {
		return p, true
	}
	// A node shared in from another account counts as the sharer's, which is not the person here.
	p.Same = who.Node.User == st.Self.UserID && !who.Node.IsTagged()
	return p, true
}

// builtIn reports whether a node is one SnowRemote runs itself, by the name it gives (Hostname) or has
// on the tailnet. Tailscale vouches for the account, not for this name.
func builtIn(node *tailcfg.Node) bool {
	return builtInName(node.Name) ||
		node.Hostinfo.Valid() && builtInName(node.Hostinfo.Hostname())
}

// systemClient talks to the Tailscale app on this machine (its LocalAPI), as the tailscale CLI does.
var systemClient = &local.Client{}

// Login is the Tailscale account this node is signed in as, "" when it isn't.
func Login() string {
	n.mu.Lock()
	srv := n.srv
	n.mu.Unlock()
	if srv == nil {
		return ""
	}
	lc, err := srv.LocalClient()
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	st, err := lc.StatusWithoutPeers(ctx)
	if err != nil || st.Self == nil || st.User == nil {
		return ""
	}
	if u, ok := st.User[st.Self.UserID]; ok {
		return u.LoginName
	}
	return ""
}

// pickUDPPort chooses a deterministic UDP port in [41642..42649] for dir (avoiding system
// tailscaled's 41641) so router UPnP/NAT-PMP mappings and peer-cached endpoints survive restarts.
// If the preferred port is currently bound by another process, it probes nearby ports or falls back to 0.
func pickUDPPort(dir string) uint16 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(filepath.Clean(dir)))
	base := uint16(41642 + (h.Sum32() % 1000))
	for step := uint16(0); step < 8; step++ {
		cand := base + step
		pc, err := net.ListenPacket("udp", fmt.Sprintf(":%d", cand))
		if err == nil {
			_ = pc.Close()
			return cand
		}
	}
	return 0
}
