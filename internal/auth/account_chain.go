package auth

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"anyremote/internal/devicechain"
)

// The host allows active devices on its verified account chain to connect when
// account access is enabled. A device joining on its own must be confirmed by
// the account service. Peers can only extend the chain under the stricter
// signer rules in ExtendAccountChain. See account_access.go for which devices
// may change access and which approvals survive loss of the account chain.
//
// The chain is pinned: once this device holds its account's chain (SetAccountChain), only records that
// extend it are taken, so nobody can swap in another account's chain or roll it back to before a
// device was removed.

// ErrNotOnChain means a chain doesn't have this device on it (yet): it can't be this device's account.
var ErrNotOnChain = errors.New("这台设备不在账号的设备列表里，还没被允许加入账号")

// ErrChainFromService: records brought by a device that this computer takes only from the account service.
var ErrChainFromService = errors.New("records not signed by a device let in here")

type savedChain struct {
	AccountID string               `json:"account_id"`
	Records   []devicechain.Record `json:"records"`
	// AskAfter: devices listed after this record have to be allowed here first. Missing in a file from
	// before computers asked: everything in it was let in, and still is.
	AskAfter *uint64 `json:"ask_after,omitempty"`
}

const chainFile = "account_chain.json"

// SetAccountChain makes recs this device's account chain: the chain as the account service hands it out,
// after this device has been let in. It must check out, have this device active, and, for the account
// already held, extend what this device already saw. Another account replaces the one held (signing in
// to a different account is this device's own choice).
func (s *Store) SetAccountChain(accountID string, recs []devicechain.Record) error {
	st, err := devicechain.Verify(accountID, recs)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadChainLocked()
	if !s.selfActiveLocked(st) {
		return ErrNotOnChain
	}
	if s.chain != nil && s.chain.AccountID == accountID {
		if st.Seq < s.chain.Seq {
			return nil // older than what this device holds; keep ours
		}
		if err := st.Continues(s.chain.Genesis(), s.chain.Seq, s.chain.Head()); err != nil {
			return err
		}
		if st.Seq == s.chain.Seq && st.Head() == s.chain.Head() {
			if s.keepsAccess && (s.access == nil || s.access.Seq != st.Seq || s.access.Head != st.Head()) {
				s.settleLocked()
			}
			return nil
		}
	}
	if s.chain == nil || s.chain.AccountID != accountID {
		s.askAfter = 0 // an account new to this computer
	}
	return s.keepChainLocked(st, recs)
}

// ClearAccountChain forgets the account chain (the person signed out here): nobody is trusted through it
// any more.
func (s *Store) ClearAccountChain() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropChainLocked()
	s.access = nil
	s.lastAccessJSON = nil
	_ = os.Remove(filepath.Join(s.dir, accessFile))
}

// AccountChain is the chain this device holds, nil when none.
func (s *Store) AccountChain() (accountID string, recs []devicechain.Record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadChainLocked()
	if s.chain == nil {
		return "", nil
	}
	return s.chain.AccountID, append([]devicechain.Record(nil), s.chainRecs...)
}

// AccountChainHead is the seq and hash of the last record this device holds (0, "" without a chain).
func (s *Store) AccountChainHead() (uint64, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadChainLocked()
	if s.chain == nil {
		return 0, ""
	}
	return s.chain.Seq, s.chain.Head()
}

// AccountChainTail is the records after seq, for a computer that has the chain up to seq; nil when
// this device has nothing after it.
func (s *Store) AccountChainTail(seq uint64) []devicechain.Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadChainLocked()
	if s.chain == nil || seq >= s.chain.Seq {
		return nil
	}
	return append([]devicechain.Record(nil), s.chainRecs[seq:]...)
}

// ExtendAccountChain takes records another device on the account brought along: they must follow this
// device's chain exactly, from its last record on, and be signed by a device let in here.
// A device that merely signed in cannot remove others. Legacy recovery records can be
// replayed only as part of the saved history or the chain fetched from the service.
// It reports whether the chain grew.
func (s *Store) ExtendAccountChain(tail []devicechain.Record) (bool, error) {
	if len(tail) == 0 {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadChainLocked()
	if s.chain == nil {
		return false, errors.New("no account chain to extend")
	}
	st := s.chain.Clone()
	recs := append([]devicechain.Record(nil), s.chainRecs...)
	if s.access == nil || s.access.Seq != st.Seq || s.access.Head != st.Head() {
		return false, ErrChainFromService // not settled: nobody's word counts
	}
	j := s.judgeLocked(s.access.clone(), recs)
	for _, r := range tail {
		if r.UsesRecovery() || !j.counts(r) {
			return false, ErrChainFromService
		}
		if err := st.Apply(r); err != nil {
			return false, err
		}
		j.take(r)
		recs = append(recs, r)
	}
	return true, s.keepChainLocked(st, recs)
}

// ChainWants reports whether a device whose chain ends at (seq, head) has records this device lacks:
// its chain is further along, and this device holds a chain to extend.
func (s *Store) ChainWants(seq uint64, head string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadChainLocked()
	return s.chain != nil && seq > s.chain.Seq && head != ""
}

// IsChainPeer reports whether a device is active, with this key, on the account chain this device holds,
// while this device is active on it too. This is independent of saved approvals.
func (s *Store) IsChainPeer(deviceID, pubKeyB64 string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.isChainPeerLocked(deviceID, pubKeyB64)
}

func (s *Store) isChainPeerLocked(deviceID, pubKeyB64 string) bool {
	s.loadChainLocked()
	if s.chain == nil || deviceID == s.identity.DeviceID || !s.selfActiveLocked(s.chain) {
		return false
	}
	d, ok := s.chain.Active[deviceID]
	return ok && d.Keys.Ed25519 == pubKeyB64
}

func (s *Store) selfActiveLocked(st *devicechain.State) bool {
	d, ok := st.Active[s.identity.DeviceID]
	return ok && d.Keys.Ed25519 == s.identity.PublicKeyBase64()
}

func (s *Store) keepChainLocked(st *devicechain.State, recs []devicechain.Record) error {
	s.chainLoaded = true
	s.chain, s.chainRecs = st, recs
	defer s.settleLocked()
	if s.dir == "" {
		return nil
	}
	raw, err := json.Marshal(savedChain{AccountID: st.AccountID, Records: recs, AskAfter: &s.askAfter})
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, chainFile+".tmp")
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir, chainFile))
}

// loadChainLocked reads the saved chain on first use. A saved chain that no longer checks out (edited
// on disk) is ignored: nobody is trusted through it.
func (s *Store) loadChainLocked() {
	if s.chainLoaded {
		return
	}
	s.chainLoaded = true
	if s.dir == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, chainFile))
	if err != nil {
		return
	}
	var saved savedChain
	if json.Unmarshal(raw, &saved) != nil {
		return
	}
	st, err := devicechain.Verify(saved.AccountID, saved.Records)
	if err != nil {
		return
	}
	s.chain, s.chainRecs, s.askAfter = st, saved.Records, st.Seq
	if saved.AskAfter != nil {
		s.askAfter = *saved.AskAfter
	}
}

// RelayAccount returns verified account membership, never cached local grants.
// An empty peer asks only whether this device itself is active.
func (s *Store) RelayAccount(accountID, peer string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadChainLocked()
	if accountID == "" || s.chain == nil || s.chain.AccountID != accountID || !s.selfActiveLocked(s.chain) {
		return false
	}
	if peer == "" {
		return true
	}
	_, ok := s.chain.Active[peer]
	return ok && peer != s.identity.DeviceID
}
