package rdpconn

import (
	"context"
	"errors"
	"image"
	"net"
	"reflect"
	"strconv"
	"testing"
	"time"
)

func dialTest(t *testing.T, s *TestServer, o Options) (*Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var d net.Dialer
	return Dial(ctx, d.DialContext, net.JoinHostPort(s.Addr, strconv.Itoa(s.Port)), o)
}

func TestSignInAndDesktop(t *testing.T) {
	s, err := StartTestServer("alice", "s3cret!", 64, 48)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if _, err := dialTest(t, s, Options{User: `WORK\alice`, Password: "wrong"}); !errors.Is(err, ErrAuth) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, err := dialTest(t, s, Options{User: "alice"}); !errors.Is(err, ErrNeedPassword) {
		t.Fatalf("no password: %v", err)
	}
	c, err := dialTest(t, s, Options{User: `WORK\alice`, Password: "s3cret!", Width: 640, Height: 480})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if w, h := c.Size(); w != 64 || h != 48 {
		t.Fatalf("size %dx%d", w, h)
	}
	if s.InfoUser() != "alice" {
		t.Errorf("info user %q", s.InfoUser())
	}
	updates := make(chan image.Rectangle, 10)
	go c.Run(func(r image.Rectangle) { updates <- r })
	for i := 0; i < 2; i++ {
		select {
		case <-updates:
		case <-time.After(5 * time.Second):
			t.Fatal("no update")
		}
	}
	px := func(x, y int) (r, g, b uint8) {
		c.Snapshot(func(fb *image.RGBA) { o := fb.PixOffset(x, y); r, g, b = fb.Pix[o], fb.Pix[o+1], fb.Pix[o+2] })
		return
	}
	if r, g, b := px(1, 1); r != 0x40 || g != 0x40 || b != 0x40 {
		t.Errorf("background %d,%d,%d", r, g, b)
	}
	if r, g, b := px(10, 12); r != 255 || g != 0 || b != 0 {
		t.Errorf("square %d,%d,%d", r, g, b)
	}

	c.Mouse(5, 6)
	c.Button(0, true, 5, 6)
	c.Button(0, false, 5, 6)
	c.Wheel(1, false, 5, 6)
	c.Key("c", []string{"ctrl"})
	c.Text("é")
	want := [][]byte{
		{0x20, 0x00, 0x08, 5, 0, 6, 0},
		{0x20, 0x00, 0x90, 5, 0, 6, 0},
		{0x20, 0x00, 0x10, 5, 0, 6, 0},
		{0x20, 0x88, 0x03, 5, 0, 6, 0},
		{0x00, 0x1d}, {0x00, 0x2e}, {0x01, 0x2e}, {0x01, 0x1d},
		{0x80, 0xe9, 0x00}, {0x81, 0xe9, 0x00},
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && len(s.Events()) < len(want) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := s.Events(); !reflect.DeepEqual(got, want) {
		t.Errorf("events\n got %x\nwant %x", got, want)
	}
}
