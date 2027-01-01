// Package sshconn opens a terminal on a server over SSH, for servers that don't run SnowRemote.
//
// Each device has a key of its own, made on first use, whose public half the user puts in the
// server's authorized_keys; a password works too. On a desktop the user's own keys in ~/.ssh and
// their ssh-agent are tried as well. A server's host key is trusted on first use, once the user has
// seen its fingerprint, and a server that later shows another key is refused.
package sshconn

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"anyremote/internal/tailnet"
)

// Host is a server the user added.
type Host struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Addr string `json:"addr"` // host name or IP
	Port int    `json:"port"` // 22 when 0
	User string `json:"user"`
	// Auth is how to sign in: "key" (this device's key, and on a desktop the user's own) or
	// "password" or "private" (only the key bound to this login).
	Auth   string `json:"auth"`
	KeyRef string `json:"key_ref,omitempty"` // opaque version, never key material
	// Kind is the protocol: "ssh" (when empty), "vnc" or "rdp". VNC and RDP servers are remote
	// desktops the phones show (mobilecore); they keep their password here like an SSH server.
	Kind string `json:"kind,omitempty"`
}

// Protocol kinds a Host can be.
const (
	KindSSH = "ssh"
	KindVNC = "vnc"
	KindRDP = "rdp"
)

// Proto is h.Kind, "ssh" when empty.
func (h Host) Proto() string {
	switch h.Kind {
	case KindVNC, KindRDP:
		return h.Kind
	}
	return KindSSH
}

// DefaultPort is the protocol's usual port: 22, 5900 or 3389.
func (h Host) DefaultPort() int {
	switch h.Proto() {
	case KindVNC:
		return 5900
	case KindRDP:
		return 3389
	}
	return 22
}

// HostPort is addr:port, the protocol's usual port when none is set.
func (h Host) HostPort() string { return h.hostPort() }

// Label is the host's name, or user@addr when it has none.
func (h Host) Label() string {
	if strings.TrimSpace(h.Name) != "" {
		return h.Name
	}
	return h.Target()
}

// DisplayLabel is the server's UI title without exposing raw IP addresses or usernames.
func (h Host) DisplayLabel() string {
	if n := strings.TrimSpace(h.Name); n != "" {
		return n
	}
	addr := strings.TrimSpace(h.Addr)
	if ip, err := netip.ParseAddr(addr); err == nil { // with a zone too: fe80::1%en0
		if ip = ip.Unmap(); ip.Is4() {
			v4 := ip.As4()
			return strconv.Itoa(int(v4[0])) + ".•••." + strconv.Itoa(int(v4[3]))
		}
		parts := strings.Split(addr, ":")
		if len(parts) > 0 && parts[0] != "" {
			return parts[0] + ":•••"
		}
		return "IPv6 主机"
	}
	if addr != "" {
		return addr
	}
	return "服务器"
}

// Summary describes the server's protocol and sign-in mode without exposing raw IP addresses.
func (h Host) Summary() string {
	switch h.Proto() {
	case KindRDP:
		return "RDP · 远程桌面"
	case KindVNC:
		return "VNC · 远程桌面"
	default:
		if h.Auth == "password" {
			return "SSH · 密码登录"
		}
		if h.Auth == "private" {
			return "SSH · 私钥"
		}
		return "SSH · 本机密钥"
	}
}

// Target is user@addr, with the port when it isn't the usual one: user@[2001:db8::1]:2222 for an
// IPv6 address.
func (h Host) Target() string {
	t := h.Addr
	if h.Port != 0 && h.Port != h.DefaultPort() {
		t = h.hostPort()
	}
	if h.User != "" {
		t = h.User + "@" + t
	}
	return t
}

func (h Host) hostPort() string {
	p := h.Port
	if p == 0 {
		p = h.DefaultPort()
	}
	return net.JoinHostPort(strings.TrimSpace(h.Addr), strconv.Itoa(p))
}

// ErrBadAddr: what was typed as the server's address can't be one.
var ErrBadAddr = errors.New("sshconn: bad address")

// typedAddr undoes what a Chinese keyboard makes of an address.
var typedAddr = strings.NewReplacer("。", ".", "．", ".", "：", ":", "【", "[", "】", "]", "［", "[", "］", "]")

// splitAddr is the host and port of an address as typed: a name or an IP address, with a port or
// without (0). An IPv6 address is taken bare or in brackets, and with a port in brackets only
// ([2001:db8::1]:2222); the host comes back without them.
func splitAddr(typed string) (host string, port int, err error) {
	s := typedAddr.Replace(strings.TrimSpace(typed))
	bare := s
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		bare = s[1 : len(s)-1]
	}
	if _, err := netip.ParseAddr(bare); err == nil {
		return bare, 0, nil
	}
	if !strings.ContainsAny(s, ":[]") {
		return s, 0, nil
	}
	h, p, err := net.SplitHostPort(s)
	if err != nil || h == "" {
		return "", 0, ErrBadAddr
	}
	if _, err := netip.ParseAddr(h); err != nil && strings.Contains(h, ":") {
		return "", 0, ErrBadAddr
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 || n > 65535 {
		return "", 0, ErrBadAddr
	}
	return h, n, nil
}

// Errors Dial returns for the user to act on.
var (
	// ErrAuth: the server took neither the keys nor the password.
	ErrAuth = errors.New("sshconn: the server refused the sign-in")
	// ErrNeedPassword: the host signs in with a password and none was given.
	ErrNeedPassword = errors.New("sshconn: a password is needed")
)

// UnknownHostError is the first connection to a server: the user checks its fingerprint and, if it
// is the server's, dials again trusting it.
type UnknownHostError struct{ Fingerprint string }

func (e *UnknownHostError) Error() string {
	return "sshconn: unknown host key " + e.Fingerprint
}

// HostKeyChangedError is a server showing another key than the one trusted before: someone may be
// in between. The user removes the server's trust (Forget) to connect anyway.
type HostKeyChangedError struct{ Was, Now string }

func (e *HostKeyChangedError) Error() string {
	return "sshconn: host key changed from " + e.Was + " to " + e.Now
}

// Store keeps the hosts, this device's key and the trusted host keys, in a directory.
type Store struct {
	dir string

	mu    sync.Mutex
	hosts []Host
	known map[string]string // host:port → SHA256 fingerprint
	key   ssh.Signer
	vault KeyVault
	creds *credsFile // creds.go, read on first use
}

type storeFile struct {
	Hosts []Host            `json:"hosts"`
	Known map[string]string `json:"known_hosts"`
}

// Open opens the store in dir, made if it doesn't exist.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, known: map[string]string{}}
	b, err := os.ReadFile(filepath.Join(dir, "hosts.json"))
	switch {
	case err == nil:
		var f storeFile
		if err := json.Unmarshal(b, &f); err != nil {
			return nil, fmt.Errorf("sshconn: %w", err)
		}
		s.hosts = f.Hosts
		for i, h := range s.hosts { // kept as typed before Save took addresses apart
			if addr, port, err := splitAddr(h.Addr); err == nil {
				s.hosts[i].Addr = addr
				if port != 0 {
					s.hosts[i].Port = port
				}
			}
		}
		if f.Known != nil {
			s.known = f.Known
		}
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(storeFile{Hosts: s.hosts, Known: s.known}, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, "hosts.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir, "hosts.json"))
}

// Hosts are the servers added, by name.
func (s *Store) Hosts() []Host {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]Host(nil), s.hosts...)
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].Label()) < strings.ToLower(out[j].Label())
	})
	return out
}

// Host is the server with id.
func (s *Store) Host(id string) (Host, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, h := range s.hosts {
		if h.ID == id {
			return h, true
		}
	}
	return Host{}, false
}

func (h Host) sameLogin(other Host) bool {
	return h.Proto() == other.Proto() && h.HostPort() == other.HostPort() && h.User == other.User && h.Auth == other.Auth
}

// Save adds h, or changes the host with its ID, and returns it as kept. A port typed with the address
// (example.com:2222, [2001:db8::1]:2222) goes before h.Port.
func (s *Store) Save(h Host) (Host, error) {
	return s.SaveWithPrivateKey(h, "", "")
}

// SaveWithPrivateKey saves a host and optionally replaces its login-specific key.
func (s *Store) SaveWithPrivateKey(h Host, privateKey, passphrase string) (Host, error) {
	h.Addr = strings.TrimSpace(h.Addr)
	h.User = strings.TrimSpace(h.User)
	h.Name = strings.TrimSpace(h.Name)
	if h.Addr == "" {
		return h, errors.New("sshconn: no address")
	}
	addr, port, err := splitAddr(h.Addr)
	if err != nil {
		return h, err
	}
	h.Addr = addr
	if port != 0 {
		h.Port = port
	}
	if h.Kind == KindSSH {
		h.Kind = ""
	}
	if h.User == "" && h.Proto() != KindVNC {
		return h, errors.New("sshconn: no user name")
	}
	if h.Port < 0 || h.Port > 65535 {
		return h, errors.New("sshconn: bad port")
	}
	if h.Proto() != KindSSH {
		h.Auth = "password"
	} else if h.Auth != "password" && h.Auth != "private" {
		h.Auth = "key"
	}
	var unlocked string
	if privateKey != "" || passphrase != "" {
		if h.Auth != "private" || privateKey == "" {
			return h, ErrKeyRequired
		}
		unlocked, err = unlockKey(privateKey, passphrase)
		if err != nil {
			return h, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if h.ID == "" {
		var b [8]byte
		if _, err := rand.Read(b[:]); err != nil {
			return h, err
		}
		h.ID = hex.EncodeToString(b[:])
	}
	var old Host
	index := -1
	for i, v := range s.hosts {
		if v.ID == h.ID {
			old = v
			index = i
			break
		}
	}
	h.KeyRef = ""
	if h.Auth == "private" {
		if s.vault == nil {
			return h, ErrKeyStorage
		}
		if unlocked == "" {
			if !old.sameLogin(h) || old.KeyRef == "" || s.vault.ReadKey(old.keySlot()) == "" {
				return h, ErrKeyRequired
			}
			h.KeyRef = old.KeyRef
		} else {
			var ref [16]byte
			if _, err := rand.Read(ref[:]); err != nil {
				return h, err
			}
			h.KeyRef = hex.EncodeToString(ref[:])
			if !s.vault.WriteKey(h.keySlot(), unlocked) {
				return h, ErrKeyStorage
			}
		}
	}
	if index < 0 {
		s.hosts = append(s.hosts, h)
	} else {
		if !old.sameLogin(h) {
			err = s.setPasswordLocked(h.ID, "")
		}
		s.hosts[index] = h
	}
	if err == nil {
		err = s.saveLocked()
	}
	if err != nil {
		if index < 0 {
			s.hosts = s.hosts[:len(s.hosts)-1]
		} else {
			s.hosts[index] = old
		}
		if unlocked != "" {
			s.vault.WriteKey(h.keySlot(), "")
		}
		return h, err
	}
	if old.KeyRef != "" && old.KeyRef != h.KeyRef && s.vault != nil {
		s.vault.WriteKey(old.keySlot(), "")
	}
	return h, nil
}

// Remove forgets the server and its login-specific credentials.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, h := range s.hosts {
		if h.ID != id {
			continue
		}
		if err := s.setPasswordLocked(id, ""); err != nil {
			return err
		}
		before := s.hosts
		s.hosts = append(before[:i:i], before[i+1:]...)
		if err := s.saveLocked(); err != nil {
			s.hosts = before
			return err
		}
		if h.KeyRef != "" && s.vault != nil {
			s.vault.WriteKey(h.keySlot(), "")
		}
		break
	}
	return nil
}

// Forget drops the trusted key of h's server, for one whose key changed on purpose.
func (s *Store) Forget(h Host) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.known, h.hostPort())
	return s.saveLocked()
}

// signer is this device's key, made on first use.
func (s *Store) signer() (ssh.Signer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.key != nil {
		return s.key, nil
	}
	path := filepath.Join(s.dir, "id_ed25519")
	if b, err := os.ReadFile(path); err == nil {
		k, err := ssh.ParsePrivateKey(b)
		if err != nil {
			return nil, fmt.Errorf("sshconn: this device's key: %w", err)
		}
		s.key = k
		return k, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	blk, err := ssh.MarshalPrivateKey(priv, "anyremote")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, pem.EncodeToMemory(blk), 0o600); err != nil {
		return nil, err
	}
	k, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		return nil, err
	}
	s.key = k
	return k, nil
}

// PublicKey is this device's key as a line for a server's ~/.ssh/authorized_keys, with comment
// (say "anyremote@iPhone") at its end.
func (s *Store) PublicKey(comment string) (string, error) {
	k, err := s.signer()
	if err != nil {
		return "", err
	}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k.PublicKey())))
	if comment = strings.Join(strings.Fields(comment), "-"); comment != "" {
		line += " " + comment
	}
	return line, nil
}

// Options say how to dial.
type Options struct {
	Password string
	// Trust is the fingerprint the user accepted for a server not seen before (from
	// UnknownHostError); it is kept if the server shows that key.
	Trust      string
	Cols, Rows int
	// UserKeys also tries the user's keys in ~/.ssh and their ssh-agent (desktop).
	UserKeys bool
	Timeout  time.Duration
	// Remember keeps the password typed for the server once it signs in with it.
	Remember bool
}

// Dial connects to h and starts a login shell on a terminal.
func (s *Store) Dial(ctx context.Context, h Host, o Options) (*Session, error) {
	if h.Proto() != KindSSH {
		return nil, fmt.Errorf("sshconn: %s is a %s server, not SSH", h.Label(), strings.ToUpper(h.Proto()))
	}
	typed := o.Password != ""
	if h.Auth == "password" && o.Password == "" {
		pw, ok := s.Password(h.ID)
		if !ok {
			return nil, ErrNeedPassword
		}
		o.Password = pw
	}
	if o.Timeout == 0 {
		o.Timeout = 15 * time.Second
	}
	var methods []ssh.AuthMethod
	var agentConn net.Conn
	if h.Auth == "password" {
		pw := o.Password
		methods = append(methods, ssh.Password(pw), ssh.KeyboardInteractive(
			func(_, _ string, qs []string, _ []bool) ([]string, error) {
				ans := make([]string, len(qs))
				for i := range ans {
					ans[i] = pw
				}
				return ans, nil
			}))
	} else if h.Auth == "private" {
		signer, err := s.privateSigner(h)
		if err != nil {
			return nil, err
		}
		methods = append(methods, ssh.PublicKeys(signer))
	} else {
		signers := func() ([]ssh.Signer, error) {
			var out []ssh.Signer
			if k, err := s.signer(); err == nil {
				out = append(out, k)
			}
			out = append(out, s.addedSigners()...)
			if o.UserKeys {
				out = append(out, userKeys()...)
			}
			return out, nil
		}
		methods = append(methods, ssh.PublicKeysCallback(signers))
		if o.UserKeys {
			if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
				if c, err := net.Dial("unix", sock); err == nil {
					agentConn = c
					methods = append(methods, ssh.PublicKeysCallback(agent.NewClient(c).Signers))
				}
			}
		}
		if o.Password != "" {
			methods = append(methods, ssh.Password(o.Password))
		}
	}
	defer func() {
		if agentConn != nil {
			_ = agentConn.Close()
		}
	}()

	hp := h.hostPort()
	var hostErr error
	cfg := &ssh.ClientConfig{
		User:    h.User,
		Auth:    methods,
		Timeout: o.Timeout,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			fp := ssh.FingerprintSHA256(key)
			s.mu.Lock()
			defer s.mu.Unlock()
			switch was, ok := s.known[hp]; {
			case ok && was == fp:
				return nil
			case ok:
				hostErr = &HostKeyChangedError{Was: was, Now: fp}
			case o.Trust == fp:
				s.known[hp] = fp
				return s.saveLocked()
			default:
				hostErr = &UnknownHostError{Fingerprint: fp}
			}
			return hostErr
		},
	}
	// Through the app's own Tailscale or WireGuard network when the server is on it, as VNC and RDP.
	dctx, cancel := context.WithTimeout(ctx, o.Timeout)
	raw, err := tailnet.DialContext(dctx, "tcp", hp)
	cancel()
	if err != nil {
		return nil, err
	}
	_ = raw.SetDeadline(time.Now().Add(o.Timeout))
	defer context.AfterFunc(ctx, func() { _ = raw.Close() })() // given up on while signing in
	cc, chans, reqs, err := ssh.NewClientConn(raw, hp, cfg)
	if err != nil {
		_ = raw.Close()
		if hostErr != nil {
			return nil, hostErr
		}
		if strings.Contains(err.Error(), "unable to authenticate") {
			if h.Auth == "password" && !typed {
				_ = s.setDialPassword(h, "") // the password kept is no longer right
				return nil, ErrNeedPassword
			}
			return nil, ErrAuth
		}
		return nil, err
	}
	if typed && o.Remember && h.Auth == "password" {
		_ = s.setDialPassword(h, o.Password)
	}
	client := ssh.NewClient(cc, chans, reqs)
	sess, err := openShell(client, o.Cols, o.Rows)
	if err != nil {
		_ = client.Close()
		return nil, err
	}
	_ = raw.SetDeadline(time.Time{}) // the shell is up: from here on keepAlive watches
	sess.keepAlive()
	return sess, nil
}

// userKeys are the user's own keys without a passphrase, in ~/.ssh.
func userKeys() []ssh.Signer {
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	var out []ssh.Signer
	for _, n := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
		b, err := os.ReadFile(filepath.Join(home, ".ssh", n))
		if err != nil {
			continue
		}
		if k, err := ssh.ParsePrivateKey(b); err == nil {
			out = append(out, k)
		}
	}
	return out
}

// Session is a shell on a terminal: what it prints is read, what is typed written. It is a
// terminal Conn: Resize tells the server the terminal's size.
type Session struct {
	client *ssh.Client
	sess   *ssh.Session
	stdin  io.WriteCloser
	out    *io.PipeReader

	closeOnce sync.Once
	done      chan struct{}
	exited    atomic.Bool // the shell ended by itself, rather than the connection (link.go)

	prev statsPrev // the last Stats sample, for rates (stats.go)
}

func openShell(client *ssh.Client, cols, rows int) (*Session, error) {
	sess, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 115200, ssh.TTY_OP_OSPEED: 115200}
	if err := sess.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		_ = sess.Close()
		return nil, err
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		_ = sess.Close()
		return nil, err
	}
	pr, pw := io.Pipe()
	sess.Stdout = pw
	sess.Stderr = pw
	_ = sess.Setenv("COLORTERM", "truecolor")
	if err := sess.Shell(); err != nil {
		_ = sess.Close()
		return nil, err
	}
	s := &Session{client: client, sess: sess, stdin: stdin, out: pr, done: make(chan struct{})}
	go func() {
		err := sess.Wait()
		// A shell that is killed (the server restarts) leaves a signal, not a status.
		var exit *ssh.ExitError
		if err == nil || errors.As(err, &exit) && exit.Signal() == "" {
			s.exited.Store(true)
		}
		if err == nil {
			err = io.EOF
		}
		_ = pw.CloseWithError(err)
		s.Close()
	}()
	return s, nil
}

// keepAlive pings the server every 30 seconds, so idle connections aren't dropped by NAT, and
// closes the session when the server stops answering.
func (s *Session) keepAlive() {
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-s.done:
				return
			case <-t.C:
				if !s.ping(20 * time.Second) {
					s.Close()
					return
				}
			}
		}
	}()
}

// ping reports whether the server answers within wait.
func (s *Session) ping(wait time.Duration) bool {
	ok := make(chan error, 1)
	go func() {
		_, _, err := s.client.SendRequest("keepalive@openssh.com", true, nil)
		ok <- err
	}()
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case err := <-ok:
		return err == nil
	case <-t.C:
		return false
	case <-s.done:
		return false
	}
}

func (s *Session) Read(p []byte) (int, error)  { return s.out.Read(p) }
func (s *Session) Write(p []byte) (int, error) { return s.stdin.Write(p) }

// Resize tells the server the terminal is cols × rows characters.
func (s *Session) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	return s.sess.WindowChange(rows, cols)
}

// Done is closed once the session ended.
func (s *Session) Done() <-chan struct{} { return s.done }

// Close ends the session and the connection.
func (s *Session) Close() error {
	s.closeOnce.Do(func() {
		close(s.done)
		_ = s.sess.Close()
		_ = s.client.Close()
		_ = s.out.Close()
	})
	return nil
}
