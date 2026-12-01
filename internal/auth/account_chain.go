package auth

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"anyremote/internal/devicechain"
)

// Devices on one account trust each other through the account's device chain (devicechain): a signed,
// hash-linked list of the account's devices that this device checks itself. A computer lets a device in
// without a pairing code when the device's key is active on the chain it holds; the account service is
// not asked, so this works offline and a compromised service can't slip a device in.
//
// The chain is pinned: once this device holds its account's chain (SetAccountChain), only records that
// extend it are taken, so nobody can swap in another account's chain or roll it back to before a
// device was removed. A device that is not itself active on its chain trusts nobody through it.

// ErrNotOnChain means a chain doesn't have this device on it (yet): it can't be this device's account.
var ErrNotOnChain = errors.New("这台设备不在账号的设备列表里，还没被允许加入账号")

type savedChain struct {
	AccountID string               `json:"account_id"`
	Records   []devicechain.Record `json:"records"`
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
	}
	return s.keepChainLocked(st, recs)
}

// ClearAccountChain forgets the account chain (signed out): nobody is trusted through it any more.
func (s *Store) ClearAccountChain() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chainLoaded = true
	s.chain, s.chainRecs = nil, nil
	_ = os.Remove(filepath.Join(s.dir, chainFile))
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
// device's chain exactly, from its last record on. It reports whether the chain grew.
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
	for _, r := range tail {
		if err := st.Apply(r); err != nil {
			return false, err
		}
	}
	recs := append(append([]devicechain.Record(nil), s.chainRecs...), tail...)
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
// while this device is active on it too.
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
	if s.dir == "" {
		return nil
	}
	raw, err := json.Marshal(savedChain{AccountID: st.AccountID, Records: recs})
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
	s.chain, s.chainRecs = st, saved.Records
}
