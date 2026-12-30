package host

import (
	"encoding/json"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"time"

	"anyremote/internal/tailnet"
)

// 连接记录: who connected to this computer, when, how, and for how long. Kept in the config
// directory (connections.json), the newest connLogMax.

const (
	connLogMax = 200
	// A device that comes back this soon after leaving (a phone back from the background, a
	// reconnect) continues its last record rather than starting one.
	connLogJoin = 2 * time.Minute
)

// ConnRecord is one stay of a device.
type ConnRecord struct {
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	Via        string    `json:"via"`  // lan, tailscale, local or internet
	Addr       string    `json:"addr"` // the address it came from
	Start      time.Time `json:"start"`
	End        time.Time `json:"end,omitempty"` // zero while it is connected
	open       int       // connections of it open now
}

type connLog struct {
	mu   sync.Mutex
	path string
	recs []*ConnRecord
	// onNew is told of a device that has just come (not one continuing its record).
	onNew func(ConnRecord)
}

func newConnLog(dir string) *connLog {
	l := &connLog{}
	if dir != "" {
		l.path = filepath.Join(dir, "connections.json")
		if b, err := os.ReadFile(l.path); err == nil {
			_ = json.Unmarshal(b, &l.recs)
		}
		// Those that were open when the computer last stopped end then (as near as is known).
		for _, r := range l.recs {
			if r.End.IsZero() {
				r.End = r.Start
			}
		}
	}
	return l
}

// via is how a connection from remote (host:port) came.
func via(remote string) (string, string) {
	if remote == "relay" {
		return "relay", "SnowRemote"
	}
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	ip := net.ParseIP(host)
	switch {
	case tailnet.IsTailnetHost(host):
		return "tailscale", host
	case ip != nil && ip.IsLoopback():
		return "local", host
	case ip != nil && (ip.IsPrivate() || ip.IsLinkLocalUnicast()):
		return "lan", host
	}
	return "internet", host
}

// begin notes a device's connection: its record, continued or new.
func (l *connLog) begin(deviceID, name, remote string) *ConnRecord {
	how, addr := via(remote)
	now := time.Now()
	l.mu.Lock()
	var rec *ConnRecord
	for i := len(l.recs) - 1; i >= 0; i-- {
		r := l.recs[i]
		if r.DeviceID != deviceID {
			continue
		}
		if r.open > 0 || now.Sub(r.End) < connLogJoin {
			rec = r
		}
		break
	}
	fresh := rec == nil
	if fresh {
		rec = &ConnRecord{DeviceID: deviceID, DeviceName: name, Via: how, Addr: addr, Start: now}
		l.recs = append(l.recs, rec)
		if len(l.recs) > connLogMax {
			l.recs = append([]*ConnRecord(nil), l.recs[len(l.recs)-connLogMax:]...)
		}
	}
	rec.open++
	rec.End = time.Time{}
	if name != "" {
		rec.DeviceName = name
	}
	out, notify := *rec, l.onNew
	l.saveLocked()
	l.mu.Unlock()
	if fresh && notify != nil {
		notify(out)
	}
	return rec
}

// end notes that one of the record's connections closed.
func (l *connLog) end(rec *ConnRecord) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if rec.open > 0 {
		rec.open--
	}
	if rec.open == 0 {
		rec.End = time.Now()
	}
	l.saveLocked()
}

func (l *connLog) list() []ConnRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]ConnRecord, 0, len(l.recs))
	for i := len(l.recs) - 1; i >= 0; i-- {
		out = append(out, *l.recs[i])
	}
	return out
}

func (l *connLog) clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	kept := l.recs[:0]
	for _, r := range l.recs {
		if r.open > 0 {
			kept = append(kept, r)
		}
	}
	l.recs = kept
	l.saveLocked()
}

func (l *connLog) saveLocked() {
	if l.path == "" {
		return
	}
	b, err := json.Marshal(l.recs)
	if err != nil {
		return
	}
	tmp := l.path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, l.path)
	}
}

// ConnectionLog is who connected to this computer, newest first; End is zero for those still here.
func (s *Server) ConnectionLog() []ConnRecord { return s.connLog.list() }

// ClearConnectionLog forgets the records of devices that have left.
func (s *Server) ClearConnectionLog() { s.connLog.clear() }

// OnDeviceConnected is told when a device comes (not when one comes back within a couple of
// minutes): for a notification. Not for this computer's own app connecting to itself.
func (s *Server) OnDeviceConnected(fn func(ConnRecord)) {
	own := s.auth.Identity().DeviceID
	s.connLog.mu.Lock()
	s.connLog.onNew = func(r ConnRecord) {
		if r.DeviceID != own && fn != nil {
			fn(r)
		}
	}
	s.connLog.mu.Unlock()
}

// skipPhoneNotice uses only addresses observed on authenticated connections.
// This is a discovery hint, never an authorization decision. LAN addresses
// and device names cannot reliably identify a phone on the tailnet.
func (s *Server) skipPhoneNotice(ip netip.Addr) bool {
	s.clientsMu.Lock()
	for c := range s.clients {
		if !c.authed || c.relayID != "" {
			continue
		}
		if remote, err := netip.ParseAddrPort(c.remoteAddr()); err == nil && remote.Addr().Unmap() == ip {
			s.clientsMu.Unlock()
			return true
		}
	}
	s.clientsMu.Unlock()

	addr := ip.String()
	s.connLog.mu.Lock()
	var id string
	for i := len(s.connLog.recs) - 1; i >= 0; i-- {
		r := s.connLog.recs[i]
		if r.Via == "tailscale" && r.Addr == addr {
			id = r.DeviceID
			break
		}
	}
	s.connLog.mu.Unlock()
	if id != "" {
		for _, peer := range s.auth.TrustedPeers() {
			if peer.DeviceID == id {
				return true
			}
		}
	}
	return false
}
