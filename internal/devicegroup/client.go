package devicegroup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/protocol"
	"github.com/gorilla/websocket"
)

type State struct {
	// Account routes are for discovery only. Never cache them as group grants.
	Relays  []Device `json:"-"`
	Phase   string   `json:"phase,omitempty"`
	Devices []Device `json:"devices"`
	Message string   `json:"message,omitempty"`
	// Restoring lasts until the first verified migration response, even across outages.
	Restoring bool `json:"-"`
	Connected bool `json:"connected"`
}
type Client struct {
	account       string
	mu            sync.Mutex
	state         State
	store         *auth.Store
	self          Device
	hostPort      int
	lastLAN       []string
	path          string
	lastCached    []byte
	send          chan packet
	wake          chan struct{}
	pendingRemove map[string]bool
	run           sync.Mutex
	// Callbacks are registered before Run. Changed also receives the IDs
	// whose previously cached memberships were revoked.
	Changed func(State, []string)
	Accept  func(*websocket.Conn, string)
}

func New(store *auth.Store, platform string) *Client {
	id := store.Identity()
	c := &Client{store: store, self: Device{ID: id.DeviceID, Name: id.DeviceName, Platform: platform, Key: id.PublicKeyBase64()}, send: make(chan packet, 8), wake: make(chan struct{}, 1), pendingRemove: make(map[string]bool), path: filepath.Join(store.Dir(), "group.json")}
	if b, err := os.ReadFile(c.path); err == nil {
		var list []Device
		if json.Unmarshal(b, &list) == nil && c.validList(list) {
			c.state.Devices = list
			c.lastCached = b
			return c
		}
	}
	// A damaged cache should not permanently suppress the upgrade check.
	// The old session kept this file only while signed in. Its presence is
	// a hint to check, never evidence of membership. Don't send its contents.
	info, err := os.Stat(filepath.Join(store.Dir(), "account_chain.json"))
	c.state.Restoring = err == nil && info.Mode().IsRegular() && info.Size() > 0
	return c
}
func (c *Client) validList(list []Device) bool {
	if len(list) > maxGroupSize {
		return false
	}
	found := false
	seen := make(map[string]bool, len(list))
	for _, d := range list {
		if seen[d.ID] || !d.valid() || d.Self != (d.ID == c.self.ID) {
			return false
		}
		seen[d.ID] = true
		if d.Self && d.Key == c.self.Key {
			found = true
		}
	}
	return len(list) == 0 || found
}
func (c *Client) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.state
	s.Devices = slices.Clone(s.Devices)
	s.Relays = slices.Clone(s.Relays)
	return s
}

// SetAccount changes relay presence independently of the persistent device group.
func (c *Client) SetAccount(id string) {
	if !c.store.RelayAccount(id, "") {
		id = ""
	}
	c.mu.Lock()
	if c.account == id {
		n := len(c.state.Relays)
		c.state.Relays = slices.DeleteFunc(c.state.Relays, func(d Device) bool { return !c.store.IsChainPeer(d.ID, d.Key) })
		changed := len(c.state.Relays) != n
		c.mu.Unlock()
		if changed {
			c.changed(nil)
		}
		return
	}
	c.account = id
	changed := len(c.state.Relays) > 0
	c.state.Relays = nil
	if c.state.Connected {
		c.queue(packet{Op: "account", Value: id})
	}
	select {
	case c.wake <- struct{}{}:
	default:
	}
	c.mu.Unlock()
	if changed {
		c.changed(nil)
	}
}

func (c *Client) accountID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.account
}

// WithRelay adds routes for signed account peers and group hosts. A disconnected watch
// clears all Online flags, so let the relay check presence during recovery.
func (c *Client) WithRelay(routes []string, hostID string) []string {
	if hostID == "" {
		return routes
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, d := range c.state.Devices {
		if d.ID == hostID && !d.Self && d.Host && (d.Online || !c.state.Connected) {
			out := slices.Clone(routes)
			for _, ep := range CleanLANAddrs(d.LANAddrs) {
				if !slices.Contains(out, ep) {
					out = append([]string{ep}, out...)
				}
			}
			if !slices.ContainsFunc(out, func(ep string) bool { return Target(ep) == hostID }) {
				out = append(out, Endpoint(hostID))
			}
			return out
		}
	}
	if c.store.RelayAccount(c.account, hostID) && !slices.ContainsFunc(routes, func(ep string) bool { return Target(ep) == hostID }) {
		return append(slices.Clone(routes), Endpoint(hostID))
	}
	return routes
}

func (c *Client) changed(removed []string) {
	if c.Changed != nil {
		c.Changed(c.State(), removed)
	}
}
func (c *Client) SetHostPort(port int) {
	c.mu.Lock()
	changed := c.hostPort != port
	c.hostPort = port
	if changed && c.state.Connected && c.self.Host {
		c.announceHost()
	}
	c.mu.Unlock()
}
func (c *Client) SetHost(on, gui bool) {
	c.mu.Lock()
	c.self.Host = on
	c.self.GUI = gui
	defer c.mu.Unlock()
	if c.state.Connected {
		c.announceHost()
	}
}
func (c *Client) announceHost() {
	on, gui := c.self.Host, c.self.GUI
	v := ""
	var addrs []string
	if on {
		v = "host"
		if gui {
			v = "gui"
		}
		port := c.hostPort
		if port <= 0 {
			port = protocol.DefaultPort
		}
		addrs = localPrivateLANEndpoints(port)
	}
	c.lastLAN = addrs
	c.queue(packet{Op: "host", Value: v, Addrs: addrs})
}

func localPrivateLANEndpoints(port int) []string {
	if port <= 0 || port > 65535 {
		return nil
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	isVirt := func(name string) bool {
		low := strings.ToLower(strings.TrimSpace(name))
		for _, sub := range []string{"vethernet", "wsl", "hyper-v", "tailscale", "wireguard", "zerotier", "docker", "vmware", "virtualbox", "vboxnet", "vmnet", "clash", "mihomo", "sing", "surge", "loopback"} {
			if strings.Contains(low, sub) {
				return true
			}
		}
		for _, p := range []string{"lo", "utun", "tun", "tap", "wintun", "wg", "zt", "awdl", "llw", "anpi", "anri", "gif", "stf", "p2p", "veth", "virbr", "br-"} {
			if strings.HasPrefix(low, p) {
				return true
			}
		}
		return false
	}
	pStr := strconv.Itoa(port)
	var phys, virt []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		v := isVirt(iface.Name)
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var raw net.IP
			switch x := a.(type) {
			case *net.IPNet:
				raw = x.IP
			case *net.IPAddr:
				raw = x.IP
			}
			ip4 := raw.To4()
			if ip4 == nil || !ip4.IsPrivate() {
				continue
			}
			ep := net.JoinHostPort(ip4.String(), pStr)
			if v {
				virt = append(virt, ep)
			} else {
				phys = append(phys, ep)
			}
		}
	}
	if len(phys) > 0 {
		return CleanLANAddrs(phys)
	}
	return CleanLANAddrs(virt)
}
func (c *Client) queue(p packet) {
	select {
	case c.send <- p:
	default:
		return
	}
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// Remove revokes a previously linked device. New connections use host approval or account trust.
func (c *Client) Remove(value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	c.mu.Lock()
	var removed []string
	hadMember := slices.ContainsFunc(c.state.Devices, func(d Device) bool { return d.ID == value })
	if value == c.self.ID {
		for _, d := range c.state.Devices {
			if !d.Self {
				removed = append(removed, d.ID)
			}
		}
		c.state.Devices = nil
	} else {
		c.state.Devices = slices.DeleteFunc(c.state.Devices, func(d Device) bool {
			if d.ID == value {
				removed = append(removed, d.ID)
				return true
			}
			return false
		})
		if !slices.ContainsFunc(c.state.Devices, func(d Device) bool { return !d.Self }) {
			c.state.Devices = nil
		}
	}
	c.cacheLocked(c.state.Devices)
	if hadMember || c.state.Connected {
		c.pendingRemove[value] = true
		c.queue(packet{Op: "remove", Value: value})
	}
	c.mu.Unlock()
	c.changed(removed)
}

func connect(ctx context.Context, store *auth.Store, d Device, op, target string) (*websocket.Conn, error) {
	u, err := url.Parse(Service())
	if err != nil || u.Host == "" {
		return nil, errors.New("协调服务地址无效")
	}
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else if u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback() {
		u.Scheme = "ws"
	} else {
		return nil, errors.New("协调服务需要 HTTPS")
	}
	u.Path += Path + op
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	// DialContext sets the upgrade deadline, but cancellation alone does not
	// interrupt a blocked HTTP response. Release a losing relay immediately,
	// including while it is still waiting for the WebSocket upgrade.
	dialer := *websocket.DefaultDialer
	var stopUpgrade func() bool
	if op == "dial" {
		dialer.NetDialContext = func(dctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := (&net.Dialer{}).DialContext(dctx, network, addr)
			if err == nil {
				stopUpgrade = context.AfterFunc(ctx, func() { _ = conn.Close() })
			}
			return conn, err
		}
	}
	ws, _, err := dialer.DialContext(ctx, u.String(), nil)
	if stopUpgrade != nil {
		stopUpgrade()
	}
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { ws.Close() })
	defer stop()
	ws.SetReadLimit(65536)
	ws.SetReadDeadline(time.Now().Add(15 * time.Second))
	var nonce string
	if ws.ReadJSON(&nonce) != nil || ws.WriteJSON(sign(store.Identity(), d, target, nonce, op)) != nil {
		ws.Close()
		return nil, errors.New("设备验证失败")
	}
	if op != "watch" {
		var ready string
		if ws.ReadJSON(&ready) != nil || ready != "ready" {
			ws.Close()
			return nil, errors.New("设备不在线或已移出设备组")
		}
		ws.SetReadLimit(0)
	}
	return ws, nil
}
func Dial(ctx context.Context, store *auth.Store, target string) (*websocket.Conn, error) {
	id := store.Identity()
	return connect(ctx, store, Device{ID: id.DeviceID, Key: id.PublicKeyBase64()}, "dial", target)
}
func (c *Client) Run(ctx context.Context) {
	c.run.Lock()
	defer c.run.Unlock()
	delay := time.Second
	for ctx.Err() == nil {
		state := c.State()
		if !state.Restoring && len(state.Devices) == 0 && len(c.send) == 0 && c.accountID() == "" {
			select {
			case <-ctx.Done():
				return
			case <-c.wake:
				continue
			}
		}
		c.mu.Lock()
		d := c.self
		c.mu.Unlock()
		ws, err := connect(ctx, c.store, d, "watch", "")
		if err == nil && state.Restoring {
			err = c.resumeLegacy(ctx, ws)
			if err != nil || (len(c.State().Devices) == 0 && c.accountID() == "") {
				ws.Close()
				if err == nil {
					continue // No legacy devices to watch.
				}
			}
		}
		if err == nil {
			delay = time.Second
			c.watch(ctx, ws)
		}
		c.mu.Lock()
		c.state = State{Devices: c.state.Devices, Restoring: c.state.Restoring, Phase: "offline", Message: "连不上协调服务，请检查网络后重试。同一 Wi-Fi 下也可以直接连接。"}
		for i := range c.state.Devices {
			c.state.Devices[i].Online = false
		}
		// Queued commands belong to this connection only.
		for len(c.send) > 0 {
			<-c.send
		}
		c.mu.Unlock()
		c.changed(nil)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		case <-c.wake:
		}
		delay = min(30*time.Second, delay*2)
	}
}

// The coordinator sends the current list first. Retry failures; only a valid
// response can finish the first check and suppress it on subsequent launches.
func (c *Client) resumeLegacy(ctx context.Context, ws *websocket.Conn) error {
	stop := context.AfterFunc(ctx, func() { ws.Close() })
	defer stop()
	var first packet
	if err := ws.ReadJSON(&first); err != nil {
		return err
	}
	if first.Op != "list" || !c.validList(first.Devices) {
		return errors.New("invalid initial device list")
	}
	if len(first.Devices) != 0 || c.accountID() != "" {
		c.receive(ctx, first)
		return nil
	}
	c.mu.Lock()
	if c.state.Phase == "offline" {
		c.state.Phase, c.state.Message = "", ""
	}
	c.state.Restoring = false
	c.cacheLocked(nil)
	c.mu.Unlock()
	c.changed(nil)
	return nil
}

func (c *Client) watch(ctx context.Context, ws *websocket.Conn) {
	defer ws.Close()
	stop := context.AfterFunc(ctx, func() { ws.Close() })
	defer stop()
	refresh := time.NewTicker(30 * time.Second)
	defer refresh.Stop()
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	in := make(chan packet)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(in)
		for {
			var p packet
			ws.SetReadDeadline(time.Now().Add(45 * time.Second))
			if ws.ReadJSON(&p) != nil {
				return
			}
			select {
			case in <- p:
			case <-done:
				return
			}
		}
	}()
	for {
		var out packet
		select {
		case <-ctx.Done():
			return
		case out = <-c.send:
			if out.Op == "account" {
				out.Value = c.accountID()
			}
		case <-refresh.C:
			id := c.accountID()
			if id == "" {
				continue
			}
			out = packet{Op: "account", Value: id}
		case <-tick.C:
			c.mu.Lock()
			if c.self.Host {
				port := c.hostPort
				if port <= 0 {
					port = protocol.DefaultPort
				}
				if nowLAN := localPrivateLANEndpoints(port); !slices.Equal(nowLAN, c.lastLAN) {
					c.announceHost()
				}
			}
			c.mu.Unlock()
			out.Op = "ping"
		case msg, ok := <-in:
			if !ok {
				return
			}
			c.receive(ctx, msg)
			continue
		}
		ws.SetWriteDeadline(time.Now().Add(8 * time.Second))
		if ws.WriteJSON(out) != nil {
			return
		}
	}
}
func (c *Client) receive(ctx context.Context, p packet) {
	c.mu.Lock()
	var removed []string
	s := &c.state
	switch p.Op {
	case "account":
		s.Relays = nil
		for _, d := range p.Devices {
			if d.valid() && d.Host && d.Online && !d.Self && c.store.RelayAccount(c.account, d.ID) && c.store.IsChainPeer(d.ID, d.Key) {
				d.LANAddrs = nil
				d.Legacy = ""
				s.Relays = append(s.Relays, d)
			}
		}
	case "dial":
		d := c.self
		c.mu.Unlock()
		if d.Host && c.Accept != nil {
			go func() {
				ws, err := connect(ctx, c.store, d, "accept", p.Value)
				if err == nil {
					c.Accept(ws, p.Name)
				}
			}()
		}
		return
	case "list":
		if !c.validList(p.Devices) {
			c.mu.Unlock()
			return
		}
		incoming := slices.Clone(p.Devices)
		if len(c.pendingRemove) > 0 {
			if c.pendingRemove[c.self.ID] {
				delete(c.pendingRemove, c.self.ID)
				if slices.ContainsFunc(incoming, func(d Device) bool { return !d.Self }) {
					c.queue(packet{Op: "remove", Value: c.self.ID})
				}
				incoming = nil
			} else {
				for id := range c.pendingRemove {
					if slices.ContainsFunc(incoming, func(d Device) bool { return d.ID == id }) {
						c.queue(packet{Op: "remove", Value: id})
						incoming = slices.DeleteFunc(incoming, func(d Device) bool { return d.ID == id })
					} else {
						delete(c.pendingRemove, id)
					}
				}
				if !slices.ContainsFunc(incoming, func(d Device) bool { return !d.Self }) {
					incoming = nil
				}
			}
		}
		for _, old := range s.Devices {
			if !old.Self && !slices.ContainsFunc(incoming, func(d Device) bool {
				return d.ID == old.ID && d.Key == old.Key && (old.Legacy == "" || old.Legacy == d.Legacy)
			}) {
				removed = append(removed, old.ID)
			}
		}
		if !s.Connected {
			if s.Phase == "offline" {
				s.Phase, s.Message = "", ""
			}
			c.announceHost()
			if c.account != "" {
				c.queue(packet{Op: "account", Value: c.account})
			}
		}
		s.Restoring = false
		s.Connected = true
		s.Devices = incoming
		c.cacheLocked(s.Devices)
	case "pong":
	default:
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	c.changed(removed)
}

func (c *Client) cacheLocked(devices []Device) {
	cached := slices.Clone(devices)
	for i := range cached {
		cached[i].Online = false
		cached[i].LANAddrs = nil
	}
	data, _ := json.Marshal(cached)
	if bytes.Equal(data, c.lastCached) {
		return
	}
	if os.WriteFile(c.path+".tmp", data, 0600) != nil || os.Rename(c.path+".tmp", c.path) != nil {
		c.state.Message = "无法保存设备组"
		return
	}
	c.lastCached = data
}
