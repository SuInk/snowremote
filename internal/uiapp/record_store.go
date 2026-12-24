package uiapp

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// recordStore keeps, on this computer only, what was last seen of the others: each record is a file
// under records/<computer>/, sealed with AES-GCM. The key is in the Keychain for the Mac app proper,
// and in a 0600 file beside them otherwise. Writes happen in the background, the last one of a name
// winning; without a key nothing is kept.
type recordStore struct {
	dir     string
	loadKey func() ([]byte, error)

	keyOnce sync.Once
	aead    cipher.AEAD

	mu      sync.Mutex
	idle    *sync.Cond
	pending map[string][]byte // by path under dir; nil deletes it
	writing bool
}

func newRecordStore(configDir string) *recordStore {
	s := &recordStore{dir: filepath.Join(dirOrDefault(configDir), "records"), pending: map[string][]byte{}}
	s.idle = sync.NewCond(&s.mu)
	s.loadKey = func() ([]byte, error) { return fileRecordKey(filepath.Join(s.dir, "key")) }
	if runtime.GOOS == "darwin" && configDir == "" {
		if _, err := exec.LookPath("security"); err == nil {
			s.loadKey = keychainRecordKey
		}
	}
	return s
}

func newRecordKey() []byte {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	return key
}

func fileRecordKey(path string) ([]byte, error) {
	if key, err := os.ReadFile(path); err == nil && len(key) == 32 {
		return key, nil
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	key := newRecordKey()
	return key, os.WriteFile(path, key, 0o600)
}

const recordKeyAccount = "records"

// keychainRecordKey reads the key, making one only when the Keychain says there is none: a locked
// Keychain must not cost the records already sealed with the old one.
func keychainRecordKey() ([]byte, error) {
	out, err := exec.Command("security", "find-generic-password", "-s", keychainService, "-a", recordKeyAccount, "-w").Output()
	if err == nil {
		key, err := hex.DecodeString(strings.TrimSpace(string(out)))
		if err != nil || len(key) != 32 {
			return nil, errors.New("the records' key is malformed")
		}
		return key, nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 44 { // errSecItemNotFound
		return nil, err
	}
	key := newRecordKey()
	cmd := exec.Command("security", "-i") // on stdin, as keychainVault does
	cmd.Stdin = bytes.NewBufferString(`add-generic-password -s "` + keychainService + `" -a ` + recordKeyAccount + ` -w ` + hex.EncodeToString(key) + "\n")
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return key, nil
}

func (s *recordStore) cipher() cipher.AEAD {
	s.keyOnce.Do(func() {
		key, err := s.loadKey()
		if err != nil {
			return
		}
		if block, err := aes.NewCipher(key); err == nil {
			s.aead, _ = cipher.NewGCM(block)
		}
	})
	return s.aead
}

// recordDir is a computer's folder: its name on disk says nothing about it.
func recordDir(host string) string {
	h := sha256.Sum256([]byte(host))
	return hex.EncodeToString(h[:12])
}

func recordPath(host, kind string) string { return filepath.Join(recordDir(host), kind) }

func (s *recordStore) get(host, kind string) []byte {
	if s == nil || host == "" {
		return nil
	}
	name := recordPath(host, kind)
	s.mu.Lock()
	data, waiting := s.pending[name]
	s.mu.Unlock()
	if waiting {
		return data
	}
	gcm := s.cipher()
	if gcm == nil {
		return nil
	}
	sealed, err := os.ReadFile(filepath.Join(s.dir, name))
	if err != nil || len(sealed) < gcm.NonceSize() {
		return nil
	}
	// The name is sealed in: a file moved to another computer's folder doesn't open.
	plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], []byte(name))
	if err != nil {
		return nil
	}
	return plain
}

// put keeps data; nil takes the record away.
func (s *recordStore) put(host, kind string, data []byte) {
	if s == nil || host == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending[recordPath(host, kind)] = data
	if !s.writing {
		s.writing = true
		go s.write()
	}
}

func (s *recordStore) write() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.pending) > 0 {
		for name, data := range s.pending {
			s.mu.Unlock()
			s.writeOne(name, data)
			s.mu.Lock()
			// Written meanwhile again: that one is still to do.
			if now, ok := s.pending[name]; ok && len(now) == len(data) && (len(now) == 0 || &now[0] == &data[0]) {
				delete(s.pending, name)
			}
		}
	}
	s.writing = false
	s.idle.Broadcast()
}

func (s *recordStore) writeOne(name string, data []byte) {
	path := filepath.Join(s.dir, name)
	if data == nil {
		_ = os.Remove(path)
		_ = os.Remove(filepath.Dir(path)) // once it is empty
		return
	}
	gcm := s.cipher()
	if gcm == nil {
		return
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	tmp := path + ".new"
	if os.WriteFile(tmp, gcm.Seal(nonce, nonce, data, []byte(name)), 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

// flush waits until everything is written.
func (s *recordStore) flush() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for s.writing {
		s.idle.Wait()
	}
}
