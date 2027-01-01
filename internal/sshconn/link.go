package sshconn

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

// Link is a server's terminal that comes back by itself when the connection drops: the terminal
// showing it, with what it printed before, stays, and a new shell goes on in it. What ran in the old
// shell is gone (unless it was in tmux or screen). It ends when the shell exits, when the server
// can't be reached for some minutes, or when it turns the sign-in down.
//
// Like Session it is a terminal Conn. What is typed while there is no connection is dropped.
type Link struct {
	dial    func(ctx context.Context, cols, rows int) (*Session, error)
	onState func(LinkState)
	texts   LinkTexts

	ctx    context.Context
	cancel context.CancelFunc
	out    *io.PipeReader
	in     *io.PipeWriter
	wake   chan struct{}
	done   chan struct{}

	mu         sync.Mutex
	sess       *Session
	down       bool // between two connections
	cols, rows int
}

// Phases of a Link.
const (
	LinkOpen         = "open"
	LinkReconnecting = "reconnecting"
	LinkClosed       = "closed"
)

// LinkState is what a Link's onState hears.
type LinkState struct {
	Phase   string
	Attempt int   // which try is next or under way, from 1, while reconnecting
	Err     error // why it closed; nil when the shell exited or Close was called
}

// LinkTexts are the lines a Link prints in the terminal, in the user's language.
type LinkTexts struct{ Lost, Back string }

// linkDelays are the pauses before the tries to reconnect; the last one goes on until linkTries.
var linkDelays = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second}

const (
	// linkTries is about five minutes of trying. It counts tries rather than time, so a phone's app
	// that is suspended or a Mac that sleeps goes on where it was.
	linkTries = 22
	// linkSteady is how long a connection lasts to count as one: a server that hangs up at once is
	// not tried forever.
	linkSteady = 10 * time.Second
	// linkPing is how long Wake waits for the server's answer.
	linkPing = 5 * time.Second
)

// linkReset puts a terminal back after a program that had it is gone: the main screen, no mouse
// reports, no bracketed paste, a cursor. The cursor is saved first, as leaving the alternate screen
// restores the saved one, also on the main screen.
const linkReset = "\x1b7\x1b[?1049l" +
	"\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1005l\x1b[?1006l\x1b[?1015l" +
	"\x1b[?1004l\x1b[?2004l\x1b[?1l\x1b>\x1b[?25h\x1b[0m"

// DialLink is Dial with a terminal that reconnects. The first connection is made before it returns,
// with Dial's errors; onState then hears every change, one after another. A password in o stays in
// memory as long as the Link is open.
func (s *Store) DialLink(ctx context.Context, h Host, o Options, texts LinkTexts, onState func(LinkState)) (*Link, error) {
	first, err := s.Dial(ctx, h, o)
	if err != nil {
		return nil, err
	}
	o.Trust, o.Remember = "", false // the server is known by now
	return newLink(first, o.Cols, o.Rows, texts, onState, func(ctx context.Context, cols, rows int) (*Session, error) {
		o := o
		o.Cols, o.Rows = cols, rows
		return s.Dial(ctx, h, o)
	}), nil
}

func newLink(first *Session, cols, rows int, texts LinkTexts, onState func(LinkState), dial func(context.Context, int, int) (*Session, error)) *Link {
	if onState == nil {
		onState = func(LinkState) {}
	}
	l := &Link{dial: dial, onState: onState, texts: texts, sess: first, cols: cols, rows: rows,
		wake: make(chan struct{}, 1), done: make(chan struct{})}
	l.ctx, l.cancel = context.WithCancel(context.Background())
	l.out, l.in = io.Pipe()
	go l.run(first)
	return l
}

func (l *Link) run(s *Session) {
	tries := 0
	var end error
	for {
		since := time.Now()
		_, _ = io.Copy(l.in, s)
		_ = s.Close()
		if l.ctx.Err() != nil || s.exited.Load() {
			break
		}
		if time.Since(since) >= linkSteady {
			tries = 0
		}
		l.mu.Lock()
		l.down = true
		l.mu.Unlock()
		l.print(linkReset, l.texts.Lost)
		if s, end = l.again(&tries); s == nil {
			break
		}
		l.print("", l.texts.Back)
		l.onState(LinkState{Phase: LinkOpen})
	}
	if l.ctx.Err() != nil {
		end = nil
	}
	l.cancel()
	_ = l.in.Close()
	close(l.done)
	l.onState(LinkState{Phase: LinkClosed, Err: end})
}

// again dials until it works, or returns why it gave up.
func (l *Link) again(tries *int) (*Session, error) {
	select {
	case <-l.wake: // meant for an outage before
	default:
	}
	var last error
	for *tries < linkTries {
		pause := time.NewTimer(linkDelays[min(*tries, len(linkDelays)-1)])
		*tries++
		l.onState(LinkState{Phase: LinkReconnecting, Attempt: *tries})
		select {
		case <-pause.C:
		case <-l.wake:
			*tries = 1 // the user is here: try as long again
		case <-l.ctx.Done():
		}
		pause.Stop()
		if l.ctx.Err() != nil {
			return nil, nil
		}
		l.mu.Lock()
		cols, rows := l.cols, l.rows
		l.mu.Unlock()
		s, err := l.dial(l.ctx, cols, rows)
		if err != nil {
			if last = err; !retryable(err) {
				return nil, err
			}
			continue
		}
		l.mu.Lock()
		if l.ctx.Err() != nil {
			l.mu.Unlock()
			_ = s.Close()
			return nil, nil
		}
		l.sess, l.down = s, false
		if l.cols != cols || l.rows != rows { // resized while dialing
			_ = s.Resize(l.cols, l.rows)
		}
		l.mu.Unlock()
		return s, nil
	}
	return nil, last
}

// retryable: err is the network's, or a server that isn't up; not a sign-in or a host key the user
// has to look at.
func retryable(err error) bool {
	var unknown *UnknownHostError
	var changed *HostKeyChangedError
	return !errors.Is(err, ErrAuth) && !errors.Is(err, ErrNeedPassword) && !errors.As(err, &unknown) && !errors.As(err, &changed)
}

// print puts a dim line of the app's own in the terminal.
func (l *Link) print(before, line string) {
	if line != "" {
		line = "\r\n\x1b[2m" + line + "\x1b[0m\r\n"
	}
	_, _ = io.WriteString(l.in, before+line)
}

func (l *Link) Read(p []byte) (int, error) { return l.out.Read(p) }

func (l *Link) Write(p []byte) (int, error) {
	l.mu.Lock()
	s, down := l.sess, l.down
	l.mu.Unlock()
	if l.ctx.Err() != nil {
		return 0, io.ErrClosedPipe
	}
	if !down {
		_, _ = s.Write(p) // an error here is a connection about to be made again
	}
	return len(p), nil
}

// Resize tells the server the terminal is cols × rows characters, and the ones after it.
func (l *Link) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	l.mu.Lock()
	l.cols, l.rows = cols, rows
	s, down := l.sess, l.down
	l.mu.Unlock()
	if !down {
		_ = s.Resize(cols, rows)
	}
	return nil
}

// Stats reads the server's usage, as Session.Stats.
func (l *Link) Stats() Stats {
	l.mu.Lock()
	s := l.sess
	l.mu.Unlock()
	return s.Stats()
}

// InstallPublicKey installs pubKey into the remote server's authorized_keys over the active session.
func (l *Link) InstallPublicKey(pubKey string) (InstallKeyResult, error) {
	l.mu.Lock()
	s, down := l.sess, l.down
	l.mu.Unlock()
	if down || s == nil {
		return InstallKeyResult{}, errors.New("连接已断开")
	}
	return s.InstallPublicKey(pubKey)
}

// Wake is for when the user is back (the app comes to the front, or they ask to try now): the next
// try is made at once, and a connection that looks open is checked, as one may have died unnoticed.
func (l *Link) Wake() {
	l.mu.Lock()
	s, down := l.sess, l.down
	l.mu.Unlock()
	if down {
		select {
		case l.wake <- struct{}{}:
		default:
		}
		return
	}
	go func() {
		if !s.ping(linkPing) {
			_ = s.Close()
		}
	}()
}

// Done is closed once the Link ended for good.
func (l *Link) Done() <-chan struct{} { return l.done }

// Close ends the terminal, and any try to reconnect.
func (l *Link) Close() error {
	l.cancel()
	l.mu.Lock()
	s := l.sess
	l.mu.Unlock()
	_ = l.out.Close()
	return s.Close()
}
