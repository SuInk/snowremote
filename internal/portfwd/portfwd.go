// Package portfwd carries TCP connections inside an SnowRemote connection, the way tailcat forwards a
// port: a connection to a port on the phone comes out at a port on the computer's loopback (a dev
// server at localhost:3000, say). Both ends run a Mux over the end-to-end encrypted channel; the
// phone opens streams, the computer dials them.
//
// Each stream has its own flow control: a side sends at most Window bytes the other hasn't yet
// written to its socket (PortAck returns the credit). So a big download can't fill the connection
// the picture and input share, and a slow socket on one end never stalls the other end's read loop.
package portfwd

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"

	"anyremote/internal/protocol"
)

const (
	// Window is how many unacknowledged bytes a stream may have in flight each way.
	Window = 256 << 10
	// Chunk is the most one PortData carries.
	Chunk = 16 << 10
	// MaxStreams caps the streams one connection may hold (a browser opens several per page).
	MaxStreams = 64
	// maxStreamID bounds the IDs the other side picks.
	maxStreamID = 64
	// openTimeout is how long the phone waits for the computer to answer an open.
	openTimeout = 10 * time.Second
	dialTimeout = 5 * time.Second
)

var (
	ErrClosed      = errors.New("port forwarding: connection closed")
	ErrTooMany     = errors.New("port forwarding: too many connections")
	ErrOpenTimeout = errors.New("port forwarding: the computer did not answer")
)

// Sender sends one control message to the other end.
type Sender func(t protocol.MessageType, payload any) error

// Dialer connects to a port on the computer, for a stream the phone opened.
type Dialer func(port int) (net.Conn, error)

// DialLoopback connects to the port on this machine's loopback, IPv4 then IPv6, and nothing else:
// forwarding reaches what the computer serves to itself, never other machines on its network.
func DialLoopback(port int) (net.Conn, error) {
	if port < 1 || port > 65535 {
		return nil, fmt.Errorf("端口 %d 不对", port)
	}
	p := strconv.Itoa(port)
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", p), dialTimeout)
	if err == nil {
		return conn, nil
	}
	if c6, err6 := net.DialTimeout("tcp", net.JoinHostPort("::1", p), dialTimeout); err6 == nil {
		return c6, nil
	}
	return nil, fmt.Errorf("电脑上的 %d 端口连不上（没有程序在监听？）", port)
}

// Mux is one end's streams over one connection.
type Mux struct {
	send Sender
	dial Dialer // nil on the phone's end: it opens streams, it doesn't take them

	mu      sync.Mutex
	streams map[string]*stream
	closed  bool
}

type stream struct {
	id   string
	conn net.Conn
	m    *Mux

	mu     sync.Mutex
	cond   *sync.Cond
	credit int      // bytes this end may still send
	queue  [][]byte // received, not yet written to conn
	queued int
	done   bool
	eof    bool // the other side closed: write what's queued, then close
	up     bool // the open was answered (or, on the computer, made): the stream is running

	opened chan string   // the open's answer ("" or why it failed), on the phone's end
	ended  chan struct{} // closed when the stream ends
	once   sync.Once
}

// New makes a Mux. dial is nil on the end that only opens streams.
func New(send Sender, dial Dialer) *Mux {
	return &Mux{send: send, dial: dial, streams: make(map[string]*stream)}
}

func (m *Mux) add(id string, conn net.Conn) (*stream, error) {
	s := &stream{id: id, conn: conn, m: m, credit: Window, opened: make(chan string, 1), ended: make(chan struct{})}
	s.cond = sync.NewCond(&s.mu)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}
	if len(m.streams) >= MaxStreams {
		return nil, ErrTooMany
	}
	if _, dup := m.streams[id]; dup {
		return nil, fmt.Errorf("port forwarding: stream %q already open", id)
	}
	m.streams[id] = s
	return s, nil
}

func (m *Mux) get(id string) *stream {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.streams[id]
}

// Count is how many streams are open.
func (m *Mux) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.streams)
}

// Open carries conn to port on the computer. It returns once the computer answered; the stream
// then runs until either side closes it, and the channel it returns closes when it has. conn is
// closed when Open fails.
func (m *Mux) Open(conn net.Conn, port int) (<-chan struct{}, error) {
	var b [8]byte
	_, _ = rand.Read(b[:])
	s, err := m.add(hex.EncodeToString(b[:]), conn)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := m.send(protocol.MsgPortOpen, protocol.PortOpen{StreamID: s.id, Port: port}); err != nil {
		s.close(false, "")
		return nil, err
	}
	select {
	case why := <-s.opened:
		if why != "" {
			s.close(false, "")
			return nil, errors.New(why)
		}
		s.mu.Lock()
		s.up = true
		s.mu.Unlock()
	case <-time.After(openTimeout):
		s.close(true, "timeout")
		return nil, ErrOpenTimeout
	}
	s.run()
	return s.ended, nil
}

// HandleOpen takes a stream the phone opened: it dials the port and answers.
func (m *Mux) HandleOpen(p protocol.PortOpen) {
	if m.dial == nil || p.StreamID == "" || len(p.StreamID) > maxStreamID {
		return
	}
	go func() {
		conn, err := m.dial(p.Port)
		if err != nil {
			_ = m.send(protocol.MsgPortOpened, protocol.PortOpened{StreamID: p.StreamID, Error: err.Error()})
			return
		}
		s, err := m.add(p.StreamID, conn)
		if err != nil {
			_ = conn.Close()
			_ = m.send(protocol.MsgPortOpened, protocol.PortOpened{StreamID: p.StreamID, Error: err.Error()})
			return
		}
		s.mu.Lock()
		s.up = true
		s.mu.Unlock()
		if err := m.send(protocol.MsgPortOpened, protocol.PortOpened{StreamID: p.StreamID}); err != nil {
			s.close(false, "")
			return
		}
		s.run()
	}()
}

// HandleOpened passes the computer's answer to the Open waiting for it.
func (m *Mux) HandleOpened(p protocol.PortOpened) {
	if s := m.get(p.StreamID); s != nil {
		select {
		case s.opened <- p.Error:
		default:
		}
	}
}

// HandleData queues bytes for the stream's socket. It never blocks the caller's read loop.
func (m *Mux) HandleData(p protocol.PortData) {
	s := m.get(p.StreamID)
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return
	}
	if len(p.Data) > Chunk || s.queued+len(p.Data) > Window { // the other end ignored the limits
		s.mu.Unlock()
		s.close(true, "flow control violated")
		return
	}
	s.queue = append(s.queue, p.Data)
	s.queued += len(p.Data)
	s.cond.Broadcast()
	s.mu.Unlock()
}

// HandleAck gives the stream back credit to send.
func (m *Mux) HandleAck(p protocol.PortAck) {
	s := m.get(p.StreamID)
	if s == nil || p.Bytes <= 0 {
		return
	}
	s.mu.Lock()
	s.credit = min(s.credit+p.Bytes, Window)
	s.cond.Broadcast()
	s.mu.Unlock()
}

// HandleClose ends a stream the other side closed. A plain close lets the bytes that came before it
// reach the socket first (a server that answers and hangs up); one with an error ends it at once.
func (m *Mux) HandleClose(p protocol.PortClose) {
	s := m.get(p.StreamID)
	if s == nil {
		return
	}
	s.mu.Lock()
	up := s.up
	if !up || p.Error == "" {
		s.eof = true
		s.cond.Broadcast()
	}
	s.mu.Unlock()
	switch {
	case !up: // still waiting for the open's answer: this is it
		select {
		case s.opened <- firstNonEmpty(p.Error, "closed"):
		default:
		}
		// When the answer had come, Open is about to start the stream (it may have read the answer
		// already, and won't read this one): eof, set above, drains and ends it.
	case p.Error != "":
		s.close(false, "")
	}
}

// Close ends every stream; the Mux takes no new ones.
func (m *Mux) Close() {
	m.mu.Lock()
	m.closed = true
	all := make([]*stream, 0, len(m.streams))
	for _, s := range m.streams {
		all = append(all, s)
	}
	m.mu.Unlock()
	for _, s := range all {
		select {
		case s.opened <- "closed":
		default:
		}
		s.close(false, "")
	}
}

func (s *stream) run() {
	go s.readLoop()
	go s.writeLoop()
}

// readLoop sends what the socket gives, as credit allows.
func (s *stream) readLoop() {
	buf := make([]byte, Chunk)
	for {
		n, err := s.conn.Read(buf)
		if n > 0 {
			s.mu.Lock()
			for s.credit < n && !s.done {
				s.cond.Wait()
			}
			if s.done {
				s.mu.Unlock()
				return
			}
			s.credit -= n
			s.mu.Unlock()
			data := make([]byte, n)
			copy(data, buf[:n])
			if s.m.send(protocol.MsgPortData, protocol.PortData{StreamID: s.id, Data: data}) != nil {
				s.close(false, "")
				return
			}
		}
		if err != nil {
			why := ""
			if !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
				why = err.Error()
			}
			s.close(true, why)
			return
		}
	}
}

// writeLoop writes what arrived to the socket and returns the credit.
func (s *stream) writeLoop() {
	for {
		s.mu.Lock()
		for len(s.queue) == 0 && !s.done && !s.eof {
			s.cond.Wait()
		}
		if s.done {
			s.mu.Unlock()
			return
		}
		if len(s.queue) == 0 { // eof, and everything written
			s.mu.Unlock()
			s.close(false, "")
			return
		}
		data := s.queue[0]
		s.queue = s.queue[1:]
		s.mu.Unlock()

		if _, err := s.conn.Write(data); err != nil {
			s.close(true, err.Error())
			return
		}
		s.mu.Lock()
		s.queued -= len(data)
		s.mu.Unlock()
		if s.m.send(protocol.MsgPortAck, protocol.PortAck{StreamID: s.id, Bytes: len(data)}) != nil {
			s.close(false, "")
			return
		}
	}
}

// close ends the stream once; notify tells the other end.
func (s *stream) close(notify bool, why string) {
	s.once.Do(func() {
		s.m.mu.Lock()
		if s.m.streams[s.id] == s {
			delete(s.m.streams, s.id)
		}
		s.m.mu.Unlock()
		s.mu.Lock()
		s.done = true
		s.queue, s.queued = nil, 0
		s.cond.Broadcast()
		s.mu.Unlock()
		_ = s.conn.Close()
		close(s.ended)
		if notify {
			_ = s.m.send(protocol.MsgPortClose, protocol.PortClose{StreamID: s.id, Error: why})
		}
	})
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
