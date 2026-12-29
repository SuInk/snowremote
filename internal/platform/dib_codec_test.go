package platform

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestDIBPNGRoundTrip(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	src.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
	src.SetNRGBA(1, 0, color.NRGBA{R: 0, G: 255, B: 0, A: 255})
	src.SetNRGBA(2, 0, color.NRGBA{R: 0, G: 0, B: 255, A: 128})
	src.SetNRGBA(0, 1, color.NRGBA{R: 12, G: 34, B: 56, A: 255})
	src.SetNRGBA(1, 1, color.NRGBA{R: 200, G: 150, B: 100, A: 255})
	src.SetNRGBA(2, 1, color.NRGBA{R: 255, G: 255, B: 255, A: 255})

	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	dib, err := pngToDIB(buf.Bytes())
	if err != nil {
		t.Fatalf("pngToDIB: %v", err)
	}
	outPNG, err := dibToPNG(dib)
	if err != nil {
		t.Fatalf("dibToPNG: %v", err)
	}
	got, err := png.Decode(bytes.NewReader(outPNG))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	if got.Bounds() != src.Bounds() {
		t.Fatalf("bounds mismatch: got %v want %v", got.Bounds(), src.Bounds())
	}
	for y := 0; y < 2; y++ {
		for x := 0; x < 3; x++ {
			gr, gg, gb, ga := got.At(x, y).RGBA()
			wr, wg, wb, wa := src.At(x, y).RGBA()
			if gr != wr || gg != wg || gb != wb || ga != wa {
				t.Fatalf("pixel (%d,%d): got (%d,%d,%d,%d) want (%d,%d,%d,%d)", x, y, gr>>8, gg>>8, gb>>8, ga>>8, wr>>8, wg>>8, wb>>8, wa>>8)
			}
		}
	}
}

func TestDIBZeroAlphaTreatedAsOpaque(t *testing.T) {
	// 2x1 top-down 32-bit BGRX (A=0 everywhere, common in Windows screenshots).
	dib := make([]byte, 40+2*4)
	binary.LittleEndian.PutUint32(dib[0:4], 40)
	binary.LittleEndian.PutUint32(dib[4:8], 2)
	hNeg := int32(-1)
	binary.LittleEndian.PutUint32(dib[8:12], uint32(hNeg))
	binary.LittleEndian.PutUint16(dib[12:14], 1)
	binary.LittleEndian.PutUint16(dib[14:16], 32)
	// Pixel 0: B=10, G=20, R=30, A=0
	dib[40], dib[41], dib[42], dib[43] = 10, 20, 30, 0
	// Pixel 1: B=40, G=50, R=60, A=0
	dib[44], dib[45], dib[46], dib[47] = 40, 50, 60, 0

	outPNG, err := dibToPNG(dib)
	if err != nil {
		t.Fatalf("dibToPNG: %v", err)
	}
	got, err := png.Decode(bytes.NewReader(outPNG))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	r, g, b, a := got.At(0, 0).RGBA()
	if r>>8 != 30 || g>>8 != 20 || b>>8 != 10 || a>>8 != 255 {
		t.Fatalf("pixel 0: got (%d,%d,%d,%d) want (30,20,10,255)", r>>8, g>>8, b>>8, a>>8)
	}
}
