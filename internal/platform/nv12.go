package platform

import (
	"image"
	"runtime"
	"sync"
)

// rows does f for stretches of the n rows of a picture on several processors at once; each stretch
// begins at an even row.
func rows(n int, f func(y0, y1 int)) {
	parts := min(8, max(1, runtime.NumCPU()/2), max(1, n/128))
	var wg sync.WaitGroup
	for i := range parts {
		y0, y1 := i*n/parts&^1, (i+1)*n/parts&^1
		if i == parts-1 {
			y1 = n
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			f(y0, y1)
		}()
	}
	wg.Wait()
}

// toNV12 writes a picture of 32-bit pixels, both sides even, as NV12 in the colours of HD video
// (BT.709, 16 to 235), stride bytes a row.
func toNV12(dst []byte, stride int, src []byte, srcStride, w, h int, lay pixelLayout) {
	rows(h, func(y0, y1 int) {
		for y := y0; y+1 < y1; y += 2 {
			a, b := src[y*srcStride:y*srcStride+w*4], src[(y+1)*srcStride:(y+1)*srcStride+w*4]
			ya, yb := dst[y*stride:y*stride+w], dst[(y+1)*stride:(y+1)*stride+w]
			uv := dst[(h+y/2)*stride : (h+y/2)*stride+w]
			for x := 0; x+1 < w; x += 2 {
				var rs, gs, bs int32
				luma := func(p []byte) byte {
					r, g, bl := int32(p[lay.r]), int32(p[lay.g]), int32(p[lay.b])
					rs, gs, bs = rs+r, gs+g, bs+bl
					return byte((11966*r + 40254*g + 4064*bl + 16<<16 + 1<<15) >> 16)
				}
				i := x * 4
				ya[x], ya[x+1] = luma(a[i:i+4:i+4]), luma(a[i+4:i+8:i+8])
				yb[x], yb[x+1] = luma(b[i:i+4:i+4]), luma(b[i+4:i+8:i+8])
				uv[x] = byte((-6596*rs - 22189*gs + 28784*bs + 128<<18 + 1<<17) >> 18)
				uv[x+1] = byte((28784*rs - 26145*gs - 2639*bs + 128<<18 + 1<<17) >> 18)
			}
		}
	})
}

// Windows H.264 has the same pixel budget in either orientation. A driver
// that rejects tall frames can still encode at the old landscape limits.
const (
	encMinSide   = 64
	encShortSide = 2304
	encLongSide  = 4096
)

type winVideoLimits struct {
	maxWidth    int  // requested by the viewer, always on the horizontal axis
	limitHeight bool // this stream's encoder rejected a frame taller than encShortSide
}

func (l winVideoLimits) size(w, h int) (int, int) {
	if h > w && !l.limitHeight {
		return evenSize(w, h, l.maxWidth, encShortSide, encLongSide)
	}
	return evenSize(w, h, l.maxWidth, encLongSide, encShortSide)
}

func validWinVideoSize(w, h int) bool {
	return min(w, h) >= encMinSide && min(w, h) <= encShortSide && max(w, h) <= encLongSide && w&1 == 0 && h&1 == 0
}

// evenSize is the size a picture is sent at as video: within maxW and the largest sides, both even.
func evenSize(w, h, maxW, mostW, mostH int) (int, int) {
	dw, dh := fitWidth(w, h, min(max(maxW, 0), mostW))
	if maxW <= 0 {
		dw, dh = fitWidth(w, h, mostW)
	}
	if dh > mostH {
		dw, dh = w*mostH/h, mostH
	}
	return dw &^ 1, dh &^ 1
}

// videoBitrate is the bits per second for a picture of this size at this quality (1 to 100) and
// frame rate: the same as a Mac's (H264Encoder.bitrate).
func videoBitrate(w, h, quality, fps int, boost bool) int {
	q := float64(min(100, max(20, quality)))
	bpp := 0.014 + (q-20)/80*0.086
	bps := float64(w*h) * float64(min(60, max(10, fps))) * bpp
	if boost {
		if fps > 60 {
			bps *= 1.5
		}
		return int(min(150e6, max(800e3, bps*2)))
	}
	return int(min(48e6, max(800e3, bps)))
}

// scaledPixels is a picture at dw×dh, with its layout: itself when it has that size.
func scaledPixels(pix []byte, w, h int, lay pixelLayout, dw, dh int) ([]byte, int, pixelLayout) {
	if dw == w && dh == h {
		return pix, w * 4, lay
	}
	if w-dw < 2 && h-dh < 2 { // only made even: the last row or column is left out
		return pix, w * 4, lay
	}
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	rows(dh, func(y0, y1 int) { averageRows(out, pix, w, h, w*4, lay, y0, y1) })
	return out.Pix, out.Stride, pixelLayout{0, 1, 2}
}

// averageRows fills rows y0 to y1 of a smaller picture, each pixel the weighted mean of all it
// covers: text stays even, where whole pixels alone would make some strokes thicker than others.
func averageRows(out *image.RGBA, src []byte, w, h, stride int, lay pixelLayout, y0, y1 int) {
	dw, dh := out.Rect.Dx(), out.Rect.Dy()
	type span struct {
		from, to    int
		first, last uint32 // the shares of the pixels at the ends, of 256
	}
	spanOf := func(i, n, of int) span {
		a, b := i*of*256/n, (i+1)*of*256/n
		s := span{from: a >> 8, to: (b - 1) >> 8}
		if s.from == s.to {
			s.first = uint32(b - a)
			return s
		}
		s.first, s.last = uint32(256-a&255), uint32(b-s.to<<8)
		return s
	}
	xs := make([]span, dw)
	for i := range xs {
		xs[i] = spanOf(i, dw, w)
	}
	sums := make([][4]uint64, dw)
	for y := y0; y < y1; y++ {
		clear(sums)
		ys := spanOf(y, dh, h)
		for sy := ys.from; sy <= ys.to; sy++ {
			wy := uint32(256)
			if sy == ys.from {
				wy = ys.first
			} else if sy == ys.to {
				wy = ys.last
			}
			row := src[sy*stride : sy*stride+w*4]
			for x := range xs {
				s := &xs[x]
				var r, g, b, n uint32
				for sx := s.from; sx <= s.to; sx++ {
					wx := uint32(256)
					if sx == s.from {
						wx = s.first
					} else if sx == s.to {
						wx = s.last
					}
					p := row[sx*4 : sx*4+4 : sx*4+4]
					r, g, b, n = r+wx*uint32(p[lay.r]), g+wx*uint32(p[lay.g]), b+wx*uint32(p[lay.b]), n+wx
				}
				t := &sums[x]
				t[0], t[1], t[2], t[3] = t[0]+uint64(r)*uint64(wy), t[1]+uint64(g)*uint64(wy), t[2]+uint64(b)*uint64(wy), t[3]+uint64(n)*uint64(wy)
			}
		}
		d := out.Pix[y*out.Stride:]
		for x := range sums {
			t := &sums[x]
			n := max(t[3], 1)
			q := d[x*4 : x*4+4 : x*4+4]
			q[0], q[1], q[2], q[3] = byte((t[0]+n/2)/n), byte((t[1]+n/2)/n), byte((t[2]+n/2)/n), 0xff
		}
	}
}

// h264Headers is the parameter sets an Annex B picture begins with; nil when it has none.
func h264Headers(b []byte) []byte {
	sets := false
	for i := 0; i+3 < len(b); i++ {
		if b[i] != 0 || b[i+1] != 0 || b[i+2] != 1 {
			continue
		}
		switch b[i+3] & 0x1f {
		case 7, 8:
			sets = true
		case 1, 5:
			if !sets {
				return nil
			}
			if i > 0 && b[i-1] == 0 {
				i--
			}
			return append([]byte(nil), b[:i]...)
		}
		i += 2
	}
	return nil
}
