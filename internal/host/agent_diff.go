package host

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
)

// Comparing two screenshots of the agent screen: the picture is cut into blocks, and a block
// changed when its average brightness moved by more than diffThreshold (JPEG noise stays under
// it). The top menuBarShare of the screen is left out: its clock and the active app's menus change
// on their own.
const (
	diffBlock     = 16
	diffThreshold = 6.0
	menuBarShare  = 0.035
)

// screenDiff is how many blocks differ between two JPEG screenshots of the same size.
func screenDiff(a, b []byte) (int, error) {
	ia, err := jpeg.Decode(bytes.NewReader(a))
	if err != nil {
		return 0, err
	}
	ib, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	ra, rb := ia.Bounds(), ib.Bounds()
	if ra.Dx() != rb.Dx() || ra.Dy() != rb.Dy() {
		return 0, errors.New("screenshots of different sizes")
	}
	top := int(float64(ra.Dy()) * menuBarShare)
	changed := 0
	for by := top; by < ra.Dy(); by += diffBlock {
		for bx := 0; bx < ra.Dx(); bx += diffBlock {
			if blockDelta(ia, ib, ra.Min.X+bx, ra.Min.Y+by, rb.Min.X+bx, rb.Min.Y+by, min(diffBlock, ra.Dx()-bx), min(diffBlock, ra.Dy()-by)) > diffThreshold {
				changed++
			}
		}
	}
	return changed, nil
}

// blockDelta is the mean absolute brightness difference of a w × h block of two pictures.
func blockDelta(a, b image.Image, ax, ay, bx, by, w, h int) float64 {
	var sum float64
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			d := luma(a, ax+x, ay+y) - luma(b, bx+x, by+y)
			if d < 0 {
				d = -d
			}
			sum += d
		}
	}
	return sum / float64(w*h)
}

func luma(img image.Image, x, y int) float64 {
	r, g, b, _ := img.At(x, y).RGBA()
	return (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(b)) / 257
}
