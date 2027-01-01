package vncconn

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"image"
	"net"
	"testing"
)

type displayWriter struct {
	net.Conn
	wire bytes.Buffer
}

func (w *displayWriter) Write(b []byte) (int, error) { return w.wire.Write(b) }

func TestExtendedDesktopResize(t *testing.T) {
	out := &displayWriter{}
	v := Conn{c: out, fb: image.NewRGBA(image.Rect(0, 0, 1280, 800))}
	if v.Resize(600, 1200) == nil {
		t.Fatal("no extension")
	}
	read := func(reason, status, w, h, count int) bool {
		t.Helper()
		b := append([]byte{0, 0, 1}, rectHdr(reason, status, w, h, encExtendedDesktopSize)...)
		b = append(b, byte(count), 0, 0, 0)
		for i := 0; i < count; i++ {
			for _, n := range []int{17 + i, 0, w<<16 | h, 23} {
				b = binary.BigEndian.AppendUint32(b, uint32(n))
			}
		}
		v.r = bufio.NewReader(bytes.NewReader(b))
		_, resized, err := v.readUpdate()
		if err != nil {
			t.Fatal(err)
		}
		return resized
	}
	if read(0, 0, 1280, 800, 1) || !v.CanResize() {
		t.Fatal("advertisement")
	}
	if err := v.Resize(600, 1200); err != nil {
		t.Fatal(err)
	}
	b := out.wire.Bytes()
	if len(b) != 24 || b[0] != 251 || b[6] != 1 || b[11] != 17 || b[23] != 23 || !bytes.Equal(b[2:6], b[16:20]) {
		t.Fatal("layout")
	}
	if read(1, 1, 600, 1200, 0) || !v.ResizeDenied() {
		t.Fatal("denial")
	}
	if w, h := v.Size(); w != 1280 || h != 800 {
		t.Fatal("replaced on denial")
	}
	if v.Resize(600, 1200) != nil || !read(1, 0, 600, 1200, 1) || v.ResizeDenied() {
		t.Fatal("resize")
	}
	if w, h := v.Size(); w != 600 || h != 1200 {
		t.Fatal("wrong framebuffer")
	}
	read(2, 0, 600, 1200, 2)
	if v.CanResize() {
		t.Fatal("would flatten a shared multi-monitor desktop")
	}
}
