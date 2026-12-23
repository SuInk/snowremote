package host

import (
	"anyremote/internal/tailnet"
	"context"
	"net"
	"net/http"
	"net/netip"
	"time"
)

// ServeWS is the WebSocket's handler, for a network of the test's own.
func (s *Server) ServeWS(w http.ResponseWriter, r *http.Request) { s.handleWebSocket(w, r) }

// SetListenUDP stands in for tailnet.ListenUDP.
func (s *Server) SetListenUDP(f func(netip.AddrPort) (net.PacketConn, error)) { s.listenUDP = f }

// SetApprovalWait shortens how long a question waits for its answer.
func (s *Server) SetApprovalWait(d time.Duration) { s.approvalWait = d }

// SetLANCheck stands in for onLAN: tests only ever connect from this computer.
func (s *Server) SetLANCheck(f func(remote string) bool) { s.lanCheck = f }

// SetTailnetOwner replaces who a connection's address belongs to on Tailscale.
func (s *Server) SetTailnetOwner(f func(ctx context.Context, remote string) (tailnet.Owned, bool)) {
	s.tailnetOwner = f
}

// TrustUnasked records a device the way versions that let the Tailscale account in unasked did.
func (s *Server) TrustUnasked(id, name, pub string) error { return s.auth.TrustApproved(id, name, pub) }
