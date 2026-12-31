package devicegroup

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"anyremote/internal/auth"
	"github.com/gorilla/websocket"
)

type State struct {
	Phase   string   `json:"phase,omitempty"`
	Devices []Device `json:"devices"`
	Code    string   `json:"code,omitempty"`
	Expires int64    `json:"expires,omitempty"`
	Request string   `json:"request,omitempty"`
	Name    string   `json:"name,omitempty"`
	Message string   `json:"message,omitempty"`
	// Restoring lasts until the first verified migration response, even across outages.
	Restoring bool `json:"-"`
	Connected bool `json:"connected"`
}
type Client struct {
	mu            sync.Mutex
	state         State
	store         *auth.Store
	self          Device
	path          string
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
	return s
}

// WithRelay includes the group route for a known online host, even when
// the caller only remembered its direct address.
func (c *Client) WithRelay(routes []string, hostID string) []string {
	if hostID == "" || slices.ContainsFunc(routes, func(ep string) bool { return Target(ep) == hostID }) {
		return routes
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, d := range c.state.Devices {
		if d.ID == hostID && !d.Self && d.Online && d.Host {
			return append(routes, Endpoint(hostID))
		}
	}
	return routes
}

func (c *Client) changed(removed []string) {
	if c.Changed != nil {
		c.Changed(c.State(), removed)
	}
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
	if on {
		v = "host"
		if gui {
			v = "gui"
		}
	}
	c.queue(packet{Op: "host", Value: v})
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
func (c *Client) Command(op, value string) {
	value = strings.TrimSpace(value)
	switch op {
	case "dismiss":
		c.mu.Lock()
		pending := c.state.Phase == "waiting" || c.state.Code != "" || c.state.Phase == "starting"
		if pending {
			c.state.Code, c.state.Request, c.state.Name, c.state.Expires = "", "", "", 0
		}
		if c.state.Phase != "offline" {
			c.state.Phase, c.state.Message = "", ""
		}
		if pending {
			c.queue(packet{Op: "cancel"})
		}
		c.mu.Unlock()
		c.changed(nil)
		return
	case "join":
		value = strings.ReplaceAll(value, " ", "")
		if len(value) != 6 || strings.Trim(value, "0123456789") != "" {
			c.mu.Lock()
			c.state.Message = "请输入 6 位数字"
			c.mu.Unlock()
			c.changed(nil)
			return
		}
	case "remove":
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
		return
	case "create", "approve", "deny", "cancel":
	default:
		return
	}
	c.mu.Lock()
	if op == "create" || op == "join" {
		c.state.Phase = "starting"
	}
	c.state.Message = "正在连接…"
	c.queue(packet{Op: op, Value: value})
	c.mu.Unlock()
	c.changed(nil)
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
		if !state.Restoring && len(state.Devices) == 0 && len(c.send) == 0 {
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
			if err != nil || len(c.State().Devices) == 0 {
				ws.Close()
				if err == nil {
					continue // No migration. Wait locally for a pairing command.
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
		// Approval and removal commands belong to this connection only.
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
	if len(first.Devices) != 0 {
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
		case <-tick.C:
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
		}
		s.Restoring = false
		s.Connected = true
		s.Devices = incoming
		c.cacheLocked(s.Devices)
	case "code":
		s.Phase = "code"
		s.Code = p.Value
		s.Expires = time.Now().Add(lifetime).Unix()
		s.Request = ""
		s.Message = ""
	case "request":
		// When talking to a pre-upgrade coordinator that still sends an approval round-trip,
		// automatically approve the device that just presented our active 6-digit code.
		if s.Code != "" && p.Value != "" {
			c.queue(packet{Op: "approve", Value: p.Value})
			c.mu.Unlock()
			return
		}
		s.Phase = "request"
		s.Request = p.Value
		s.Name = p.Name
		s.Message = "请确认关联设备"
	case "ok", "expired", "waiting", "error":
		s.Code = ""
		s.Request = ""
		s.Expires = 0
		s.Name = ""
		s.Message = p.Value
		s.Phase = p.Op
		if p.Op == "ok" && p.Value == "已关联" {
			s.Phase = "paired"
		}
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
	}
	data, _ := json.Marshal(cached)
	if os.WriteFile(c.path+".tmp", data, 0600) != nil || os.Rename(c.path+".tmp", c.path) != nil {
		c.state.Message = "无法保存设备组"
	}
}
