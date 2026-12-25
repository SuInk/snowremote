package platform

import (
	"bytes"
	"image/png"
	"testing"
)

// Windows' own arrow and bar over text, without touching the mouse.
func TestSystemPointers(t *testing.T) {
	load := user32.NewProc("LoadCursorW")
	const idcArrow, idcIBeam = 32512, 32513
	var last []byte
	for _, id := range []uintptr{idcArrow, idcIBeam} {
		cur, _, _ := load.Call(0, id)
		if cur == 0 {
			t.Skip("no system cursors here")
		}
		var c pointerCache
		s, ok := c.ofCursor(cur)
		if !ok || s.Width <= 0 || s.HotX > s.Width || s.HotY > s.Height {
			t.Fatalf("cursor %d: %v %vx%v at %v,%v", id, ok, s.Width, s.Height, s.HotX, s.HotY)
		}
		img, err := png.Decode(bytes.NewReader(s.PNG))
		if err != nil {
			t.Fatal(err)
		}
		b, clear, solid := img.Bounds(), 0, 0
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				if _, _, _, a := img.At(x, y).RGBA(); a == 0 {
					clear++
				} else if a == 0xffff {
					solid++
				}
			}
		}
		if clear == 0 || solid == 0 {
			t.Errorf("cursor %d: %d clear and %d solid pixels", id, clear, solid)
		}
		if bytes.Equal(last, s.PNG) {
			t.Error("the bar looks like the arrow")
		}
		last = s.PNG
	}
}

// What the mouse pointer looks like right now, only read.
func TestPointerNow(t *testing.T) {
	p, err := NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	s, ok := p.(PointerShaper).PointerShape()
	if !ok {
		t.Skip("the pointer is hidden, or there is no desktop")
	}
	if len(s.PNG) == 0 || s.Width <= 0 || s.HotX > s.Width || s.HotY > s.Height {
		t.Fatalf("%vx%v at %v,%v, %d bytes", s.Width, s.Height, s.HotX, s.HotY, len(s.PNG))
	}
	t.Logf("%vx%v at %v,%v", s.Width, s.Height, s.HotX, s.HotY)
}
