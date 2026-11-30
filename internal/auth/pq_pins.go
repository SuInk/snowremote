package auth

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Post-quantum pins: the devices (on a host) or computers (on a client) that have completed a
// handshake with ML-KEM. From then on a handshake without it is refused, so an attacker in the
// middle can't quietly fall back to classical X25519 only. Kept in pq_pins.json next to the identity.

func (s *Store) pqPinsPath() string { return filepath.Join(s.dir, "pq_pins.json") }

func (s *Store) loadPQPinsLocked() {
	if s.pqPins != nil {
		return
	}
	s.pqPins = map[string]bool{}
	if s.dir == "" {
		return
	}
	data, err := os.ReadFile(s.pqPinsPath())
	if err != nil {
		return
	}
	var ids []string
	if json.Unmarshal(data, &ids) == nil {
		for _, id := range ids {
			s.pqPins[id] = true
		}
	}
}

// PQPinned reports whether the device or computer with this ID has used ML-KEM with this one.
func (s *Store) PQPinned(id string) bool {
	if id == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadPQPinsLocked()
	return s.pqPins[id]
}

// PinPQ remembers that the device or computer with this ID speaks ML-KEM.
func (s *Store) PinPQ(id string) {
	if id == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadPQPinsLocked()
	if s.pqPins[id] {
		return
	}
	s.pqPins[id] = true
	if s.dir == "" {
		return
	}
	ids := make([]string, 0, len(s.pqPins))
	for id := range s.pqPins {
		ids = append(ids, id)
	}
	if raw, err := json.Marshal(ids); err == nil {
		_ = os.WriteFile(s.pqPinsPath(), raw, 0o600)
	}
}
