package platform

import (
	"bytes"
	"image"
	"image/png"
	"sync"

	"anyremote/internal/protocol"
)

// The mouse pointer's picture for devices that draw it themselves (PointerShaper): the parts that
// need no operating system.

// maxPointer is the most points a pointer is wide or high on a device: one made huge on the computer
// would cover a phone's picture.
const maxPointer = 64

// shrinkPointer scales a pointer larger than maxPointer down to it.
func shrinkPointer(s protocol.PointerShape) protocol.PointerShape {
	if big := max(s.Width, s.Height); big > maxPointer {
		k := maxPointer / big
		s.Width, s.Height, s.HotX, s.HotY = s.Width*k, s.Height*k, s.HotX*k, s.HotY*k
	}
	return s
}

// pointerCache keeps the last pointer's PNG, so that it is made only when the pointer changed.
type pointerCache struct {
	mu        sync.Mutex
	pix       []byte
	w, hx, hy int
	scale     float64
	last      protocol.PointerShape
}

// shape is img as a PointerShape: the hot spot in pixels, scale pixels to a point. An empty picture
// is a hidden pointer.
func (c *pointerCache) shape(img *image.NRGBA, hx, hy int, scale float64) (protocol.PointerShape, bool) {
	if img == nil {
		return protocol.PointerShape{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if c.w == w && c.hx == hx && c.hy == hy && c.scale == scale && bytes.Equal(c.pix, img.Pix) {
		return c.last, true
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return protocol.PointerShape{}, false
	}
	c.pix, c.w, c.hx, c.hy, c.scale = img.Pix, w, hx, hy, scale
	c.last = shrinkPointer(protocol.PointerShape{
		PNG: buf.Bytes(), Width: float64(w) / scale, Height: float64(h) / scale,
		HotX: float64(hx) / scale, HotY: float64(hy) / scale,
	})
	return c.last, true
}

// pointerFromX is an X11 cursor picture (premultiplied ARGB words), or nil when nothing of it shows.
func pointerFromX(cur []uint32, w, h int) *image.NRGBA {
	if w <= 0 || h <= 0 || len(cur) < w*h {
		return nil
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	seen := false
	for i, c := range cur[:w*h] {
		a := c >> 24
		if a == 0 {
			continue
		}
		seen = true
		un := func(v uint32) uint8 { return uint8(min(255, (v&0xff)*255/a)) }
		copy(img.Pix[i*4:], []uint8{un(c >> 16), un(c >> 8), un(c), uint8(a)})
	}
	if !seen {
		return nil
	}
	return img
}

// pointerFromTwo is a Windows pointer from its drawings on black and on white (BGRA), or nil when
// nothing of it shows. Pixels that invert the screen, as the bar over text is made of, can't be in a
// picture: they become black with a white edge, to be seen on anything.
func pointerFromTwo(black, white []byte, w, h int) *image.NRGBA {
	if w <= 0 || h <= 0 || len(black) < w*h*4 || len(white) < w*h*4 {
		return nil
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	inverts := make([]bool, w*h)
	seen := false
	for i := 0; i < w*h; i++ {
		b, on := black[i*4:i*4+3], white[i*4:i*4+3]
		p := img.Pix[i*4 : i*4+4]
		// Green has the most to say of how much shows through.
		through := int(on[1]) - int(b[1])
		if through < -128 {
			inverts[i], seen = true, true
			p[3] = 255
			continue
		}
		a := 255 - max(0, through)
		if a == 0 {
			continue
		}
		seen = true
		for j := 0; j < 3; j++ {
			p[j] = uint8(min(255, int(b[2-j])*255/a))
		}
		p[3] = uint8(a)
	}
	if !seen {
		return nil
	}
	for i, inv := range inverts {
		if !inv {
			continue
		}
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				x, y := i%w+dx, i/w+dy
				if x < 0 || y < 0 || x >= w || y >= h {
					continue
				}
				if p := img.Pix[(y*w+x)*4:]; p[3] == 0 {
					copy(p, []uint8{255, 255, 255, 255})
				}
			}
		}
	}
	return img
}
