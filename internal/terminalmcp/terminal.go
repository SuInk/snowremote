package terminalmcp

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"
	"unicode/utf8"

	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
	"anyremote/internal/sshconn"
)

const (
	bufferSize = 256 << 10
	readSize   = 16 << 10
)

// A slow reader must never block an SSH stream or the SnowRemote control loop.
type terminal struct {
	target     target
	writeMu    sync.Mutex
	send       func([]byte) error
	disconnect func() error

	mu      sync.Mutex
	data    []byte
	dropped bool
	ended   bool
	reason  string
	changed chan struct{}
}

type output struct {
	Text      string `json:"text"`
	More      bool   `json:"more"`
	Truncated bool   `json:"truncated"`
	Closed    bool   `json:"closed"`
	Reason    string `json:"reason,omitempty"`
}

func newTerminal() *terminal { return &terminal{changed: make(chan struct{}, 1)} }

func (t *terminal) finish(reason string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.ended {
		t.ended, t.reason = true, reason
		close(t.changed)
	}
}

func (t *terminal) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ended {
		return 0, io.ErrClosedPipe
	}
	n := len(p)
	if len(t.data)+n > bufferSize {
		t.dropped = true
		if n >= bufferSize {
			t.data = nil
			p = p[n-bufferSize:]
		} else {
			t.data = t.data[len(t.data)+n-bufferSize:]
		}
	}
	t.data = append(t.data, p...)
	select {
	case t.changed <- struct{}{}:
	default:
	}
	return n, nil
}

func (t *terminal) read(ctx context.Context, wait time.Duration) (output, error) {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		t.mu.Lock()
		n := min(len(t.data), readSize)
		// Keep a split UTF-8 character for the next chunk.
		if n > 0 && (n < len(t.data) || !t.ended) {
			start := n - 1
			for start > 0 && n-start < utf8.UTFMax && !utf8.RuneStart(t.data[start]) {
				start--
			}
			if !utf8.FullRune(t.data[start:n]) {
				n = start
			}
		}
		if n > 0 || t.ended || wait == 0 {
			out := output{Text: string(t.data[:n]), More: n < len(t.data), Truncated: t.dropped, Closed: t.ended, Reason: t.reason}
			t.data = t.data[n:]
			t.dropped = false
			t.mu.Unlock()
			return out, nil
		}
		t.mu.Unlock()
		select {
		case <-t.changed:
		case <-timer.C:
			wait = 0
		case <-ctx.Done():
			return output{}, ctx.Err()
		}
	}
}

func (c config) connect(ctx context.Context, dst target, cb clientconn.Callbacks) (*clientconn.Client, protocol.StateSnapshot, error) {
	opts := clientconn.ConnectOptions{
		Context: ctx, Endpoint: dst.endpoint, Store: c.store, ExpectedHostID: dst.hostID,
		ForceTCP: true, Callbacks: cb, DialTimeout: 10 * time.Second,
	}
	if opts.Endpoint == "" {
		updates, stop := c.scanner.Subscribe()
		defer stop()
		for {
			for _, h := range c.scanner.List() {
				if h.Host.HostID == dst.hostID {
					opts.Endpoint, opts.Prepared = clientconn.RaceTransport(ctx, append([]string{h.Endpoint}, h.Others...), clientconn.RaceOptions{ExpectedHostID: dst.hostID, Store: c.store})
					return clientconn.Connect(opts)
				}
			}
			select {
			case <-updates:
			case <-ctx.Done():
				return nil, protocol.StateSnapshot{}, errors.New("device not discovered, specify -host ID=host:port")
			}
		}
	}
	return clientconn.Connect(opts)
}

func (c config) openSSH(ctx context.Context, dst target) (*terminal, error) {
	opts := sshconn.Options{UserKeys: true, Cols: 120, Rows: 36}
	// Pass the saved password explicitly so a failed login cannot remove the
	// desktop app's saved password or overwrite concurrent credential edits.
	if h := dst.sshHost; h.Auth == "password" {
		opts.Password, _ = c.ssh.Password(h.ID)
		if opts.Password == "" {
			return nil, sshconn.ErrNeedPassword
		}
	}
	s, err := c.ssh.Dial(ctx, dst.sshHost, opts)
	if err != nil {
		return nil, err
	}
	t := newTerminal()
	t.disconnect = s.Close
	t.send = func(p []byte) error {
		n, err := s.Write(p)
		if err == nil && n != len(p) {
			return io.ErrShortWrite
		}
		return err
	}
	go func() {
		_, _ = io.Copy(t, s)
		t.finish("SSH session ended")
		_ = s.Close()
	}()
	return t, nil
}

func (c config) openHost(ctx context.Context, dst target, id string) (*terminal, string, error) {
	t := newTerminal()
	var sessionMu sync.Mutex
	cli, snap, err := c.connect(ctx, dst, clientconn.Callbacks{
		OnDisconnect: func(error) { t.finish("device disconnected") },
		OnTermExit: func(n protocol.TermExitNotice) {
			sessionMu.Lock()
			defer sessionMu.Unlock()
			if n.SessionID == id {
				t.finish("terminal exited")
			}
		},
		OnError: func(code, msg string) {
			if code == "term_not_found" {
				t.finish(msg)
			}
		},
	})
	if err != nil {
		return nil, "", err
	}
	if id == "" {
		created, err := cli.CreateShell(ctx)
		if err != nil {
			_ = cli.Close()
			return nil, "", err
		}
		sessionMu.Lock()
		id = created
		sessionMu.Unlock()
	} else {
		found := false
		for _, s := range snap.Sessions {
			if s.SessionID == id && s.Running {
				found = true
				break
			}
		}
		if !found {
			_ = cli.Close()
			return nil, "", errors.New("no running terminal with that session_id")
		}
	}
	if err := cli.WatchTerm(id, func(p []byte) { _, _ = t.Write(p) }); err != nil {
		_ = cli.Close()
		return nil, "", err
	}
	t.disconnect = cli.Close
	t.send = func(p []byte) error { return cli.SendTermInput(id, p) }
	return t, id, nil
}
