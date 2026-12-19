package rdpconn

// RDP 6.0 bitmap compression ("planar"), from [MS-RDPEGDI] 2.2.2.5.1: a format byte, then the
// alpha (unless absent), red, green and blue planes, each raw or run-length encoded with every row
// after the first as deltas from the row before. Rows run bottom to top.

import "errors"

const (
	planarRLE     = 0x10
	planarNoAlpha = 0x20
	planarCS      = 0x08 // chroma subsampling: not asked for
	planarCLL     = 0x07 // colour loss: not asked for
)

var errPlanar = errors.New("rdpconn: bad planar bitmap")

// planarDecode returns top-down BGRA.
func planarDecode(b []byte, w, h int) ([]byte, error) {
	if len(b) < 1 || w <= 0 || h <= 0 {
		return nil, errPlanar
	}
	format := b[0]
	if format&(planarCS|planarCLL) != 0 {
		return nil, errors.New("rdpconn: lossy planar bitmaps aren't supported")
	}
	b = b[1:]
	n := w * h
	planes := make([][]byte, 4) // A, R, G, B
	first := 0
	if format&planarNoAlpha != 0 {
		first = 1
		planes[0] = nil
	}
	for i := first; i < 4; i++ {
		if format&planarRLE != 0 {
			p, used, err := planarRLEPlane(b, w, h)
			if err != nil {
				return nil, err
			}
			planes[i] = p
			b = b[used:]
		} else {
			if len(b) < n {
				return nil, errPlanar
			}
			planes[i] = b[:n]
			b = b[n:]
		}
	}
	out := make([]byte, n*4)
	for y := 0; y < h; y++ {
		src := (h - 1 - y) * w // bottom-up
		for x := 0; x < w; x++ {
			o := (y*w + x) * 4
			s := src + x
			out[o] = planes[3][s]
			out[o+1] = planes[2][s]
			out[o+2] = planes[1][s]
			out[o+3] = 255
		}
	}
	return out, nil
}

// planarRLEPlane decodes one run-length encoded plane, returning it in stream row order and how
// many bytes it took.
func planarRLEPlane(b []byte, w, h int) ([]byte, int, error) {
	out := make([]byte, w*h)
	pos := 0
	for y := 0; y < h; y++ {
		row := out[y*w : (y+1)*w]
		x := 0
		var last byte // the value a run repeats: a pixel on the first row, a delta after
		for x < w {
			if pos >= len(b) {
				return nil, 0, errPlanar
			}
			ctl := b[pos]
			pos++
			run, raw := int(ctl&0x0f), int(ctl>>4)
			switch run {
			case 1:
				run, raw = 16+raw, 0
			case 2:
				run, raw = 32+raw, 0
			}
			if x+raw+run > w || pos+raw > len(b) {
				return nil, 0, errPlanar
			}
			for i := 0; i < raw; i++ {
				last = b[pos]
				pos++
				row[x] = last
				x++
			}
			for i := 0; i < run; i++ {
				row[x] = last
				x++
			}
		}
		if y > 0 {
			prev := out[(y-1)*w : y*w]
			for i, d := range row {
				// Deltas are stored with the sign in the low bit.
				var delta int
				if d&1 != 0 {
					delta = -int(d>>1) - 1
				} else {
					delta = int(d >> 1)
				}
				row[i] = byte(int(prev[i]) + delta)
			}
		}
	}
	return out, pos, nil
}
