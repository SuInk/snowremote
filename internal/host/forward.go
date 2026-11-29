package host

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"anyremote/internal/discovery"
	"anyremote/internal/protocol"
)

// Every computer running AnyRemote can pass a trusted device on to another AnyRemote computer it
// reaches but the device doesn't (on its LAN, say, while the phone is away on Tailscale). It only
// forwards the connection's bytes: the device and the other computer still run their own
// end-to-end encrypted handshake, so the computer in the middle sees nothing of what passes.
//
//   GET /api/v1/peers       the computers this one reaches (signed for "peers")
//   GET /f/<host ID>/ws     a WebSocket passed on to that computer (signed for "forward:<host ID>")
//
// Only devices this computer trusts (paired, or on its account) may ask, and only AnyRemote
// computers it discovered itself can be reached: it is not a general proxy.

// PeerInfo is a computer this one can pass devices on to.
type PeerInfo struct {
	HostID   string `json:"host_id"`
	Hostname string `json:"hostname"`
	HasGUI   bool   `json:"has_gui"`
	Source   string `json:"source"` // how this computer reaches it: "lan" or "tailscale"
}

const maxForwards = 8

var forwardDialer = websocket.Dialer{HandshakeTimeout: 8 * time.Second, EnableCompression: true}

// startPeerDiscovery looks for the other AnyRemote computers this one reaches.
func (s *Server) startPeerDiscovery(ctx context.Context) {
	s.peersMu.Lock()
	if s.peers == nil {
		s.peers = discovery.NewScanner()
	}
	p := s.peers
	s.peersMu.Unlock()
	p.Start(ctx, protocol.DefaultPort)
}

// AddPeer adds a computer this one can pass devices on to, besides those it discovers (a manual
// address, or a test's).
func (s *Server) AddPeer(info protocol.HostInfo, endpoint string) {
	s.peersMu.Lock()
	if s.peers == nil {
		s.peers = discovery.NewScanner()
	}
	p := s.peers
	s.peersMu.Unlock()
	p.Upsert(discovery.DiscoveredHost{Host: info, Endpoint: endpoint, Source: "manual"})
}

// reachablePeers is every other AnyRemote computer seen in the last half minute.
func (s *Server) reachablePeers() []discovery.DiscoveredHost {
	s.peersMu.Lock()
	p := s.peers
	s.peersMu.Unlock()
	if p == nil {
		return nil
	}
	self := s.auth.Identity().DeviceID
	var out []discovery.DiscoveredHost
	for _, h := range p.List() {
		// Discovery also finds this computer itself on loopback; a manual entry is meant.
		if h.Host.HostID == "" || h.Host.HostID == self || (strings.HasPrefix(h.Endpoint, "127.") && h.Source != "manual") {
			continue
		}
		out = append(out, h)
	}
	return out
}

func (s *Server) handlePeers(w http.ResponseWriter, r *http.Request) {
	if _, err := s.auth.VerifyRequest(r.Header, "peers"); err != nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	list := []PeerInfo{}
	for _, h := range s.reachablePeers() {
		list = append(list, PeerInfo{HostID: h.Host.HostID, Hostname: h.Host.Hostname, HasGUI: h.Host.HasGUI, Source: h.Source})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(list)
}

func (s *Server) handleForward(w http.ResponseWriter, r *http.Request) {
	// /f/<host ID>/ws
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) != 3 || parts[0] != "f" || parts[2] != "ws" || parts[1] == "" {
		http.NotFound(w, r)
		return
	}
	target := parts[1]
	if _, err := s.auth.VerifyRequest(r.Header, "forward:"+target); err != nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var endpoint string
	for _, h := range s.reachablePeers() {
		if h.Host.HostID == target {
			endpoint = h.Endpoint
			break
		}
	}
	if endpoint == "" {
		http.Error(w, "computer not reachable from here", http.StatusNotFound)
		return
	}
	if n := s.forwards.Add(1); n > maxForwards {
		s.forwards.Add(-1)
		http.Error(w, "too many forwarded connections", http.StatusServiceUnavailable)
		return
	}
	defer s.forwards.Add(-1)

	upstream, _, err := forwardDialer.DialContext(r.Context(), "ws://"+endpoint+"/ws", nil)
	if err != nil {
		http.Error(w, "could not reach the computer", http.StatusBadGateway)
		return
	}
	defer upstream.Close()
	client, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer client.Close()
	spliceWebSockets(client, upstream)
}

// spliceWebSockets passes every message both ways, as it is, until either side closes.
func spliceWebSockets(a, b *websocket.Conn) {
	done := make(chan struct{}, 2)
	var closed atomic.Bool
	pipe := func(from, to *websocket.Conn) {
		defer func() { done <- struct{}{} }()
		for {
			kind, data, err := from.ReadMessage()
			if err != nil {
				return
			}
			if err := to.WriteMessage(kind, data); err != nil {
				return
			}
		}
	}
	go pipe(a, b)
	go pipe(b, a)
	<-done
	if closed.CompareAndSwap(false, true) {
		_ = a.Close()
		_ = b.Close()
	}
	<-done
}
