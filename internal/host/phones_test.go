package host

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/gorilla/websocket"

	"anyremote/internal/auth"
)

func TestPhoneNoticePairing(t *testing.T) {
	dir := t.TempDir()
	open := func() *Server {
		store, err := auth.LoadOrCreateStore(dir, "")
		if err != nil {
			t.Fatal(err)
		}
		return &Server{auth: store, connLog: newConnLog(dir)}
	}
	s := open()
	phone, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	id := phone.Identity()
	addr := netip.MustParseAddr("100.70.1.8")
	if err := s.auth.TrustApproved(id.DeviceID, "iPhone", id.PublicKeyBase64()); err != nil {
		t.Fatal(err)
	}
	if s.skipPhoneNotice(addr) {
		t.Fatal("guessed phone before observing its address")
	}
	rec := s.connLog.begin(id.DeviceID, "iPhone", "100.70.1.8:51234")
	if !s.skipPhoneNotice(addr) || s.skipPhoneNotice(netip.MustParseAddr("100.70.1.9")) {
		t.Fatal("suppression must be per phone")
	}
	s.connLog.end(rec)
	s = open()
	if !s.skipPhoneNotice(addr) {
		t.Fatal("pairing did not survive restart")
	}
	s.RemoveTrustedPeer(id.DeviceID)
	if s.skipPhoneNotice(addr) {
		t.Fatal("revoked pairing still suppressed")
	}
}

func TestPhoneNoticeDuringControl(t *testing.T) {
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_, _, _ = conn.ReadMessage()
	}))
	defer server.Close()
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	remote := netip.MustParseAddrPort(ws.RemoteAddr().String()).Addr().Unmap()
	c := &clientConn{ws: ws}
	s := &Server{clients: map[*clientConn]struct{}{c: {}}, connLog: newConnLog("")}
	if s.skipPhoneNotice(remote) {
		t.Fatal("pending connection suppressed discovery")
	}
	c.authed = true
	if !s.skipPhoneNotice(remote) {
		t.Fatal("active connection received notices")
	}
	delete(s.clients, c)
	if s.skipPhoneNotice(remote) {
		t.Fatal("no session or pairing remains")
	}
}
