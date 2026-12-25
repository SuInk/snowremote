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

	dec := NewVideoDecoder()
	defer dec.Close()
	nal, key, outCodec, err := enc.Encode(bgra, w, h, w*4, 96, 60, true, protocol.CodecHEVC444)
	if err != nil {
		t.Fatalf("Encode HEVC 4:4:4: %v", err)
	}
	if !key || outCodec != protocol.CodecHEVC {
		t.Fatalf("expected keyframe HEVC (4), got key=%v codec=%d", key, outCodec)
	}

	// First decode into a nil *image.RGBA MUST return 1 immediately (growing and copying without dropping frame 0!).
	var decoded *image.RGBA
	rc := dec.DecodeRGBA(nal, true, &decoded)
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

// Two windows of the app each show a stream: pictures that lean on the one before stay with their own.
func TestDecodersKeepTheirStreamsApart(t *testing.T) {
	p, err := NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	type stream struct {
		enc  *darwinH264Encoder
		dec  *VideoDecoder
		w, h int
		pic  VideoPicture
	}
	var streams []*stream
	for _, w := range []int{320, 640} {
		s := &stream{enc: p.(*darwinProvider).NewH264Encoder().(*darwinH264Encoder), dec: NewVideoDecoder(), w: w, h: 240}
		defer s.enc.Close()
		defer s.dec.Close()
		streams = append(streams, s)
	}
	for i := range 8 {
		for _, s := range streams { // by turns
			bgra := make([]byte, s.w*s.h*4)
			for j := range bgra {
				bgra[j] = byte(j/4%s.w + i*8)
			}
			nal, key, codec, err := s.enc.Encode(bgra, s.w, s.h, s.w*4, 80, 60, i == 0, protocol.CodecHEVC)
			if err != nil {
				t.Fatal(err)
			}
			if len(nal) == 0 {
				continue
			}
			if rc := s.dec.Decode(nal, codec != protocol.CodecH264, &s.pic); rc != 1 || s.pic.W != s.w {
				t.Fatalf("picture %d of %d wide (key %v): rc %d, %d wide", i, s.w, key, rc, s.pic.W)
			}
		}
	}
	streams[0].dec.Reset() // a new stream in one window
	if streams[1].dec.Kind() == "" {
		t.Fatal("the other lost its decoder")
	}
}
