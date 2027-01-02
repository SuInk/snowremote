package clipimage

import (
	"anyremote/internal/protocol"
	"bytes"
	"image"
	"image/png"
	"math/rand"
	"sync/atomic"
	"testing"
	"time"
)

func fixture(t *testing.T) []byte {
	im := image.NewNRGBA(image.Rect(0, 0, 360, 360))
	rand.New(rand.NewSource(1)).Read(im.Pix)
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
func TestResume(t *testing.T) {
	for _, final := range []bool{false, true} {
		t.Run(map[bool]string{true: "lost receipt", false: "lost middle"}[final], func(t *testing.T) {
			data := fixture(t)
			var s Sender
			var r Receiver
			defer s.Cancel()
			defer r.Forget("phone")
			var writes atomic.Int32
			commit := func(b []byte) bool { writes.Add(1); return bytes.Equal(data, b) }
			cut := make(chan struct{})
			done := make(chan bool, 1)
			s.Start("computer", data, func(m Packet) error {
				a := r.Receive("phone", m, commit)
				if (!final && a.Next == chunk) || (final && a.Next == len(data)) {
					close(cut)
				} else {
					s.Ack("computer", a)
				}
				return nil
			}, cut, func(ok bool) { done <- ok })
			select {
			case <-cut:
			case <-time.After(3 * time.Second):
				t.Fatal("no interruption")
			}
			s.Resume("another", func(Packet) error { t.Error("wrong destination"); return nil }, nil)
			var sent atomic.Int32
			s.Resume("computer", func(m Packet) error {
				sent.Add(int32(len(m.Data)))
				s.Ack("computer", r.Receive("phone", m, commit))
				return nil
			}, nil)
			want := len(data) - chunk
			if final {
				want = 0
			}
			select {
			case ok := <-done:
				if !ok || writes.Load() != 1 || int(sent.Load()) != want {
					t.Fatalf("ok=%v writes=%d sent=%d want=%d", ok, writes.Load(), sent.Load(), want)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("resume timeout")
			}
		})
	}
}
func TestReject(t *testing.T) {
	var r Receiver
	defer r.Forget("a")
	data := fixture(t)
	m := Packet{ID: "0123456789abcdef0123456789abcdef", Digest: digest(data), Size: protocol.MaxClipboardImage + 1}
	check := func(peer string, p Packet, want int) {
		t.Helper()
		if n := r.Receive(peer, p, func([]byte) bool { t.Fatal("unexpected write"); return true }).Next; n != want {
			t.Fatalf("offset %d want %d", n, want)
		}
	}
	check("a", m, -1)
	m.Size = len(data)
	check("a", m, 0)
	block := Packet{ID: m.ID, Data: data[:chunk]}
	check("b", block, -1)
	check("a", block, chunk)
	check("a", block, chunk)
	r.Forget("a")
	check("a", block, -1)
	check("a", m, 0)
	data[len(data)-1] ^= 1
	for n := 0; n < len(data); n += chunk {
		end := min(n+chunk, len(data))
		want := end
		if end == len(data) {
			want = -1
		}
		check("a", Packet{ID: m.ID, Offset: n, Data: data[n:end]}, want)
	}
}

func TestRetryLostAck(t *testing.T) {
	data := fixture(t)
	var s Sender
	var r Receiver
	defer s.Cancel()
	defer r.Forget("phone")
	done := make(chan bool, 1)
	writes, attempts := 0, 0
	s.Start("desktop", data, func(m Packet) error {
		ack := r.Receive("phone", m, func(b []byte) bool { writes++; return bytes.Equal(data, b) })
		if ack.Next == len(data) {
			attempts++
			if attempts == 1 {
				return nil
			}
		}
		s.Ack("desktop", ack)
		return nil
	}, nil, func(ok bool) { done <- ok })
	select {
	case ok := <-done:
		if !ok || writes != 1 || attempts != 2 {
			t.Fatalf("ok=%v writes=%d attempts=%d", ok, writes, attempts)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("lost receipt was not retried")
	}
}
