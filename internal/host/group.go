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

// SetGroup permits members to request approval. Never grant control on
// directory membership alone. Removal also closes existing LAN sessions.
func (s *Server) SetGroup(state devicegroup.State, removed []string) {
	keys := map[string]string{}
	for _, d := range state.Devices {
		if !d.Self {
			keys[d.ID] = d.Key
		}
	}
	s.pairMu.Lock()
	s.groupKeys = keys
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
