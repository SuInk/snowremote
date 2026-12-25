package micstream

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

func TestWAVBroadcast(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := New(l, 24000)
	defer func() {
		if s != nil {
			s.Close()
		}
	}()
	connect := func() net.Conn {
		c, err := net.Dial("tcp4", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		h := make([]byte, 44)
		if _, err := io.ReadFull(c, h); err != nil {
			t.Fatal(err)
		}
		if string(h[:4]) != "RIFF" || string(h[8:16]) != "WAVEfmt " || string(h[36:40]) != "data" ||
			binary.LittleEndian.Uint32(h[24:]) != 24000 || binary.LittleEndian.Uint32(h[28:]) != 48000 ||
			h[22] != 1 || h[34] != 16 {
			t.Fatalf("bad WAV header %x", h)
		}
		return c
	}
	first := connect()
	if err := s.Write([]byte{1, 2}); err != nil {
		t.Fatal(err)
	}
	second := connect()
	p := []byte{0, 128, 255, 127}
	if err := s.Write(p); err != nil {
		t.Fatal(err)
	}
	clear(p)
	for c, want := range map[net.Conn][]byte{first: {1, 2, 0, 128, 255, 127}, second: {0, 128, 255, 127}} {
		got := make([]byte, len(want))
		if _, err := io.ReadFull(c, got); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("audio %x %v", got, err)
		}
	}
	s.Close()
	if err := s.Write(p); err == nil {
		t.Fatal("write after shutdown")
	}
	s = nil
	for _, c := range []net.Conn{first, second} {
		if _, err := c.Read(p); err != io.EOF {
			t.Fatalf("want EOF, got %v", err)
		}
	}
}

func TestBoundedQueue(t *testing.T) {
	q := make(chan []byte, 4)
	b := &Broadcast{readers: map[net.Conn]chan []byte{nil: q}}
	for i := 0; i < 100; i++ {
		_ = b.Write([]byte{byte(i), 0})
	}
	if len(q) != 4 || (<-q)[0] != 96 {
		t.Fatal("old frames were not evicted")
	}
}
