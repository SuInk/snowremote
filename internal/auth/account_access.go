package auth

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"

	"anyremote/internal/devicechain"
)

// accountAccess is which of the account's devices this computer lets in without a question, and how far
// along the chain that was worked out. Each record is judged once, when it arrives, by who was let in
// then; the outcome is kept, because it can't be worked out again later (whoever removed a lost phone may
// be gone by then) and the times in the records are whatever their signers wrote.
//
// Whoever signs in to the account can sign removals and change the recovery key too. So a removal counts
// here only when a device let in here signed it (or this computer, or the recovery key while it is one
// that such a device set): a stranger on the account can't lock the person's own devices out. The same
// goes for the whole account being lost: Devices outlives the chain unless the person signs out here
// (ClearAccountChain).
type accountAccess struct {
	AccountID string `json:"account_id"`
	Seq       uint64 `json:"seq"` // the last record judged, and its hash
	Head      string `json:"head"`
	// RecoveryOK: the chain's recovery key was set by this computer or a device let in here. Being signed in
	// to the account says nothing about who made it: a stolen way to sign in may have been moved to a
	// stranger's.
	RecoveryOK bool                     `json:"recovery_ok"`
	Devices    map[string]accountDevice `json:"devices"`
	Removed    map[string]bool          `json:"removed,omitempty"`
}

type accountDevice struct {
	Name string `json:"name,omitempty"`
	Key  string `json:"key"`
}

const accessFile = "account_access.json"

// KeepAccess makes this store the one that decides which of the account's devices come in, and that
// writes it down: the host's. The app opens another store on the same folder, which must not.
func (s *Store) KeepAccess() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keepAccessLocked("")
}

// RestoreAccountAccess reopens only the local grants for the restored sign-in.
// A missing chain leaves previously accepted keys usable, never new members.
func (s *Store) RestoreAccountAccess(accountID, deviceID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return accountID != "" && deviceID == s.identity.DeviceID && s.keepAccessLocked(accountID)
}

func (s *Store) keepAccessLocked(expected string) bool {
	if s.keepsAccess {
		return false
	}
	var a accountAccess
	if raw, err := os.ReadFile(filepath.Join(s.dir, accessFile)); err != nil || json.Unmarshal(raw, &a) != nil {
		a = accountAccess{}
	} else {
		s.lastAccessJSON = raw
	}
	if a.Devices == nil {
		a.Devices = map[string]accountDevice{}
	}
	s.loadChainLocked()
	if expected != "" {
		if a.AccountID != "" && a.AccountID != expected {
			return false
		}
		if s.chain == nil {
			// A corrupt or unreadable chain is not an intentional removal.
			if _, err := os.Stat(filepath.Join(s.dir, chainFile)); !os.IsNotExist(err) || a.AccountID != expected {
				return false
			}
		} else if s.chain.AccountID != expected || !s.selfActiveLocked(s.chain) ||
			(a.Seq > 0 && s.chain.HashAt(a.Seq) != a.Head) {
			return false
		}
	}
	if a.AccountID != "" {
		s.access = &a
	}
	s.keepsAccess = true
	s.settleLocked()
	return true
}

func (a *accountAccess) clone() *accountAccess {
	c := *a
	c.Devices = make(map[string]accountDevice, len(a.Devices))
	for id, d := range a.Devices {
		c.Devices[id] = d
	}
	return &c
}

// judge is one pass over records of the chain.
type judge struct {
	s    *Store
	a    *accountAccess
	devs map[string]accountDevice // every device the chain ever named
	gone map[string]bool          // taken off by a removal that counts
	// joining: the records are from before this computer took the account; those a device was allowed
	// here after don't count against it.
	joining bool
}

func (s *Store) judgeLocked(a *accountAccess, before []devicechain.Record) *judge {
	j := &judge{s: s, a: a, devs: map[string]accountDevice{}, gone: map[string]bool{}}
	for _, r := range before {
		j.note(r)
	}
	return j
}

func (j *judge) note(r devicechain.Record) {
	if r.DeviceKeys != nil { // the ID is made from the key, so it never means another one
		j.devs[r.DeviceID] = accountDevice{Name: r.DeviceName, Key: r.DeviceKeys.Ed25519}
	}
}

// letIn reports whether the device comes in here without a question.
func (j *judge) letIn(id string) bool {
	d, ok := j.devs[id]
	if !ok {
		return false
	}
	if in, ok := j.a.Devices[id]; ok && in.Key == d.Key {
		return true
	}
	p, ok := j.s.peers[id]
	return ok && p.Allowed && p.PublicKey == d.Key && !j.gone[id]
}

// counts reports whether r is signed by one whose word this computer takes.
func (j *judge) counts(r devicechain.Record) bool {
	if r.Signer == devicechain.SignerRecovery {
		return j.a.RecoveryOK
	}
	return r.Signer == j.s.identity.DeviceID || j.letIn(r.Signer)
}

func (j *judge) take(r devicechain.Record) {
	self, counts := j.s.identity.DeviceID, j.counts(r)
	j.note(r)
	switch r.Op {
	case devicechain.OpGenesis:
		j.a.RecoveryOK = j.counts(r) // asked again: its key is known only now
	case devicechain.OpAdd:
		if r.Signer == self && r.DeviceID != self {
			j.a.Devices[r.DeviceID] = j.devs[r.DeviceID]
			delete(j.gone, r.DeviceID)
		}
	case devicechain.OpRecovery:
		j.a.RecoveryOK = counts
	case devicechain.OpRemove:
		switch {
		case !counts:
		case r.DeviceID == self:
			j.a.Devices = map[string]accountDevice{} // off its account: nobody comes in through it
		default:
			delete(j.a.Devices, r.DeviceID)
			if p, ok := j.s.peers[r.DeviceID]; !ok || !j.joining || p.PairedAt <= r.TS {
				j.gone[r.DeviceID] = true
			}
		}
	}
	j.a.Seq, j.a.Head = r.Seq, r.Hash()
}

// settleLocked judges the records that arrived since the last time.
func (s *Store) settleLocked() {
	if !s.keepsAccess || s.chain == nil {
		return // the account is gone: what was decided stays
	}
	a := s.access
	joining := false
	switch {
	case a != nil && a.AccountID == s.chain.AccountID && s.chain.Seq < a.Seq:
		return // an older copy says nothing new
	case a != nil && a.AccountID == s.chain.AccountID && s.chain.HashAt(a.Seq) == a.Head:
		a = a.clone()
	case a != nil:
		// Another account's chain (this one was merged into it, or lost and a new one made), or not the
		// chain seen before. The person didn't sign out here, so whoever came in still does, and what
		// happened on that chain earlier says nothing about them.
		//
		// Whose account it is now isn't known either: with a stolen way to sign in, someone can merge this
		// account into one of their own. Its recovery key counts only if this computer or a device let in
		// here set it.
		a = a.clone()
		a.AccountID, a.Seq, a.Head, a.RecoveryOK = s.chain.AccountID, s.chain.Seq, s.chain.Head(), false
		j := s.judgeLocked(a, s.chainRecs)
		for _, r := range s.chainRecs {
			switch r.Op {
			case devicechain.OpGenesis, devicechain.OpRecovery:
				a.RecoveryOK = j.counts(r)
			}
		}
	default:
		joining = true
		a = &accountAccess{AccountID: s.chain.AccountID, Devices: map[string]accountDevice{}}
		if n := s.askAfter; n > 0 && n <= s.chain.Seq {
			// From a version that asked nobody: whoever was on the account came in.
			if st, err := devicechain.Verify(s.chain.AccountID, s.chainRecs[:n]); err == nil {
				if s.selfActiveLocked(st) {
					for id, d := range st.Active {
						if id != s.identity.DeviceID {
							a.Devices[id] = accountDevice{Name: d.Name, Key: d.Keys.Ed25519}
						}
					}
				}
				a.Seq, a.Head, a.RecoveryOK = st.Seq, st.Head(), true
			}
		}
	}
	j := s.judgeLocked(a, s.chainRecs[:a.Seq])
	j.joining = joining && a.Seq == 0
	for _, r := range s.chainRecs[a.Seq:] {
		j.take(r)
	}
	for id := range j.gone {
		s.removed[id] = true
		if a.Removed == nil {
			a.Removed = map[string]bool{}
		}
		a.Removed[id] = true
		// A separately approved group pairing remains valid on account
		// sign-out. Group removal clears that pairing in Server.SetGroup.
		if p, ok := s.peers[id]; !ok || !p.Allowed || p.PublicKey == "" || s.groupHosts[id] != p.PublicKey {
			s.forgetPeerLocked(id)
		}
	}
	if len(j.gone) > 0 {
		_ = s.savePeersLocked()
	}
	// Allowed here and on the account: comes in as one of its devices.
	if s.selfActiveLocked(s.chain) {
		for id, d := range s.chain.Active {
			if p, ok := s.peers[id]; ok && p.Allowed && p.PublicKey == d.Keys.Ed25519 {
				a.Devices[id] = accountDevice{Name: d.Name, Key: d.Keys.Ed25519}
				delete(a.Removed, id)
				delete(s.removed, id)
			}
		}
	}
	s.access = a
	s.saveAccessLocked()
}

func (s *Store) saveAccessLocked() {
	if !s.keepsAccess || s.access == nil || s.dir == "" {
		return
	}
	raw, err := json.Marshal(s.access)
	if err != nil {
		return
	}
	if bytes.Equal(raw, s.lastAccessJSON) {
		return
	}
	tmp := filepath.Join(s.dir, accessFile+".tmp")
	if os.WriteFile(tmp, raw, 0o600) == nil && os.Rename(tmp, filepath.Join(s.dir, accessFile)) == nil {
		s.lastAccessJSON = raw
	}
}

func (s *Store) isAcceptedLocked(deviceID, pubKeyB64 string) bool {
	if s.access == nil || deviceID == s.identity.DeviceID {
		return false
	}
	d, ok := s.access.Devices[deviceID]
	return ok && d.Key == pubKeyB64
}

// RemovedFromAccount reports whether a removal that counts here took the device off.
func (s *Store) RemovedFromAccount(deviceID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.removed[deviceID] {
		return true
	}
	return s.access != nil && s.access.Removed[deviceID]
}

// LoseAccountChain forgets the account chain because the account service no longer knows this sign-in.
// A stranger on the account can bring that about, so the devices let in here keep coming in; signing out
// here is ClearAccountChain.
func (s *Store) LoseAccountChain() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropChainLocked()
}

func (s *Store) dropChainLocked() {
	s.chainLoaded = true
	s.chain, s.chainRecs, s.askAfter = nil, nil, 0
	_ = os.Remove(filepath.Join(s.dir, chainFile))
}

// RememberAccountPeer records an authenticated peer for subsequent account
// changes. This never creates a LAN pairing and is cleared on local sign-out.
func (s *Store) RememberAccountPeer(id, name, key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.access == nil || s.isAcceptedLocked(id, key) || !s.isChainPeerLocked(id, key) {
		return
	}
	s.access.Devices[id] = accountDevice{Name: name, Key: key}
	delete(s.access.Removed, id)
	delete(s.removed, id)
	s.saveAccessLocked()
}
