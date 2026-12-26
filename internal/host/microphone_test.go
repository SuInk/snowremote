package host

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"anyremote/internal/protocol"
)

type captureOutput struct {
	typingMac
	open, writes, closed int
	fail                 error
}

func (m *captureOutput) OpenMicrophone(int) error     { m.open++; return m.fail }
func (m *captureOutput) WriteMicrophone([]byte) error { m.writes++; return m.fail }
func (m *captureOutput) CloseMicrophone()             { m.closed++ }

func TestMicrophoneLease(t *testing.T) {
	m := &captureOutput{}
	s := &Server{plat: m}
	a, b := &clientConn{srv: s, closed: make(chan struct{})}, &clientConn{srv: s, closed: make(chan struct{})}
	start := protocol.MicrophonePacket{Stream: "1", ID: "open", Action: "start", Rate: 48000}
	audio := protocol.MicrophonePacket{Stream: "1", Action: "pcm", PCM: []byte{0, 0}}
	stop := protocol.MicrophonePacket{Stream: "1", Action: "stop"}
	defer s.mic.release(a)
	if err := s.mic.packet(a, start); err != nil {
		t.Fatal(err)
	}
	for _, p := range []protocol.MicrophonePacket{start, audio, stop} {
		if s.mic.packet(b, p) == nil {
			t.Fatalf("foreign request accepted: %s", p.Action)
		}
	}
	s.mic.release(b)
	if err := s.mic.packet(a, audio); err != nil {
		t.Fatal(err)
	}
	stop.Stream = "old"
	if s.mic.packet(a, stop) == nil || m.closed != 0 {
		t.Fatal("stale stop closed current stream")
	}
	s.mic.mu.Lock()
	s.mic.last = time.Now().Add(-2 * microphoneIdle)
	s.mic.mu.Unlock()
	s.mic.expire()
	if s.mic.packet(a, audio) == nil || m.closed != 1 || m.writes != 1 {
		t.Fatal("idle stream still open")
	}
	start.Rate = 0
	if s.mic.packet(a, start) == nil {
		t.Fatal("accepted invalid rate")
	}
	start.Rate = 44100
	if s.mic.packet(a, start) != nil {
		t.Fatal("could not restart")
	}
	audio.PCM = []byte{1}
	if s.mic.packet(a, audio) == nil || m.closed != 2 || m.writes != 1 {
		t.Fatal("invalid PCM reached output")
	}
	m.fail = errors.New("driver missing")
	if err := s.mic.packet(a, start); !errors.Is(err, m.fail) || s.mic.owner != nil {
		t.Fatal("failed start reserved the device")
	}
	m.fail = nil
	if err := s.mic.packet(a, start); err != nil {
		t.Fatal(err)
	}
	m.fail = errors.New("device removed")
	audio.PCM = []byte{1, 2}
	if err := s.mic.packet(a, audio); !errors.Is(err, m.fail) || m.closed != 3 {
		t.Fatal("device failure not propagated")
	}
	if len(m.got) != 0 {
		t.Fatal("unexpected keyboard input")
	}
}

func TestMicrophoneIdleTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		out := &captureOutput{}
		s := &Server{plat: out}
		c := &clientConn{srv: s, closed: make(chan struct{})}
		defer s.mic.release(c)
		closeCount := func() int {
			s.mic.mu.Lock()
			defer s.mic.mu.Unlock()
			return out.closed
		}
		if err := s.mic.packet(c, protocol.MicrophonePacket{Stream: "first", ID: "open", Action: "start", Rate: 48000}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(microphoneIdle - time.Second)
		frame := protocol.MicrophonePacket{Stream: "first", Action: "pcm", PCM: []byte{0, 0}}
		if err := s.mic.packet(c, frame); err != nil {
			t.Fatal(err)
		}
		time.Sleep(microphoneIdle - time.Second)
		synctest.Wait()
		if closeCount() != 0 {
			t.Fatal("closed before the idle deadline after a frame")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if closeCount() != 1 || s.mic.packet(c, frame) == nil {
			t.Fatal("silent sender retained microphone ownership")
		}
	})
}

// Speaking holds back an update like watching does: the phone may be locked, with no picture asked for.
func TestInUseSpeaking(t *testing.T) {
	c := &clientConn{authed: true, closed: make(chan struct{})}
	s := &Server{plat: &captureOutput{}, clients: map[*clientConn]struct{}{c: {}}}
	c.srv = s
	if s.InUse() {
		t.Fatal("only connected, and counts")
	}
	if err := s.mic.packet(c, protocol.MicrophonePacket{Stream: "1", ID: "open", Action: "start", Rate: 48000}); err != nil {
		t.Fatal(err)
	}
	if !s.InUse() {
		t.Error("speaking doesn't count")
	}
	if err := s.mic.packet(c, protocol.MicrophonePacket{Stream: "1", Action: "stop"}); err != nil {
		t.Fatal(err)
	}
	if s.InUse() {
		t.Error("counts after it stopped")
	}
}

// The host gives the computer its own microphone back as it starts, in case it was killed while a phone
// spoke. Only the host: the Mac library is loaded to show another computer too.
func TestHostStartGivesMicrophoneBack(t *testing.T) {
	m := &captureOutput{}
	if _, err := NewServer(Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "246801", Platform: m}); err != nil {
		t.Fatal(err)
	}
	if m.closed != 1 {
		t.Fatalf("closed the microphone %d times, want 1", m.closed)
	}
}
