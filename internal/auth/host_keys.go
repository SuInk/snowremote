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
	// The UI store does not own account access. Recover labels only, without
	// importing any permissions or treating directory entries as pins.
	if raw, err := os.ReadFile(filepath.Join(s.dir, accessFile)); err == nil {
		var cached accountAccess
		if json.Unmarshal(raw, &cached) == nil && cached.AccountID != "" {
			s.hostNames = make(map[string]string)
			for id, key := range s.hostKeys {
				if d := cached.Devices[id]; key != "" && d.Key == key && !cached.Removed[id] {
					s.hostNames[id] = d.Name
				}
			}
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
	if !ok {
		known, ok = s.groupHosts[hostID]
	}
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
	_ = s.saveHostKeysLocked()
}

// ForgetHost removes only the local outgoing identity and unlock credential.
// Account and group membership are managed by their respective services.
func (s *Store) ForgetHost(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadHostKeysLocked()
	if item, ok := s.vault[id]; ok {
		delete(s.vault, id)
		if err := s.saveUnlockVaultLocked(); err != nil {
			s.vault[id] = item
			return err
		}
	}
	if key, ok := s.hostKeys[id]; ok {
		delete(s.hostKeys, id)
		if err := s.saveHostKeysLocked(); err != nil {
			s.hostKeys[id] = key
			return err
		}
	}
	delete(s.hostNames, id)
	return nil
}

func (s *Store) saveHostKeysLocked() error {
	if s.dir == "" {
		return nil
	}
	raw, err := json.Marshal(s.hostKeys)
	if err != nil {
		return err
	}
	path := filepath.Join(s.dir, hostKeysFile)
	if err := os.WriteFile(path+".tmp", raw, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// PinnedHosts lists previously connected computers by ID, with a name when
// known from pairing or the account. Never use a discovery beacon as a label.
func (s *Store) PinnedHosts() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadHostKeysLocked()
	s.loadChainLocked()
	out := make(map[string]string, len(s.hostKeys))
	for id, key := range s.hostKeys {
		if key == "" || id == "" || id == s.identity.DeviceID {
			continue
		}
		out[id] = s.hostNames[id]
		if p := s.peers[id]; p.PublicKey == key && p.DeviceName != "" {
			out[id] = p.DeviceName
		}
		if s.chain != nil {
			if device, ok := s.chain.Active[id]; ok && device.Keys.Ed25519 == key && device.Name != "" {
				out[id] = device.Name
			}
		}
	}
	return out
}

// SetGroupHosts records the directory keys for offers and distinguishes
// independent local group approvals from account authorization.
// Never replace an existing key pin with one from the directory.
func (s *Store) SetGroupHosts(keys map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.groupHosts = keys
}
func (s *Store) IsGroupHost(id, key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadHostKeysLocked()
	return key != "" && s.groupHosts[id] == key && s.hostKeys[id] == key
}
