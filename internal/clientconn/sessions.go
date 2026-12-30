package clientconn

import (
	"sort"
	"sync"

	"anyremote/internal/protocol"
)

// Sessions holds authenticated connections while their UI is showing another
// computer. Only one pane may claim a given connection. A route is never an
// identity: a typed address without an expected host ID always dials afresh.
type Sessions struct {
	mu      sync.Mutex
	idle    map[string]*Client
	Changed func() // set before use; may run on the reader goroutine
}

type SessionInfo struct {
	Host     protocol.HostInfo      `json:"host"`
	Displays []protocol.DisplayInfo `json:"displays,omitempty"`
	Endpoint string                 `json:"endpoint"`
}

func (c *Client) setCallbacks(cb Callbacks) { c.owner.Store(&cb) }

func (c *Client) callbacks() *Callbacks {
	if cb := c.owner.Load(); cb != nil {
		return cb
	}
	return &Callbacks{}
}

func (p *Sessions) List() []SessionInfo {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]SessionInfo, 0, len(p.idle))
	for _, c := range p.idle {
		s := c.latest.Load()
		out = append(out, SessionInfo{s.Host, s.Displays, c.Endpoint()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host.HostID < out[j].Host.HostID })
	return out
}

func (p *Sessions) Has(id string) bool { return p.Endpoint(id) != "" }

func (p *Sessions) Endpoint(id string) string {
	if p == nil || id == "" {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if c := p.idle[id]; c != nil {
		return c.Endpoint()
	}
	return ""
}

func (p *Sessions) notify() {
	if p.Changed != nil {
		p.Changed()
	}
}

// Keep releases media and detaches the previous pane's handlers. The reader
// continues to update latest even when there is no view attached.
func (p *Sessions) Keep(c *Client) {
	if c == nil {
		return
	}
	id := c.peerID
	if id == "" {
		_ = c.Close()
		return
	}
	_ = c.StopWindowStream()
	_ = c.StopAudio()
	p.mu.Lock()
	if p.idle == nil {
		p.idle = make(map[string]*Client)
	}
	c.owner.Store(&Callbacks{OnDisconnect: func(error) {
		p.mu.Lock()
		removed := p.idle[id] == c
		if removed {
			delete(p.idle, id)
		}
		p.mu.Unlock()
		if removed {
			p.notify()
		}
	}})
	select {
	case <-c.closed:
		p.mu.Unlock()
		return
	default:
	}
	prev := p.idle[id]
	p.idle[id] = c
	p.mu.Unlock()
	if prev != nil && prev != c {
		_ = prev.Close()
	}
	p.notify()
}

func (p *Sessions) take(opts ConnectOptions) (*Client, protocol.StateSnapshot) {
	if p == nil || opts.ExpectedHostID == "" || opts.Peek {
		return nil, protocol.StateSnapshot{}
	}
	p.mu.Lock()
	c := p.idle[opts.ExpectedHostID]
	if c == nil || c.store != opts.Store {
		p.mu.Unlock()
		return nil, protocol.StateSnapshot{}
	}
	delete(p.idle, opts.ExpectedHostID)
	c.setCallbacks(opts.Callbacks)
	p.mu.Unlock()
	p.notify()
	select {
	case <-c.closed:
		return nil, protocol.StateSnapshot{}
	default:
	}
	c.SetForceTCP(opts.ForceTCP)
	return c, *c.latest.Load()
}

// Disconnect closes one retained connection, or all of them for the empty ID.
func (p *Sessions) Disconnect(id string) {
	p.mu.Lock()
	var closeList []*Client
	for k, c := range p.idle {
		if id == "" || k == id {
			delete(p.idle, k)
			closeList = append(closeList, c)
		}
	}
	p.mu.Unlock()
	for _, c := range closeList {
		_ = c.Close()
	}
	if len(closeList) > 0 {
		p.notify()
	}
}
