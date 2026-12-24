package portfwd

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"anyremote/internal/protocol"
)

// link connects two Muxes the way a WebSocket does: messages arrive in order, one at a time, after a
// JSON round trip. It counts the bytes of PortData in flight to check flow control.
type link struct {
	mu       sync.Mutex
	inFlight map[string]int // PortData bytes sent and not yet acked, per direction+stream
	maxSeen  int
}

func (l *link) pipe(to func() *Mux, dir string) Sender {
	q := make(chan protocol.Envelope, 4096)
	go func() {
		for env := range q {
			m := to()
			switch env.Type {
			case protocol.MsgPortOpen:
				var p protocol.PortOpen
				_ = json.Unmarshal(env.Payload, &p)
				m.HandleOpen(p)
			case protocol.MsgPortOpened:
				var p protocol.PortOpened
				_ = json.Unmarshal(env.Payload, &p)
				m.HandleOpened(p)
			case protocol.MsgPortData:
				var p protocol.PortData
				_ = json.Unmarshal(env.Payload, &p)
				m.HandleData(p)
			case protocol.MsgPortAck:
				var p protocol.PortAck
				_ = json.Unmarshal(env.Payload, &p)
				m.HandleAck(p)
			case protocol.MsgPortClose:
				var p protocol.PortClose
				_ = json.Unmarshal(env.Payload, &p)
				m.HandleClose(p)
			}
		}
	}()
	return func(t protocol.MessageType, payload any) error {
		env, err := protocol.NewEnvelope(t, "", payload)
		if err != nil {
			return err
		}
		l.mu.Lock()
		switch p := payload.(type) {
		case protocol.PortData:
			k := dir + p.StreamID
			l.inFlight[k] += len(p.Data)
			l.maxSeen = max(l.maxSeen, l.inFlight[k])
		case protocol.PortAck:
			other := "phone"
			if dir == "phone" {
				other = "computer"
			}
			l.inFlight[other+p.StreamID] -= p.Bytes
		}
		l.mu.Unlock()
		q <- env
		return nil
	}
}

// pair makes a phone Mux and a computer Mux that dials with dial.
func pair(t *testing.T, dial Dialer) (phone, computer *Mux, l *link) {
	t.Helper()
	l = &link{inFlight: map[string]int{}}
	phone = New(l.pipe(func() *Mux { return computer }, "phone"), nil)
	computer = New(l.pipe(func() *Mux { return phone }, "computer"), dial)
	t.Cleanup(func() { phone.Close(); computer.Close() })
	return phone, computer, l
}

// echoServer listens on loopback and echoes every connection.
func echoServer(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestForwardedConnectionCarriesBytesBothWays(t *testing.T) {
	port := echoServer(t)
	phone, computer, l := pair(t, DialLoopback)

	app, mine := net.Pipe() // app: what the phone's browser holds; mine: what the Mux carries
	ended, err := phone.Open(mine, port)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	// 3 MB, well past the window, both ways at once.
	want := make([]byte, 3<<20)
	_, _ = rand.Read(want)
	go func() { _, _ = app.Write(want) }()
	got := make([]byte, len(want))
	_ = app.SetReadDeadline(time.Now().Add(20 * time.Second))
	if _, err := io.ReadFull(app, got); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("echoed bytes differ")
	}
	l.mu.Lock()
	peak := l.maxSeen
	l.mu.Unlock()
	if peak > Window {
		t.Fatalf("%d bytes in flight, more than the %d window", peak, Window)
	}
	if computer.Count() != 1 {
		t.Fatalf("computer streams: %d, want 1", computer.Count())
	}

	// Closing on the phone ends it on the computer too.
	_ = app.Close()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("stream didn't end after the app closed")
	}
	deadline := time.Now().Add(5 * time.Second)
	for computer.Count() != 0 || phone.Count() != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("streams left: phone %d, computer %d", phone.Count(), computer.Count())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestOpenToClosedPortFails(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close() // nothing listens there now
	phone, _, _ := pair(t, DialLoopback)

	_, mine := net.Pipe()
	_, err := phone.Open(mine, port)
	if err == nil || !strings.Contains(err.Error(), "连不上") {
		t.Fatalf("Open to a closed port: %v", err)
	}
	if phone.Count() != 0 {
		t.Fatalf("phone kept %d streams", phone.Count())
	}
}

func TestComputerClosingEndsStreamOnPhone(t *testing.T) {
	// A server that answers once and hangs up, like an HTTP/1.0 response.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		_, _ = c.Write([]byte("hello from the computer"))
		_ = c.Close()
	}()
	phone, _, _ := pair(t, DialLoopback)
	app, mine := net.Pipe()
	ended, err := phone.Open(mine, ln.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	_ = app.SetReadDeadline(time.Now().Add(5 * time.Second))
	got, _ := io.ReadAll(app)
	if string(got) != "hello from the computer" {
		t.Fatalf("got %q", got)
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("stream didn't end after the computer closed")
	}
}

// The computer's close can come right after Open read the answer, before the stream runs: it must
// still end the stream.
func TestCloseBetweenAnswerAndStart(t *testing.T) {
	m := New(func(protocol.MessageType, any) error { return nil }, nil)
	_, mine := net.Pipe()
	s, err := m.add("s", mine)
	if err != nil {
		t.Fatal(err)
	}
	m.HandleOpened(protocol.PortOpened{StreamID: "s"})
	if why := <-s.opened; why != "" {
		t.Fatalf("the answer is %q", why)
	}
	m.HandleClose(protocol.PortClose{StreamID: "s"})
	s.mu.Lock()
	s.up = true
	s.mu.Unlock()
	s.run()
	select {
	case <-s.ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream didn't end")
	}
}

func TestPhoneMuxRefusesOpens(t *testing.T) {
	var sent []protocol.MessageType
	m := New(func(t protocol.MessageType, _ any) error { sent = append(sent, t); return nil }, nil)
	m.HandleOpen(protocol.PortOpen{StreamID: "x", Port: 22})
	time.Sleep(50 * time.Millisecond)
	if len(sent) != 0 || m.Count() != 0 {
		t.Fatalf("a Mux without a dialer took an open: %v", sent)
	}
}

func TestDialLoopbackRejectsBadPorts(t *testing.T) {
	for _, p := range []int{0, -1, 65536} {
		if _, err := DialLoopback(p); err == nil {
			t.Fatalf("port %d dialled", p)
		}
	}
}

func TestComputerRefusesOversizedInput(t *testing.T) {
	var sent []protocol.MessageType
	var mu sync.Mutex
	m := New(func(t protocol.MessageType, _ any) error { mu.Lock(); sent = append(sent, t); mu.Unlock(); return nil }, DialLoopback)
	defer m.Close()
	m.HandleOpen(protocol.PortOpen{StreamID: strings.Repeat("x", 65), Port: echoServer(t)})
	time.Sleep(100 * time.Millisecond)
	if m.Count() != 0 {
		t.Fatal("took a stream with an oversized ID")
	}

	port := echoServer(t)
	m.HandleOpen(protocol.PortOpen{StreamID: "s1", Port: port})
	deadline := time.Now().Add(3 * time.Second)
	for m.Count() != 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	m.HandleData(protocol.PortData{StreamID: "s1", Data: make([]byte, Chunk+1)})
	for m.Count() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if m.Count() != 0 {
		t.Fatal("a stream kept going after an oversized message")
	}
}
