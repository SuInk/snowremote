package ptymgr

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"anyremote/internal/protocol"
)

const defaultRingCapacity = 1024 * 1024 // 1 MiB scrollback / screen state buffer per CLI session

// ringBuffer stores the most recent terminal output bytes so reconnecting mobile/desktop
// clients immediately recover recent screen output without killing the running CLI process.
type ringBuffer struct {
	buf  []byte
	size int
	head int
	full bool
}

func newRingBuffer(capacity int) *ringBuffer {
	return &ringBuffer{
		buf:  make([]byte, capacity),
		size: capacity,
	}
}

func (r *ringBuffer) Write(p []byte) {
	if len(p) >= r.size {
		copy(r.buf, p[len(p)-r.size:])
		r.head = 0
		r.full = true
		return
	}
	remain := r.size - r.head
	if len(p) <= remain {
		copy(r.buf[r.head:], p)
		r.head += len(p)
		if r.head == r.size {
			r.head = 0
			r.full = true
		}
		return
	}
	copy(r.buf[r.head:], p[:remain])
	copy(r.buf[0:], p[remain:])
	r.head = len(p) - remain
	r.full = true
}

// Tail is the last n bytes written (fewer if there aren't as many).
func (r *ringBuffer) Tail(n int) []byte {
	all := r.head
	if r.full {
		all = r.size
	}
	if n > all {
		n = all
	}
	out := make([]byte, n)
	start := r.head - n
	if start >= 0 {
		copy(out, r.buf[start:r.head])
		return out
	}
	k := copy(out, r.buf[r.size+start:])
	copy(out[k:], r.buf[:r.head])
	return out
}

func (r *ringBuffer) Snapshot() []byte {
	if !r.full {
		out := make([]byte, r.head)
		copy(out, r.buf[:r.head])
		return out
	}
	out := make([]byte, r.size)
	n := copy(out, r.buf[r.head:])
	copy(out[n:], r.buf[:r.head])
	return out
}

// ptyBackend abstracts Unix PTYs and Windows ConPTY pseudo-consoles.
type ptyBackend interface {
	io.ReadWriteCloser
	Resize(cols, rows uint16) error
	Wait() int
	Kill() error
	// Foreground tells what runs in front of the terminal.
	Foreground() foreground
	// ForegroundID identifies it as Foreground does, cheaply.
	ForegroundID() int
}

// foreground is what runs in front of a terminal, as far as the system tells.
type foreground struct {
	id       int  // its process group; 0 when that isn't known
	agent    bool // a known AI agent's CLI
	remote   bool // ssh, tmux and the like, where an agent may run on the far end
	atPrompt bool // nothing: the shell waits for a command
}

// Session represents a persistent pseudo-terminal session decoupled from network connections.
type Session struct {
	mu        sync.Mutex
	info      protocol.TermSessionInfo
	pty       ptyBackend
	ring      *ringBuffer
	subs      map[uint64]chan []byte
	sizes     map[uint64][2]uint16 // each attached device's screen, cols × rows
	nextSubID uint64
	done      chan struct{}
	onExit    func(sessionID string, code int)
	codex     *codexServer // Codex's app server behind the screen, which takes speech; nil without
	screen    *vtScreen    // what the terminal shows
	watch     agentWatch
	lastInput time.Time
	replying  atomic.Bool
}

func (s *Session) Info() protocol.TermSessionInfo {
	s.mu.Lock()
	pty := s.pty
	running := s.info.Running
	s.mu.Unlock()
	var front foreground
	if running && pty != nil {
		front = pty.Foreground() // asks the system: not with the lock held
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := s.info
	cp.Clients = len(s.subs)
	if cp.Running {
		agent := (cp.PresetID != "" && cp.PresetID != "shell") || isAgentCommand(cp.Command)
		if agent {
			front.atPrompt = false
		}
		agent = agent || front.agent
		cp.AIStatus = s.watch.update(s.screen, front, agent, s.lastInput)
		cp.AtPrompt = s.watch.atPrompt
		cp.Voice = voiceMode(s.codex, agent || s.watch.agent || front.remote && cp.AIStatus != "" && !cp.AtPrompt)
	}
	return cp
}

// Running reports whether its program still runs, without asking the system as Info does.
func (s *Session) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.info.Running
}

func (s *Session) WriteInput(data []byte) error {
	s.mu.Lock()
	pty := s.pty
	running := s.info.Running
	s.lastInput = time.Now()
	s.mu.Unlock()
	if !running || pty == nil {
		return errors.New("terminal session is not running")
	}
	_, err := pty.Write(data)
	return err
}

func (s *Session) Resize(cols, rows uint16) error {
	if cols == 0 || rows == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.info.Cols = cols
	s.info.Rows = rows
	s.screen.resize(int(cols), int(rows))
	if s.pty == nil || !s.info.Running {
		return nil
	}
	return s.pty.Resize(cols, rows)
}

// Subscribe attaches a client, atomically returning the buffered scrollback and a live channel.
// Several devices can be attached at once: the terminal takes the smallest of their sizes (as
// tmux does), so its lines fit every screen; resize tells it this device's size changed.
func (s *Session) Subscribe(cols, rows uint16) (backlog []byte, ch <-chan []byte, resize func(cols, rows uint16), unsubscribe func()) {
	s.mu.Lock()
	backlog = s.ring.Snapshot()
	subCh := make(chan []byte, 512)
	id := atomic.AddUint64(&s.nextSubID, 1)
	s.subs[id] = subCh
	if s.sizes == nil {
		s.sizes = map[uint64][2]uint16{}
	}
	if cols > 0 && rows > 0 {
		s.sizes[id] = [2]uint16{cols, rows}
	}
	s.mu.Unlock()
	s.fitToDevices()

	resize = func(cols, rows uint16) {
		if cols == 0 || rows == 0 {
			return
		}
		s.mu.Lock()
		if _, ok := s.subs[id]; ok {
			s.sizes[id] = [2]uint16{cols, rows}
		}
		s.mu.Unlock()
		s.fitToDevices()
	}
	var once sync.Once
	unsub := func() {
		once.Do(func() {
			s.mu.Lock()
			if c, ok := s.subs[id]; ok {
				delete(s.subs, id)
				close(c)
			}
			delete(s.sizes, id)
			s.mu.Unlock()
			s.fitToDevices() // a smaller device left: the others get their room back
		})
	}
	return backlog, subCh, resize, unsub
}

// fitToDevices sizes the terminal to the smallest attached device.
func (s *Session) fitToDevices() {
	s.mu.Lock()
	var cols, rows uint16
	for _, sz := range s.sizes {
		if cols == 0 || sz[0] < cols {
			cols = sz[0]
		}
		if rows == 0 || sz[1] < rows {
			rows = sz[1]
		}
	}
	same := cols == s.info.Cols && rows == s.info.Rows
	s.mu.Unlock()
	if cols > 0 && rows > 0 && !same {
		_ = s.Resize(cols, rows)
	}
}

func (s *Session) Kill() error {
	s.mu.Lock()
	pty := s.pty
	s.mu.Unlock()
	if pty != nil {
		return pty.Kill()
	}
	return nil
}

func (s *Session) readLoop() {
	buf := make([]byte, 16*1024)
	pty := s.pty
	for {
		n, err := pty.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])

			s.mu.Lock()
			s.screen.Write(chunk)
			probed := s.screen.probed
			s.screen.probed = false
			s.ring.Write(chunk)
			for _, ch := range s.subs {
				select {
				case ch <- chunk:
				default:
					// Slow subscriber: drop oldest item and push latest so UI never stalls PTY.
					select {
					case <-ch:
					default:
					}
					select {
					case ch <- chunk:
					default:
					}
				}
			}
			s.mu.Unlock()
			// Not from here: a program that doesn't read its input must not hold up its output.
			if probed && s.replying.CompareAndSwap(false, true) {
				go func() {
					_, _ = pty.Write([]byte(programReply))
					s.replying.Store(false)
				}()
			}
		}
		if err != nil {
			break
		}
	}

	exitCode := s.pty.Wait()

	s.mu.Lock()
	s.info.Running = false
	s.info.ExitCode = exitCode
	if s.pty != nil {
		_ = s.pty.Close()
		s.pty = nil
	}
	codex := s.codex
	s.codex = nil
	onExit := s.onExit
	sid := s.info.SessionID
	s.mu.Unlock()
	close(s.done)
	if codex != nil {
		codex.Close()
	}

	if onExit != nil {
		onExit(sid, exitCode)
	}
}

// Manager maintains all active and recently exited headless CLI sessions on the Host.
type Manager struct {
	mu       sync.RWMutex
	sessions map[string]*Session
	seq      uint64
	onExit   func(sessionID string, exitCode int)
}

func NewManager(onExit func(sessionID string, exitCode int)) *Manager {
	return &Manager{
		sessions: make(map[string]*Session),
		onExit:   onExit,
	}
}

func (m *Manager) Create(req protocol.TermCreateRequest, resolvedCommand string) (*Session, error) {
	cmdPath := resolvedCommand
	args := req.Args
	if cmdPath == "" {
		cmdPath = req.Command
	}
	if cmdPath == "" {
		cmdPath, args = defaultUserShellArgs()
	}

	cwd := req.Cwd
	if cwd == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			cwd = home
		} else {
			cwd = "."
		}
	}

	cols := req.Cols
	rows := req.Rows
	if cols == 0 {
		cols = 120
	}
	if rows == 0 {
		rows = 36
	}

	command := strings.TrimSpace(cmdPath + " " + strings.Join(args, " "))
	var codex *codexServer
	if req.PresetID == "codex" && resolvedCommand != "" && len(args) == 0 {
		var err error
		if codex, err = startCodexServer(cmdPath, cwd); err == nil {
			args = []string{"--remote", "unix://" + codex.sock}
		} // else it runs plainly, and speech goes to it as text
	}

	backend, err := ptyStart(cmdPath, args, cwd, enrichedEnv(), cols, rows)
	if err != nil {
		if codex != nil {
			codex.Close()
		}
		return nil, fmt.Errorf("start pty (%s): %w", cmdPath, err)
	}

	idx := atomic.AddUint64(&m.seq, 1)
	sid := fmt.Sprintf("pty-%d", idx)
	title := req.Title
	if title == "" {
		title = fmt.Sprintf("%s (%s)", filepath.Base(cmdPath), filepath.Base(cwd))
	}

	sess := &Session{
		info: protocol.TermSessionInfo{
			SessionID: sid,
			PresetID:  req.PresetID,
			Title:     title,
			Command:   command,
			Cwd:       cwd,
			Cols:      cols,
			Rows:      rows,
			Running:   true,
			CreatedAt: time.Now().Unix(),
		},
		pty:    backend,
		ring:   newRingBuffer(defaultRingCapacity),
		subs:   make(map[uint64]chan []byte),
		done:   make(chan struct{}),
		onExit: m.onExit,
		codex:  codex,
		screen: newVTScreen(int(cols), int(rows)),
	}
	sess.screen.foreground = backend.ForegroundID

	m.mu.Lock()
	m.sessions[sid] = sess
	m.mu.Unlock()

	go sess.readLoop()
	return sess, nil
}

func (m *Manager) Get(sessionID string) (*Session, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.sessions[sessionID]
	return s, ok
}

func (m *Manager) Kill(sessionID string) error {
	m.mu.Lock()
	s, ok := m.sessions[sessionID]
	if ok {
		delete(m.sessions, sessionID)
	}
	m.mu.Unlock()
	if !ok {
		return errors.New("session not found")
	}
	return s.Kill()
}

func (m *Manager) List() []protocol.TermSessionInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]protocol.TermSessionInfo, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, s.Info())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt < out[j].CreatedAt
		}
		return out[i].SessionID < out[j].SessionID // made in the same second: one order, for the phone's tabs
	})
	return out
}

func (m *Manager) CloseAll() {
	m.mu.Lock()
	list := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	m.sessions = make(map[string]*Session)
	m.mu.Unlock()
	for _, s := range list {
		_ = s.Kill()
	}
}

func defaultUserShellArgs() (string, []string) {
	if runtime.GOOS == "windows" {
		for _, sh := range []string{"pwsh.exe", "powershell.exe"} {
			if lp, err := exec.LookPath(sh); err == nil && lp != "" {
				return lp, []string{"-NoLogo"}
			}
		}
		if cs := os.Getenv("COMSPEC"); cs != "" {
			return cs, nil
		}
		return "cmd.exe", nil
	}
	return defaultUserShell(), []string{"-l"}
}

func defaultUserShell() string {
	if sh := os.Getenv("SHELL"); sh != "" {
		return sh
	}
	for _, sh := range []string{"/bin/zsh", "/usr/bin/zsh", "/bin/bash", "/usr/bin/bash"} {
		if _, err := os.Stat(sh); err == nil {
			return sh
		}
	}
	return "/bin/sh"
}

func enrichedEnv() []string {
	home, _ := os.UserHomeDir()
	var extraPaths []string
	if runtime.GOOS == "windows" {
		appData := os.Getenv("APPDATA")
		localAppData := os.Getenv("LOCALAPPDATA")
		extraPaths = []string{
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".claude", "local"),
			filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, ".cargo", "bin"),
			filepath.Join(home, "go", "bin"),
			filepath.Join(home, ".volta", "bin"),
		}
		if appData != "" {
			extraPaths = append(extraPaths, filepath.Join(appData, "npm"))
		}
		if localAppData != "" {
			extraPaths = append(extraPaths,
				filepath.Join(localAppData, "Programs", "cursor", "resources", "app", "bin"),
				filepath.Join(localAppData, "Programs", "Microsoft VS Code", "bin"),
				filepath.Join(localAppData, "Programs", "Antigravity", "resources", "app", "bin"),
				filepath.Join(localAppData, "Programs", "Windsurf", "resources", "app", "bin"),
			)
		}
	} else {
		extraPaths = []string{
			"/opt/homebrew/bin",
			"/usr/local/bin",
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".npm-global", "bin"),
			filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, ".cargo", "bin"),
			filepath.Join(home, "go", "bin"),
			"/snap/bin",
			"/Applications/ChatGPT.app/Contents/Resources/codex-cli/bin",
			"/Applications/Codex.app/Contents/Resources/codex-cli/bin",
			"/Applications/Antigravity.app/Contents/Resources/app/bin",
		}
	}

	envMap := map[string]string{}
	pathKey := "PATH"
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			if strings.EqualFold(k, "PATH") {
				pathKey = k
			}
			envMap[k] = v
		}
	}
	curPath := envMap[pathKey]
	pathParts := append(extraPaths, curPath)
	envMap[pathKey] = strings.Join(pathParts, string(os.PathListSeparator))
	envMap["TERM"] = "xterm-256color"
	envMap["COLORTERM"] = "truecolor"
	if runtime.GOOS != "windows" && envMap["LANG"] == "" {
		envMap["LANG"] = "en_US.UTF-8"
	}

	out := make([]string, 0, len(envMap))
	for k, v := range envMap {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

// encodeUTF16EnvBlock builds a double-NUL-terminated UTF-16 environment block for Windows CreateProcessW.
func encodeUTF16EnvBlock(env []string) []uint16 {
	sorted := make([]string, 0, len(env))
	for _, kv := range env {
		if kv != "" && !strings.ContainsRune(kv, 0) {
			sorted = append(sorted, kv)
		}
	}
	sort.Slice(sorted, func(i, j int) bool {
		ki, _, _ := strings.Cut(sorted[i], "=")
		kj, _, _ := strings.Cut(sorted[j], "=")
		return strings.ToUpper(ki) < strings.ToUpper(kj)
	})
	var block []uint16
	for _, kv := range sorted {
		for _, r := range kv {
			if r <= 0xFFFF {
				block = append(block, uint16(r))
			} else {
				r -= 0x10000
				block = append(block, 0xD800+uint16((r>>10)&0x3FF), 0xDC00+uint16(r&0x3FF))
			}
		}
		block = append(block, 0)
	}
	block = append(block, 0)
	return block
}
