package sshconn

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Credentials: the keys and passwords this device signs in to servers with, kept apart from the
// server list in credentials.json (only this user can read it). The device's own key is always
// there; keys can be added from elsewhere (pasted, with their passphrase if they have one), and a
// server's password can be remembered so it isn't asked for each time.

// Key is a key this device signs in with, as the apps show it.
type Key struct {
	ID          string `json:"id"`          // "device" for this device's own key
	Name        string `json:"name"`        // what the user called it
	Type        string `json:"type"`        // ssh-ed25519, ssh-rsa, ...
	Fingerprint string `json:"fingerprint"` // SHA256:...
	PublicKey   string `json:"public_key"`  // the line for authorized_keys
	Added       int64  `json:"added"`       // unix seconds; 0 for the device's key
}

// Known is a server whose key this device trusts.
type Known struct {
	Server      string `json:"server"` // host:port
	Fingerprint string `json:"fingerprint"`
}

// DeviceKeyID is the ID of this device's own key in Keys.
const DeviceKeyID = "device"

type storedKey struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	PEM        string `json:"pem"`
	Passphrase string `json:"passphrase,omitempty"`
	Added      int64  `json:"added"`
}

type credsFile struct {
	Keys      []storedKey       `json:"keys"`
	Passwords map[string]string `json:"passwords"` // server ID → password
}

func (s *Store) credsPath() string { return filepath.Join(s.dir, "credentials.json") }

// loadCredsLocked reads credentials.json once.
func (s *Store) loadCredsLocked() {
	if s.creds != nil {
		return
	}
	s.creds = &credsFile{Passwords: map[string]string{}}
	b, err := os.ReadFile(s.credsPath())
	if err != nil {
		return
	}
	var f credsFile
	if json.Unmarshal(b, &f) == nil {
		if f.Passwords == nil {
			f.Passwords = map[string]string{}
		}
		s.creds = &f
	}
}

func (s *Store) saveCredsLocked() error {
	b, err := json.MarshalIndent(s.creds, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.credsPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.credsPath())
}

func parseKey(pemText, passphrase string) (ssh.Signer, error) {
	b := []byte(strings.TrimSpace(pemText) + "\n")
	k, err := ssh.ParsePrivateKey(b)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		if passphrase == "" {
			return nil, ErrKeyPassphrase
		}
		k, err = ssh.ParsePrivateKeyWithPassphrase(b, []byte(passphrase))
		if err != nil {
			return nil, ErrKeyPassphraseWrong
		}
	}
	if err != nil {
		return nil, ErrKeyBad
	}
	return k, nil
}

var (
	// ErrKeyBad: what was pasted isn't a private key.
	ErrKeyBad = errors.New("sshconn: not a private key")
	// ErrKeyPassphrase: the key is locked with a passphrase, and none was given.
	ErrKeyPassphrase = errors.New("sshconn: the key needs its passphrase")
	// ErrKeyPassphraseWrong: the passphrase given doesn't open the key.
	ErrKeyPassphraseWrong = errors.New("sshconn: wrong passphrase")
)

func describe(id, name string, k ssh.Signer, added int64) Key {
	pub := k.PublicKey()
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
	return Key{ID: id, Name: name, Type: pub.Type(), Fingerprint: ssh.FingerprintSHA256(pub), PublicKey: line, Added: added}
}

// Keys are this device's own key, then the keys added, oldest first.
func (s *Store) Keys() []Key {
	var out []Key
	if k, err := s.signer(); err == nil {
		out = append(out, describe(DeviceKeyID, "这台设备的密钥", k, 0))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadCredsLocked()
	for _, sk := range s.creds.Keys {
		if k, err := parseKey(sk.PEM, sk.Passphrase); err == nil {
			out = append(out, describe(sk.ID, sk.Name, k, sk.Added))
		}
	}
	return out
}

// AddKey keeps a private key (OpenSSH or PEM text) to sign in with, under name.
func (s *Store) AddKey(name, pemText, passphrase string) (Key, error) {
	k, err := parseKey(pemText, passphrase)
	if err != nil {
		return Key{}, err
	}
	fp := ssh.FingerprintSHA256(k.PublicKey())
	if d, err := s.signer(); err == nil && ssh.FingerprintSHA256(d.PublicKey()) == fp {
		return Key{}, errors.New("sshconn: that is this device's own key")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = k.PublicKey().Type()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadCredsLocked()
	for _, sk := range s.creds.Keys {
		if o, err := parseKey(sk.PEM, sk.Passphrase); err == nil && ssh.FingerprintSHA256(o.PublicKey()) == fp {
			return Key{}, fmt.Errorf("sshconn: already added as %q", sk.Name)
		}
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	sk := storedKey{ID: hex.EncodeToString(b[:]), Name: name, PEM: strings.TrimSpace(pemText), Passphrase: passphrase, Added: time.Now().Unix()}
	s.creds.Keys = append(s.creds.Keys, sk)
	if err := s.saveCredsLocked(); err != nil {
		return Key{}, err
	}
	return describe(sk.ID, sk.Name, k, sk.Added), nil
}

// RemoveKey forgets an added key; the device's own key stays.
func (s *Store) RemoveKey(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadCredsLocked()
	out := s.creds.Keys[:0]
	for _, sk := range s.creds.Keys {
		if sk.ID != id {
			out = append(out, sk)
		}
	}
	s.creds.Keys = out
	return s.saveCredsLocked()
}

// addedSigners are the keys added, to sign in with besides the device's own.
func (s *Store) addedSigners() []ssh.Signer {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadCredsLocked()
	var out []ssh.Signer
	for _, sk := range s.creds.Keys {
		if k, err := parseKey(sk.PEM, sk.Passphrase); err == nil {
			out = append(out, k)
		}
	}
	return out
}

// Password is the password remembered for the server with id, if any.
func (s *Store) Password(id string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadCredsLocked()
	pw, ok := s.creds.Passwords[id]
	return pw, ok && pw != ""
}

// SetPassword remembers the server's password; an empty one forgets it.
func (s *Store) SetPassword(id, pw string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setPasswordLocked(id, pw)
}

// A connection may finish after the user edited or removed the server.
func (s *Store) setDialPassword(h Host, pw string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, current := range s.hosts {
		if current.ID == h.ID && current.sameLogin(h) {
			return s.setPasswordLocked(h.ID, pw)
		}
	}
	return nil
}

func (s *Store) setPasswordLocked(id, pw string) error {
	s.loadCredsLocked()
	old := s.creds.Passwords[id]
	if old == pw {
		return nil
	}
	if pw == "" {
		delete(s.creds.Passwords, id)
	} else {
		s.creds.Passwords[id] = pw
	}
	if err := s.saveCredsLocked(); err != nil {
		if old == "" {
			delete(s.creds.Passwords, id)
		} else {
			s.creds.Passwords[id] = old
		}
		return err
	}
	return nil
}

// KnownServers are the servers whose keys this device trusts.
func (s *Store) KnownServers() []Known {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Known, 0, len(s.known))
	for hp, fp := range s.known {
		out = append(out, Known{Server: hp, Fingerprint: fp})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Server < out[j].Server })
	return out
}

// ForgetServer drops the trusted key of the server at host:port.
func (s *Store) ForgetServer(hostPort string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.known, hostPort)
	return s.saveLocked()
}
