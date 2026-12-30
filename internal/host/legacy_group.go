package host

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"

	"anyremote/internal/devicegroup"
	"anyremote/internal/legacy/devicechain"
)

// Earlier hosts could remember an approval only in account_access.json.
// Keep these distinct from independent LAN pairings. Both original enrollments
// must still be in the imported group, even when the keys are reused.
type legacyGrant struct {
	Self string `json:"self"`
	Peer string `json:"peer"`
	Key  string `json:"key"`
	Name string `json:"name,omitempty"`
}

func (s *Server) inheritedAccess(id, key string) bool {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	return !s.accountOff && key != "" && s.groupKeys[id] == key && s.inherited[id].Key == key
}

// Called with pairMu held. A disconnected startup without a cache isn't a
// negative answer. Once migrated, never replay the old files after revocation.
func (s *Server) syncInheritedLocked(state devicegroup.State) {
	if !state.Connected && len(state.Devices) == 0 {
		return
	}
	var self string
	peers := make(map[string]devicegroup.Device)
	for _, d := range state.Devices {
		if d.Self {
			if d.ID == s.HostID() && d.Key == s.auth.Identity().PublicKeyBase64() {
				self = d.Legacy
			}
		} else {
			peers[d.ID] = d
		}
	}
	dirty := false
	if s.inherited == nil {
		path := filepath.Join(s.auth.Dir(), "group_access.json")
		raw, err := os.ReadFile(path)
		switch {
		case os.IsNotExist(err):
			s.inherited = make(map[string]legacyGrant)
			if self != "" {
				s.readLegacyGrants(self, peers)
				dirty = true
			}
		case err != nil || json.Unmarshal(raw, &s.inherited) != nil || s.inherited == nil:
			s.inherited = make(map[string]legacyGrant)
			log.Print("cannot read migrated approvals, requiring local approval")
		}
	}
	for id, g := range s.inherited {
		d := peers[id]
		if self == "" || g.Self != self || g.Peer == "" || g.Peer != d.Legacy || g.Key != d.Key {
			delete(s.inherited, id)
			dirty = true
		}
	}
	if dirty {
		s.saveInheritedLocked()
	}
}

func (s *Server) readLegacyGrants(self string, peers map[string]devicegroup.Device) {
	dir := s.auth.Dir()
	var chain struct {
		AccountID string               `json:"account_id"`
		Records   []devicechain.Record `json:"records"`
		AskAfter  *uint64              `json:"ask_after"`
	}
	raw, err := os.ReadFile(filepath.Join(dir, "account_chain.json"))
	if err != nil || json.Unmarshal(raw, &chain) != nil || chain.AccountID == "" {
		return
	}
	st, err := devicechain.Verify(chain.AccountID, chain.Records)
	if err != nil {
		return
	}
	me := st.Active[s.HostID()]
	if me.Keys.Ed25519 != s.auth.Identity().PublicKeyBase64() || me.AddedHash != self {
		return
	}

	var access struct {
		AccountID string `json:"account_id"`
		Seq       uint64 `json:"seq"`
		Head      string `json:"head"`
		Devices   map[string]struct {
			Key string `json:"key"`
		} `json:"devices"`
		Removed map[string]bool `json:"removed"`
	}
	raw, err = os.ReadFile(filepath.Join(dir, "account_access.json"))
	if os.IsNotExist(err) {
		// Versions predating per-device questions had no access file. Only
		// devices already present at that cutoff were previously allowed.
		access.Seq = st.Seq
		if chain.AskAfter != nil {
			access.Seq = *chain.AskAfter
		}
		if access.Seq > st.Seq || me.AddedSeq > access.Seq {
			return
		}
	} else if err != nil || json.Unmarshal(raw, &access) != nil || access.AccountID != chain.AccountID ||
		access.Seq < me.AddedSeq || access.Seq > st.Seq || access.Head != chain.Records[access.Seq-1].Hash() || access.Devices == nil {
		return
	}
	// Never override a conflicting local pairing.
	paired := make(map[string]string)
	for _, p := range s.auth.TrustedPeers() {
		paired[p.DeviceID] = p.PublicKey
	}
	for id, d := range peers {
		if key, ok := paired[id]; ok && key != d.Key {
			continue
		}
		known, ok := st.Active[id]
		if !ok || d.Key != known.Keys.Ed25519 || d.Legacy != known.AddedHash || known.AddedSeq > access.Seq ||
			access.Removed[id] || (access.Devices != nil && access.Devices[id].Key != d.Key) {
			continue
		}
		s.inherited[id] = legacyGrant{Self: self, Peer: d.Legacy, Key: d.Key, Name: known.Name}
	}
}

func (s *Server) forgetInheritedLocked(id string) {
	if _, ok := s.inherited[id]; ok {
		delete(s.inherited, id)
		s.saveInheritedLocked()
	}
}

func (s *Server) saveInheritedLocked() {
	path := filepath.Join(s.auth.Dir(), "group_access.json")
	raw, err := json.Marshal(s.inherited)
	if err == nil {
		err = os.WriteFile(path+".tmp", raw, 0600)
	}
	if err == nil {
		err = os.Rename(path+".tmp", path)
	}
	if err != nil {
		log.Printf("cannot persist migrated approvals: %v", err)
	}
}
