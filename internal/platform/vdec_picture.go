package platform

import "fmt"

// copyNV12 copies the top left w×h of a decoded NV12 picture, whose rows are stride bytes apart and
// whose colours start after rows of them, into pic's own buffers.
func copyNV12(pic *VideoPicture, src []byte, stride, rows, w, h int, bt709 bool) error {
	cw, ch := 2*((w+1)/2), (h+1)/2
	if w <= 0 || h <= 0 || stride < cw || rows < h || len(src) < stride*(rows+ch-1)+cw {
		return fmt.Errorf("a picture of %d×%d in %d rows of %d (%d bytes)", w, h, rows, stride, len(src))
	}
	if cap(pic.Y) < w*h {
		pic.Y = make([]byte, w*h)
	}
	if cap(pic.UV) < cw*ch {
		pic.UV = make([]byte, cw*ch)
	}
	pic.Y, pic.UV = pic.Y[:w*h], pic.UV[:cw*ch]
	for y := range h {
		copy(pic.Y[y*w:(y+1)*w], src[y*stride:])
	}
	uv := src[stride*rows:]
	for y := range ch {
		copy(pic.UV[y*cw:(y+1)*cw], uv[y*stride:])
	}
	pic.W, pic.H, pic.YStride, pic.UVStride, pic.BT709 = w, h, w, cw, bt709
	return nil
}

// capH264Level writes level 5.1 over a higher one in Annex-B data. Windows' decoder is for levels up
// to 5.1, and a Mac calls 4K at 60 pictures a second 5.2: more a second, but no larger pictures, nor
// more of them to keep.
func capH264Level(b []byte) {
	const sps, level51 = 7, 51
	for i := 0; i+6 < len(b); i++ {
		if b[i] != 0 || b[i+1] != 0 || b[i+2] != 1 {
			continue
		}
		switch t := b[i+3] & 0x1f; {
		case t == sps:
			b[i+6] = min(b[i+6], level51)
			return
		case t >= 1 && t <= 5:
			return // the picture itself: no settings before it
		}
		i += 3
	}
}
