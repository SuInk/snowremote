package vncconn

import (
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/md5"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"image"
	"io"
	"math/big"
	"net"
	"testing"
	"time"
)

// fakeServer speaks the server side of RFB 3.8 over c.
type fakeServer struct {
	t      *testing.T
	c      net.Conn
	types  []byte
	user   string
	pass   string
	w, h   int
	zw     *zlib.Writer
	zbuf   bytes.Buffer
	gotMsg chan []byte
}

func (s *fakeServer) read(n int) []byte {
	b := make([]byte, n)
	if _, err := io.ReadFull(s.c, b); err != nil {
		s.t.Logf("server read: %v", err)
	}
	return b
}

func (s *fakeServer) handshake() bool {
	s.c.Write([]byte("RFB 003.889\n"))
	if got := string(s.read(12)); got != "RFB 003.008\n" {
		s.t.Errorf("client version %q", got)
	}
	s.c.Write(append([]byte{byte(len(s.types))}, s.types...))
	sec := s.read(1)[0]
	ok := true
	switch sec {
	case secNone:
	case secVNC:
		var ch [16]byte
		rand.Read(ch[:])
		s.c.Write(ch[:])
		ok = bytes.Equal(s.read(16), vncAuthResponse(s.pass, ch))
	case secApple:
		p, _ := rand.Prime(rand.Reader, 256)
		keyLen := 32
		priv, _ := rand.Int(rand.Reader, p)
		pub := new(big.Int).Exp(big.NewInt(2), priv, p)
		hdr := []byte{0, 2, 0, byte(keyLen)}
		hdr = append(hdr, p.FillBytes(make([]byte, keyLen))...)
		hdr = append(hdr, pub.FillBytes(make([]byte, keyLen))...)
		s.c.Write(hdr)
		resp := s.read(128 + keyLen)
		clientPub := new(big.Int).SetBytes(resp[128:])
		shared := new(big.Int).Exp(clientPub, priv, p)
		key := md5.Sum(shared.FillBytes(make([]byte, keyLen)))
		blk, _ := aes.NewCipher(key[:])
		creds := resp[:128]
		for i := 0; i < 128; i += 16 {
			blk.Decrypt(creds[i:i+16], creds[i:i+16])
		}
		cstr := func(b []byte) string { return string(b[:bytes.IndexByte(b, 0)]) }
		ok = cstr(creds[:64]) == s.user && cstr(creds[64:]) == s.pass
	default:
		s.t.Logf("client chose %d", sec)
		return false
	}
	if !ok {
		s.c.Write([]byte{0, 0, 0, 1, 0, 0, 0, 4})
		s.c.Write([]byte("nope"))
		return false
	}
	s.c.Write([]byte{0, 0, 0, 0})
	s.read(1) // ClientInit
	init := binary.BigEndian.AppendUint16(nil, uint16(s.w))
	init = binary.BigEndian.AppendUint16(init, uint16(s.h))
	init = append(init, make([]byte, 16)...)
	init = binary.BigEndian.AppendUint32(init, 4)
	s.c.Write(append(init, "test"...))
	s.read(20)                                  // SetPixelFormat
	n := binary.BigEndian.Uint16(s.read(4)[2:]) // SetEncodings
	s.read(int(n) * 4)
	return true
}

func rectHdr(x, y, w, h int, enc int32) []byte {
	b := []byte{}
	for _, v := range []int{x, y, w, h} {
		b = binary.BigEndian.AppendUint16(b, uint16(v))
	}
	return binary.BigEndian.AppendUint32(b, uint32(enc))
}

func (s *fakeServer) zrle(x, y, w, h int, raw []byte) []byte {
	if s.zw == nil {
		s.zw = zlib.NewWriter(&s.zbuf)
	}
	s.zbuf.Reset()
	s.zw.Write(raw)
	s.zw.Flush()
	out := rectHdr(x, y, w, h, encZRLE)
	out = binary.BigEndian.AppendUint32(out, uint32(s.zbuf.Len()))
	return append(out, s.zbuf.Bytes()...)
}

func pipePair(t *testing.T) (client, server net.Conn) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	done := make(chan net.Conn)
	go func() { c, _ := l.Accept(); done <- c }()
	client, err = net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return client, <-done
}

func TestSignIn(t *testing.T) {
	cases := []struct {
		name  string
		types []byte
		o     Options
		want  error
	}{
		{"none", []byte{secNone}, Options{}, nil},
		{"vnc", []byte{secVNC}, Options{Password: "secret12"}, nil},
		{"vnc wrong", []byte{secVNC}, Options{Password: "bad"}, ErrAuth},
		{"vnc no password", []byte{secVNC}, Options{}, ErrNeedPassword},
		{"apple", []byte{secApple, secVNC}, Options{User: "pat", Password: "secret12"}, nil},
		{"apple wrong", []byte{secApple}, Options{User: "pat", Password: "nope"}, ErrAuth},
		{"unsupported", []byte{19}, Options{Password: "x"}, ErrNoSecurity},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cc, sc := pipePair(t)
			defer cc.Close()
			defer sc.Close()
			srv := &fakeServer{t: t, c: sc, types: tc.types, user: "pat", pass: "secret12", w: 8, h: 4}
			done := make(chan struct{})
			go func() { srv.handshake(); close(done) }()
			defer func() { cc.Close(); <-done }()
			cc.SetDeadline(time.Now().Add(5 * time.Second))
			v, err := Handshake(cc, tc.o)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if err == nil {
				if w, h := v.Size(); w != 8 || h != 4 || v.Name != "test" {
					t.Fatalf("size %dx%d name %q", w, h, v.Name)
				}
			}
		})
	}
}

func TestUpdatesAndInput(t *testing.T) {
	cc, sc := pipePair(t)
	defer cc.Close()
	defer sc.Close()
	srv := &fakeServer{t: t, c: sc, types: []byte{secNone}, w: 70, h: 3}
	ready := make(chan bool)
	go func() { ready <- srv.handshake() }()
	v, err := Handshake(cc, Options{})
	if err != nil || !<-ready {
		t.Fatal(err)
	}
	updates := make(chan image.Rectangle, 10)
	go v.Run(func(r image.Rectangle) { updates <- r })

	if got := srv.read(10); got[0] != 3 || got[1] != 0 {
		t.Fatalf("first request %v", got)
	}
	// Raw: pixel (0,0) red.
	msg := []byte{0, 0, 0, 1}
	msg = append(append(msg, rectHdr(0, 0, 1, 1, encRaw)...), 255, 0, 0, 0)
	sc.Write(msg)
	<-updates
	srv.read(10)
	// ZRLE across two updates (one zlib stream): a solid tile of green over 70x3 (two tiles), then a
	// packed-palette tile.
	solid := []byte{1, 0, 255, 0, 1, 0, 255, 0}
	msg = append([]byte{0, 0, 0, 1}, srv.zrle(0, 0, 70, 3, solid)...)
	sc.Write(msg)
	<-updates
	srv.read(10)
	// palette of 2 (blue, white), 2x1: pixels 1,0 -> bits 10xxxxxx
	pal := []byte{2, 0, 0, 255, 255, 255, 255, 0x80}
	msg = append([]byte{0, 0, 0, 1}, srv.zrle(10, 1, 2, 1, pal)...)
	// CopyRect (10,1)->(0,2) 2x1
	msg[3] = 2
	msg = append(msg, rectHdr(0, 2, 2, 1, encCopyRect)...)
	msg = append(msg, 0, 10, 0, 1)
	sc.Write(msg)
	<-updates
	srv.read(10)

	at := func(x, y int) [3]byte {
		var c [3]byte
		v.Snapshot(func(fb *image.RGBA) { o := fb.PixOffset(x, y); copy(c[:], fb.Pix[o:o+3]) })
		return c
	}
	for _, tc := range []struct {
		x, y int
		want [3]byte
	}{{0, 0, [3]byte{0, 255, 0}}, {69, 2, [3]byte{0, 255, 0}}, {10, 1, [3]byte{255, 255, 255}}, {11, 1, [3]byte{0, 0, 255}}, {0, 2, [3]byte{255, 255, 255}}, {1, 2, [3]byte{0, 0, 255}}} {
		if got := at(tc.x, tc.y); got != tc.want {
			t.Errorf("pixel %d,%d = %v, want %v", tc.x, tc.y, got, tc.want)
		}
	}

	v.Pointer(500, 1, 1)
	if got := srv.read(6); !bytes.Equal(got, []byte{5, 1, 0, 69, 0, 1}) {
		t.Errorf("pointer %v", got)
	}
	v.Key(0xff0d, true)
	if got := srv.read(8); !bytes.Equal(got, []byte{4, 1, 0, 0, 0, 0, 0xff, 0x0d}) {
		t.Errorf("key %v", got)
	}

	// A DesktopSize notification clears the framebuffer. A Mac can then
	// send only changed tiles unless we explicitly request the new screen.
	sc.SetDeadline(time.Now().Add(3 * time.Second))
	sc.Write(append([]byte{0, 0, 0, 1}, rectHdr(0, 0, 90, 2, encDesktopSize)...))
	if got := srv.read(10); !bytes.Equal(got, []byte{3, 0, 0, 0, 0, 0, 0, 90, 0, 2}) {
		t.Fatalf("after resize: want full 90x2 request, got %v", got)
	}
	select {
	case r := <-updates:
		t.Fatalf("published empty framebuffer on resize: %v", r)
	default:
	}
	msg = append([]byte{0, 0, 0, 1}, rectHdr(0, 0, 90, 2, encRaw)...)
	pixels := make([]byte, 90*2*4)
	pixels[len(pixels)-4] = 255
	sc.Write(append(msg, pixels...))
	if got := srv.read(10); got[1] != 1 {
		t.Fatalf("expected incremental request after repaint, got %v", got)
	}
	if r := <-updates; r != image.Rect(0, 0, 90, 2) || at(89, 1) != [3]byte{255, 0, 0} {
		t.Errorf("incomplete repaint after resize: %v", r)
	}
}

func TestPickSecurity(t *testing.T) {
	if got := pickSecurity([]byte{secVNC, secApple}, Options{Password: "x"}); got != secVNC {
		t.Errorf("no user: %d", got)
	}
	if got := pickSecurity([]byte{secVNC, secApple}, Options{User: "u", Password: "x"}); got != secApple {
		t.Errorf("user: %d", got)
	}
	if got := pickSecurity([]byte{secNone, secVNC}, Options{}); got != secNone {
		t.Errorf("none: %d", got)
	}
}
