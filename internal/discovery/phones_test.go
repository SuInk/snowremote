package discovery

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/protocol"
)

// Carry real UDP and HTTP over loopback, standing in for the system VPN.
type phoneSocket struct {
	net.PacketConn
	source net.IP
}

func (p phoneSocket) ReadFrom(buf []byte) (int, net.Addr, error) {
	n, _, err := p.PacketConn.ReadFrom(buf)
	return n, &net.UDPAddr{IP: p.source, Port: 12345}, err
}

type invalidNotices struct {
	net.PacketConn
	next int
}

func (p *invalidNotices) ReadFrom(buf []byte) (int, net.Addr, error) {
	packets := []struct{ from, message string }{
		{"100.70.10.9", phoneNotice + " 192.168.1.10:22"},
		{"100.70.10.9", phoneNotice + "\n"},
		{"100.70.10.9", ""},
		{"192.168.1.2", phoneNotice},
		{"100.100.100.100", phoneNotice},
	}
	if p.next >= len(packets) {
		return 0, nil, net.ErrClosed
	}
	packet := packets[p.next]
	p.next++
	return copy(buf, packet.message), &net.UDPAddr{IP: net.ParseIP(packet.from)}, nil
}

func TestPhoneIgnoresInvalidNotices(t *testing.T) {
	client := &http.Client{Transport: &http.Transport{DialContext: func(_ context.Context, _, addr string) (net.Conn, error) {
		t.Errorf("invalid notice triggered a probe to %s", addr)
		return nil, net.ErrClosed
	}}}
	NewScanner().receiveNotices(t.Context(), &invalidNotices{}, client)
}

func TestFirstPhoneDiscovery(t *testing.T) {
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	id := store.Identity()
	info := protocol.HostInfo{HostID: id.DeviceID, Hostname: "Office", PublicKey: id.PublicKeyBase64(), Port: protocol.DefaultPort}
	var requests atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Host != "100.70.10.9:24946" || r.URL.Path != "/api/v1/info" {
			t.Errorf("unexpected request: %s %s", r.Host, r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(info)
	}))
	defer host.Close()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", host.Listener.Addr().String())
	}}}
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	s := NewScanner()
	changed, unsub := s.Subscribe()
	defer unsub()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.receiveNotices(t.Context(), phoneSocket{pc, net.ParseIP("100.70.10.9")}, client)
	}()
	for _, msg := range []string{phoneNotice, phoneNotice} {
		if _, err := pc.WriteTo([]byte(msg), pc.LocalAddr()); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-changed:
	case <-time.After(3 * time.Second):
		t.Fatal("no discovery with empty address book")
	}
	pc.Close()
	<-done
	got := s.List()
	if len(got) != 1 || got[0].Host.HostID != id.DeviceID || got[0].Source != "tailscale" || got[0].Endpoint != "100.70.10.9:24946" || requests.Load() != 1 {
		t.Fatalf("requests %d, got %+v", requests.Load(), got)
	}
	s.Upsert(DiscoveredHost{Host: info, Endpoint: "192.168.1.2:24946", Source: "lan"})
	if list := s.List(); len(list) != 1 || list[0].Source != "lan" || len(list[0].Others) != 1 || list[0].Others[0] != got[0].Endpoint {
		t.Fatalf("duplicate or missing route: %+v", list)
	}
}

func TestNoticeCannotCreateUnverifiedComputer(t *testing.T) {
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(protocol.HostInfo{HostID: "0123456789abcdef", PublicKey: "broken"})
	}))
	defer host.Close()
	s := NewScanner()
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", host.Listener.Addr().String())
	}}}
	defer client.CloseIdleConnections()
	s.checkComputer(t.Context(), client, netip.MustParseAddr("100.70.10.9"))
	if len(s.List()) != 0 {
		t.Fatal("invalid host was listed")
	}
}

func TestPhoneNoticeFreshness(t *testing.T) {
	now := time.Unix(300, 0)
	entries := map[string]DiscoveredHost{
		"lan":       {Source: "lan", Endpoint: "192.168.1.2:24946", LastSeen: now},
		sourcePhone: {Source: sourcePhone, Endpoint: "100.70.1.2:24946", LastSeen: now},
	}
	for _, sec := range []int{16, 31, 60, 70} {
		got, ok := merged(entries, now.Add(time.Duration(sec)*time.Second), 15*time.Second)
		if !ok || got.Source != "tailscale" || got.Endpoint != entries[sourcePhone].Endpoint || len(got.Others) != 0 {
			t.Fatalf("at %ds: stale LAN or missing Tailscale: %+v", sec, got)
		}
	}
	if _, ok := merged(entries, now.Add(76*time.Second), 15*time.Second); ok {
		t.Fatal("lost computer remained visible")
	}
	delete(entries, sourcePhone)
	if _, ok := merged(entries, now.Add(16*time.Second), 15*time.Second); ok {
		t.Fatal("LAN freshness changed")
	}
}
