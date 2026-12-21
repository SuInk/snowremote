package platform

import (
	"image"
	"runtime"
	"testing"

	"anyremote/internal/protocol"
)

func TestHEVC444RGBADecodePreservesFirstFrameAndChroma(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("darwin VideoToolbox test")
	}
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

func TestPhoneScreenSize(t *testing.T) {
	for _, c := range []struct{ w, h, ww, wh int }{
		{393, 852, 600, 1300},  // iPhone, upright
		{852, 393, 1300, 600},  // turned
		{430, 932, 600, 1300},  // a larger one, nearly the same shape
		{390, 700, 600, 1076},  // the picture area above a keyboard row: shorter
		{600, 600, 600, 600},   // square
		{300, 1200, 600, 1600}, // very tall: kept within the virtual screen
		{0, 852, 0, 0},
		{393, -1, 0, 0},
	} {
		w, h := PhoneScreenSize(c.w, c.h)
		if w != c.ww || h != c.wh {
			t.Errorf("PhoneScreenSize(%d, %d) = %d×%d, want %d×%d", c.w, c.h, w, h, c.ww, c.wh)
		}
		if w%2 != 0 || h%2 != 0 {
			t.Errorf("PhoneScreenSize(%d, %d) = %d×%d: odd", c.w, c.h, w, h)
		}
	}
}

func TestFitScreenSizeExact(t *testing.T) {
	for _, c := range []struct{ w, h, ww, wh int }{
		{1440, 900, 1440, 900},
		{1920, 1080, 1920, 1080},
		{1281, 721, 1280, 720},   // even sides
		{3840, 2160, 1920, 1920}, // no more than the virtual screen has
		{320, 200, 600, 600},
		{0, 900, 0, 0},
	} {
		if w, h := FitScreenSize(c.w, c.h, true); w != c.ww || h != c.wh {
			t.Errorf("FitScreenSize(%d, %d, true) = %d×%d, want %d×%d", c.w, c.h, w, h, c.ww, c.wh)
		}
	}
	if w, h := FitScreenSize(393, 852, false); w != 600 || h != 1300 {
		t.Errorf("a phone's shape = %d×%d", w, h)
	}
}
