package auth

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// A computer's ID is the first 64 bits of its key's hash. That is enough to tell computers apart, but
// this device keeps the whole key of every computer it has connected to, and takes the account's word
// for those on its device chain, so an ID made to match isn't enough to pass for one.

const hostKeysFile = "host_keys.json"

func (s *Store) loadHostKeysLocked() {
	if s.hostKeys != nil {
		return
	}
	s.hostKeys = map[string]string{}
	if s.dir == "" {
		return
	}
	if raw, err := os.ReadFile(filepath.Join(s.dir, hostKeysFile)); err == nil {
		_ = json.Unmarshal(raw, &s.hostKeys)
		if s.hostKeys == nil {
			s.hostKeys = map[string]string{}
		}
	}
}

// HostKeyMatches reports whether pubKeyB64 is the key known for the computer hostID; true when none is.
func (s *Store) HostKeyMatches(hostID, pubKeyB64 string) bool {
	known, ok := s.KnownHostKey(hostID)
	return !ok || known == pubKeyB64
}

// KnownHostKey looks up the full device key in the account chain or local pins.
func (s *Store) KnownHostKey(hostID string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadChainLocked()
	if s.chain != nil {
		if d, ok := s.chain.Active[hostID]; ok {
			return d.Keys.Ed25519, true
		}
	}
	s.loadHostKeysLocked()
	known, ok := s.hostKeys[hostID]
	return known, ok
}

// PinHostKey remembers the key of a computer connected to.
func (s *Store) PinHostKey(hostID, pubKeyB64 string) {
	if hostID == "" || pubKeyB64 == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadHostKeysLocked()
	if _, ok := s.hostKeys[hostID]; ok {
		return
	}
	s.hostKeys[hostID] = pubKeyB64
	if s.dir == "" {
		return
	}
	if raw, err := json.Marshal(s.hostKeys); err == nil {
		path := filepath.Join(s.dir, hostKeysFile)
		if os.WriteFile(path+".tmp", raw, 0o600) == nil {
			_ = os.Rename(path+".tmp", path)
		}
	}
}
