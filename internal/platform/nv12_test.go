package platform

import (
	"bytes"
	"testing"
)

func TestToNV12(t *testing.T) {
	// Each colour as HD video has it: BT.709, 16 to 235.
	for _, c := range []struct{ r, g, b, y, u, v byte }{
		{0, 0, 0, 16, 128, 128}, {255, 255, 255, 235, 128, 128}, {128, 128, 128, 126, 128, 128},
		{255, 0, 0, 63, 102, 240}, {0, 255, 0, 173, 42, 26}, {0, 0, 255, 32, 240, 118},
	} {
		const w, h, stride = 6, 4, 8
		src := bytes.Repeat([]byte{c.b, c.g, c.r, 0}, w*h)
		dst := make([]byte, stride*h*3/2)
		toNV12(dst, stride, src, w*4, w, h, pixelLayout{2, 1, 0})
		for y := range h * 3 / 2 {
			for x := range w {
				want := c.y
				if y >= h {
					want = []byte{c.u, c.v}[x&1]
				}
				if got := int(dst[y*stride+x]); got < int(want)-1 || got > int(want)+1 {
					t.Fatalf("%v at %d,%d: %d, want %d", c, x, y, got, want)
				}
			}
		}
	}
}

func TestVideoSize(t *testing.T) {
	for _, c := range [][6]int{ // w, h, most wide; out
		{1920, 1080, 0, 1920, 1080}, {1920, 1080, 1280, 1280, 720}, {1441, 901, 2000, 1440, 900},
		{7680, 2160, 0, 4096, 1152}, {1440, 5000, 0, 662, 2304},
	} {
		if w, h := evenSize(c[0], c[1], c[2], 4096, 2304); w != c[3] || h != c[4] {
			t.Errorf("%v: %d×%d", c, w, h)
		}
	}
}

func TestScaledPixels(t *testing.T) {
	lay := pixelLayout{2, 1, 0}
	// A picture of one colour stays so at any size; half black, half white comes out grey.
	src := bytes.Repeat([]byte{10, 20, 30, 0}, 37*23)
	out, stride, l := scaledPixels(src, 37, 23, lay, 20, 12)
	for y := range 12 {
		for x := range 20 {
			if p := out[y*stride+x*4:]; p[l.r] != 30 || p[l.g] != 20 || p[l.b] != 10 {
				t.Fatalf("at %d,%d: %v", x, y, p[:4])
			}
		}
	}
	src = bytes.Repeat([]byte{0, 0, 0, 0, 255, 255, 255, 0}, 32*64)
	out, stride, l = scaledPixels(src, 64, 64, lay, 32, 32)
	if p := out[5*stride+5*4:]; p[l.r] < 127 || p[l.r] > 128 {
		t.Fatalf("grey is %d", p[l.r])
	}
	// The same pixels when only made even.
	if out, stride, l = scaledPixels(src, 64, 64, lay, 64, 64); &out[0] != &src[0] || stride != 256 || l != lay {
		t.Fatal("copied for nothing")
	}
}

func TestH264Headers(t *testing.T) {
	sets := []byte{0, 0, 0, 1, 0x67, 1, 2, 0, 0, 0, 1, 0x68, 3}
	key := append(append([]byte(nil), sets...), 0, 0, 0, 1, 0x65, 9)
	if got := h264Headers(key); !bytes.Equal(got, sets) {
		t.Fatalf("%v", got)
	}
	if got := h264Headers([]byte{0, 0, 0, 1, 0x65, 9}); got != nil {
		t.Fatalf("%v from none", got)
	}
}

func TestWinVideoPortrait(t *testing.T) {
	for _, tc := range []struct {
		w, h, maxWidth int
		limitHeight    bool
		wantW, wantH   int
	}{
		{1200, 2600, 1200, false, 1200, 2600},
		{1180, 2380, 1180, false, 1180, 2380},
		{1200, 2600, 960, false, 960, 2080},
		{1200, 2600, 0, true, 1062, 2304},
		{1180, 2380, 0, true, 1142, 2304},
		{2600, 1200, 0, true, 2600, 1200},
		{3840, 2160, 0, false, 3840, 2160},
		{2160, 3840, 0, false, 2160, 3840},
		{2880, 5120, 0, false, 2304, 4096},
		{5120, 2880, 0, false, 4096, 2304},
		{1440, 5000, 0, false, 1178, 4096},
		{3000, 3000, 0, false, 2304, 2304},
		{1179, 2379, 0, false, 1178, 2378},
	} {
		limits := winVideoLimits{maxWidth: tc.maxWidth, limitHeight: tc.limitHeight}
		w, h := limits.size(tc.w, tc.h)
		if w != tc.wantW || h != tc.wantH || !validWinVideoSize(w, h) {
			t.Errorf("%+v: got %d×%d", tc, w, h)
		}
	}
	for _, size := range [][2]int{{2306, 2600}, {2600, 2306}, {1200, 4098}, {4098, 1200}, {1179, 2380}, {1180, 2379}, {62, 2580}, {1920, 0}} {
		if validWinVideoSize(size[0], size[1]) {
			t.Errorf("accepted invalid H.264 size %v", size)
		}
	}
}
