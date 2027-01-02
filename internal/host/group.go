package host

import (
	"errors"

	"anyremote/internal/devicegroup"
	"anyremote/internal/protocol"

	"github.com/gorilla/websocket"
)

func (s *Server) inGroup(id, key string) bool {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	return !s.accountOff && key != "" && s.groupKeys[id] == key
}

// pairedInGroup reports whether the peer joined this device group directly via a 6-digit pairing code
// (as opposed to an unverified legacy account import), granting seamless WeType-style direct control.
func (s *Server) pairedInGroup(id, key string) bool {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	return !s.accountOff && key != "" && s.groupKeys[id] == key && !s.groupLegacy[id]
}

// SetGroup updates active group members. Direct 6-digit paired members can connect immediately;
// legacy-imported members rely on inheritedAccess. Removal closes existing sessions and revokes trust.
func (s *Server) SetGroup(state devicegroup.State, removed []string) {
	keys := map[string]string{}
	legacy := map[string]bool{}
	for _, d := range state.Devices {
		if !d.Self {
			keys[d.ID] = d.Key
			if d.Legacy != "" {
				legacy[d.ID] = true
			}
		}
	}
	s.pairMu.Lock()
	s.groupKeys = keys
	s.auth.SetGroupHosts(keys)
	s.groupLegacy = legacy
	s.groupRestoring = state.Restoring
	s.syncInheritedLocked(state)
	s.pairMu.Unlock()
	for _, id := range removed {
		s.RemoveTrustedPeer(id)
		s.DisconnectClient(id)
	}
}

func (s *Server) AcceptGroup(ws *websocket.Conn, id string) {
	defer ws.Close()
	if id != "" {
		s.serveWSConn(ws, id)
	}
}

// A device may have been removed while the local approval sheet was open.
func (s *Server) allowDevice(hello protocol.HelloRequest, groupMember bool) error {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	if groupMember && (s.accountOff || s.groupKeys[hello.DeviceID] != hello.PublicKey) {
		return errors.New("设备已移出设备组")
	}
	return s.auth.TrustAllowed(hello.DeviceID, hello.DeviceName, hello.PublicKey)
}

// The coordinator provides transport only. Require the same signed active
// device identity locally, including when the peer also has a LAN grant.
func (s *Server) relayAllowed(id, key string) bool {
	account, _ := s.access()
	return account && (s.inGroup(id, key) || (s.accountAvailable() && s.auth.IsChainPeer(id, key)))
}
