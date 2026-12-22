package platform

import (
	"image"
	"testing"

	"anyremote/internal/protocol"
)

func TestHEVC444RGBADecodePreservesFirstFrameAndChroma(t *testing.T) {
	if !CanDecodeVideoRGBA() {
		t.Fatal("expected CanDecodeVideoRGBA() == true on macOS")
	}
	p, err := NewProvider()
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	dp, ok := p.(*darwinProvider)
	if !ok {
		t.Skip("not darwinProvider")
	}
	enc := dp.NewH264Encoder()
	defer enc.Close()

	// Alternating 1px bright red (255,0,0) and dark blue (0,0,40) vertical stripes:
	// 4:2:0 subsampling blurs alternating 1px chroma columns together, whereas 4:4:4 preserves crisp R vs B!
	const w, h = 128, 128
	bgra := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			off := (y*w + x) * 4
			if x%2 == 0 {
				bgra[off+0] = 0   // B
				bgra[off+1] = 0   // G
				bgra[off+2] = 255 // R
				bgra[off+3] = 255 // A
			} else {
				bgra[off+0] = 220 // B
				bgra[off+1] = 0   // G
				bgra[off+2] = 0   // R
				bgra[off+3] = 255 // A
			}
		}
	}

	ResetVideoDecoder()
	nal, key, outCodec, err := enc.Encode(bgra, w, h, w*4, 96, 60, true, protocol.CodecHEVC444)
	if err != nil {
		t.Fatalf("Encode HEVC 4:4:4: %v", err)
	}
	if !key || outCodec != protocol.CodecHEVC {
		t.Fatalf("expected keyframe HEVC (4), got key=%v codec=%d", key, outCodec)
	}

	// First decode into a nil *image.RGBA MUST return 1 immediately (growing and copying without dropping frame 0!).
	var decoded *image.RGBA
	rc := DecodeVideoRGBA(nal, true, &decoded)
	if rc != 1 || decoded == nil {
		t.Fatalf("expected first keyframe DecodeVideoRGBA == 1 without drop, got rc=%d img=%v", rc, decoded)
	}
	if decoded.Rect.Dx() != w || decoded.Rect.Dy() != h {
		t.Fatalf("unexpected decoded size %v", decoded.Rect)
	}
	even := decoded.RGBAAt(32, 32)
	odd := decoded.RGBAAt(33, 32)
	if int(even.R)-int(odd.R) < 130 || int(odd.B)-int(even.B) < 110 {
		t.Fatalf("expected sharp 1px 4:4:4 color separation, got even=%+v odd=%+v", even, odd)
	}
}
