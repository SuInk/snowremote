package auth

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// A computer's ID is the first 64 bits of its key's hash. That is enough to tell computers apart, but
// this device keeps the whole key of every computer it has connected to, and takes the account's word
// for those on its device chain, so an ID made to match isn't enough to pass for one.

const hostKeysFile = "host_keys.json"
const pinnedNamesFile = "host_names.json"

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
	// Names are display-only. A cache entry cannot introduce a pin.
	if raw, err := os.ReadFile(filepath.Join(s.dir, pinnedNamesFile)); err == nil {
		var names map[string]string
		if json.Unmarshal(raw, &names) == nil {
			s.pinnedNames = names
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
	s.PinAuthenticatedHost(hostID, pubKeyB64, "")
}

// PinAuthenticatedHost records the name from a successful handshake, never a
// discovery packet. An existing pin can acquire a name on its next connection.
func (s *Store) PinAuthenticatedHost(hostID, pubKeyB64, hostname string) {
	if hostID == "" || pubKeyB64 == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadHostKeysLocked()
	if key, ok := s.hostKeys[hostID]; ok {
		if key != pubKeyB64 {
			return
		}
	} else {
		s.hostKeys[hostID] = pubKeyB64
		_ = s.saveHostMapLocked(hostKeysFile, s.hostKeys)
	}
	name := strings.Join(strings.Fields(hostname), " ")
	if name == "" || name == hostID || len(name) > 256 || s.pinnedNames[pubKeyB64] == name {
		return
	}
	if s.pinnedNames == nil {
		s.pinnedNames = make(map[string]string)
	}
	s.pinnedNames[pubKeyB64] = name
	_ = s.saveHostMapLocked(pinnedNamesFile, s.pinnedNames)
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
		if err := s.saveHostMapLocked(hostKeysFile, s.hostKeys); err != nil {
			s.hostKeys[id] = key
			return err
		}
		if _, ok := s.pinnedNames[key]; ok {
			delete(s.pinnedNames, key)
			_ = s.saveHostMapLocked(pinnedNamesFile, s.pinnedNames)
		}
	}
	delete(s.hostNames, id)
	return nil
}

func (s *Store) saveHostMapLocked(file string, values map[string]string) error {
	if s.dir == "" {
		return nil
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return err
	}
	path := filepath.Join(s.dir, file)
	if err := os.WriteFile(path+".tmp", raw, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// PinnedHosts lists previously connected computers by ID, with a name when
// known from a connection, pairing or the account. Never use a discovery beacon as a label.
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
		if out[id] == "" {
			out[id] = s.pinnedNames[key]
		}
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
