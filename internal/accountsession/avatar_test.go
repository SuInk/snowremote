package accountsession

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestShrinkAvatar(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 900, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 900; x++ {
			src.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var in bytes.Buffer
	if err := png.Encode(&in, src); err != nil {
		t.Fatal(err)
	}
	out, err := ShrinkAvatar(in.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil || img.Bounds().Dx() != avatarSize || img.Bounds().Dy() != avatarSize {
		t.Fatalf("shrunk: %v %v", img.Bounds(), err)
	}
	if len(out) > 160<<10 {
		t.Fatalf("too big for the service: %d bytes", len(out))
	}
	if _, err := ShrinkAvatar([]byte("nope")); err == nil {
		t.Fatal("garbage was taken for a picture")
	}
}
