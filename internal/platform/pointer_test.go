package platform

import (
	"bytes"
	"image/color"
	"image/png"
	"testing"

	"anyremote/internal/protocol"
)

func TestPointerFromTwo(t *testing.T) {
	// Five pixels: see-through, solid red, half-transparent white, inverting, see-through.
	black := []byte{0, 0, 0, 0, 0, 0, 255, 0, 128, 128, 128, 0, 255, 255, 255, 0, 0, 0, 0, 0}
	white := []byte{255, 255, 255, 0, 0, 0, 255, 0, 255, 255, 255, 0, 0, 0, 0, 0, 255, 255, 255, 0}
	img := pointerFromTwo(black, white, 5, 1)
	want := []color.NRGBA{{}, {255, 0, 0, 255}, {255, 255, 255, 128}, {0, 0, 0, 255}, {255, 255, 255, 255}}
	for x, w := range want {
		if got := img.NRGBAAt(x, 0); got != w {
			t.Errorf("pixel %d: %v, want %v", x, got, w)
		}
	}
	if pointerFromTwo([]byte{0, 0, 0, 0}, []byte{255, 255, 255, 0}, 1, 1) != nil {
		t.Error("an empty pointer has a picture")
	}
}

func TestPointerFromX(t *testing.T) {
	img := pointerFromX([]uint32{0, 0x80800000, 0xff102030}, 3, 1)
	want := []color.NRGBA{{}, {255, 0, 0, 128}, {0x10, 0x20, 0x30, 255}}
	for x, w := range want {
		if got := img.NRGBAAt(x, 0); got != w {
			t.Errorf("pixel %d: %v, want %v", x, got, w)
		}
	}
	if pointerFromX([]uint32{0, 0}, 2, 1) != nil || pointerFromX([]uint32{1}, 2, 1) != nil {
		t.Error("a hidden or short pointer has a picture")
	}
}

func TestPointerCache(t *testing.T) {
	var c pointerCache
	cur := make([]uint32, 96*96)
	cur[5] = 0xffffffff
	s, ok := c.shape(pointerFromX(cur, 96, 96), 48, 12, 2)
	if !ok || s.Width != 48 || s.Height != 48 || s.HotX != 24 || s.HotY != 6 {
		t.Fatalf("got %v×%v at %v,%v", s.Width, s.Height, s.HotX, s.HotY)
	}
	if img, err := png.Decode(bytes.NewReader(s.PNG)); err != nil || img.Bounds().Dx() != 96 {
		t.Fatalf("picture: %v", err)
	}
	again, _ := c.shape(pointerFromX(cur, 96, 96), 48, 12, 2)
	if &again.PNG[0] != &s.PNG[0] {
		t.Error("the same pointer was drawn again")
	}
	cur[6] = 0xff000000
	if other, _ := c.shape(pointerFromX(cur, 96, 96), 48, 12, 2); bytes.Equal(other.PNG, s.PNG) {
		t.Error("a changed pointer kept its picture")
	}
	if _, ok := c.shape(nil, 0, 0, 1); ok {
		t.Error("no picture is a shape")
	}
}

func TestShrinkPointer(t *testing.T) {
	s := shrinkPointer(protocol.PointerShape{Width: 64, Height: 128, HotX: 32, HotY: 64})
	if s.Width != 32 || s.Height != 64 || s.HotX != 16 || s.HotY != 32 {
		t.Fatalf("%+v", s)
	}
}
