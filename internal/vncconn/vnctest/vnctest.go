// Package vnctest is a small VNC server for tests: the classic VNC password, a screen of one colour
// sent Raw, and a record of the pointer and key events it gets.
package vnctest

import (
	"crypto/des"
	"crypto/rand"
	"encoding/binary"
	"io"
	"net"
	"strconv"
	"sync"
)

// Server listens on 127.0.0.1.
type Server struct {
	Addr string
	Port int

	l        net.Listener
	password string
	w, h     int
	color    [3]byte

	mu       sync.Mutex
	pointers [][3]int // x, y, buttons
	keys     []uint32 // keysyms pressed (down events only)
}

// Start serves a w×h screen of color behind password.
func Start(password string, w, h int, color [3]byte) (*Server, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{l: l, password: password, w: w, h: h, color: color}
	host, port, _ := net.SplitHostPort(l.Addr().String())
	s.Addr = host
	s.Port, _ = strconv.Atoi(port)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s, nil
}

// Close stops listening.
func (s *Server) Close() error { return s.l.Close() }

// Pointers are the pointer events received: x, y, buttons.
func (s *Server) Pointers() [][3]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][3]int(nil), s.pointers...)
}

// Keys are the keysyms pressed.
func (s *Server) Keys() []uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]uint32(nil), s.keys...)
}

func response(password string, ch []byte) []byte {
	var key [8]byte
	copy(key[:], password)
	for i, b := range key {
		var r byte
		for j := 0; j < 8; j++ {
			r |= (b >> j & 1) << (7 - j)
		}
		key[i] = r
	}
	blk, _ := des.NewCipher(key[:])
	out := make([]byte, 16)
	blk.Encrypt(out[:8], ch[:8])
	blk.Encrypt(out[8:], ch[8:])
	return out
}

func (s *Server) serve(c net.Conn) {
	defer c.Close()
	read := func(n int) []byte {
		b := make([]byte, n)
		if _, err := io.ReadFull(c, b); err != nil {
			return nil
		}
		return b
	}
	c.Write([]byte("RFB 003.008\n"))
	if read(12) == nil {
		return
	}
	c.Write([]byte{1, 2})
	if b := read(1); b == nil || b[0] != 2 {
		return
	}
	ch := make([]byte, 16)
	rand.Read(ch)
	c.Write(ch)
	got := read(16)
	if got == nil || string(got) != string(response(s.password, ch)) {
		c.Write([]byte{0, 0, 0, 1, 0, 0, 0, 0})
		return
	}
	c.Write([]byte{0, 0, 0, 0})
	read(1)
	init := binary.BigEndian.AppendUint16(nil, uint16(s.w))
	init = binary.BigEndian.AppendUint16(init, uint16(s.h))
	init = append(init, make([]byte, 16)...)
	init = binary.BigEndian.AppendUint32(init, 4)
	c.Write(append(init, "test"...))
	sent := false
	for {
		t := read(1)
		if t == nil {
			return
		}
		switch t[0] {
		case 0:
			read(19)
		case 2:
			n := read(3)
			if n == nil {
				return
			}
			read(int(binary.BigEndian.Uint16(n[1:])) * 4)
		case 3:
			if read(9) == nil {
				return
			}
			if sent {
				continue // nothing changes
			}
			sent = true
			msg := []byte{0, 0, 0, 1, 0, 0, 0, 0}
			msg = binary.BigEndian.AppendUint16(msg, uint16(s.w))
			msg = binary.BigEndian.AppendUint16(msg, uint16(s.h))
			msg = append(msg, 0, 0, 0, 0)
			for i := 0; i < s.w*s.h; i++ {
				msg = append(msg, s.color[0], s.color[1], s.color[2], 0)
			}
			c.Write(msg)
		case 4:
			b := read(7)
			if b == nil {
				return
			}
			if b[0] == 1 {
				s.mu.Lock()
				s.keys = append(s.keys, binary.BigEndian.Uint32(b[3:]))
				s.mu.Unlock()
			}
		case 5:
			b := read(5)
			if b == nil {
				return
			}
			s.mu.Lock()
			s.pointers = append(s.pointers, [3]int{int(binary.BigEndian.Uint16(b[1:])), int(binary.BigEndian.Uint16(b[3:])), int(b[0])})
			s.mu.Unlock()
		case 6:
			b := read(7)
			if b == nil {
				return
			}
			read(int(binary.BigEndian.Uint32(b[3:])))
		default:
			return
		}
	}
}
