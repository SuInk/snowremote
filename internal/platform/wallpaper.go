package platform

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // desktop pictures
	"os"
	"sync"

	_ "golang.org/x/image/bmp" // desktop pictures
	"golang.org/x/image/draw"
)

var errNoWallpaper = errors.New("this computer gives no desktop picture")

// wallpaperStill makes a still of a desktop picture's file, and keeps the last one: a phone asks for
// it every few seconds while the screen is locked.
type wallpaperStill struct {
	mu   sync.Mutex
	key  string
	data []byte
	w, h int
}

// of is the first of files that is a picture, filling a screenW×screenH screen as the desktop does,
// at most maxWidth wide.
func (s *wallpaperStill) of(files []string, screenW, screenH, maxWidth int) ([]byte, int, int, error) {
	if screenW <= 0 || screenH <= 0 {
		return nil, 0, 0, errNoWallpaper
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, name := range files {
		st, err := os.Stat(name)
		if name == "" || err != nil || !st.Mode().IsRegular() || st.Size() > 100<<20 {
			continue
		}
		key := fmt.Sprint(name, st.ModTime().UnixNano(), st.Size(), screenW, screenH, maxWidth)
		if key == s.key {
			return s.data, s.w, s.h, nil
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		if c, _, err := image.DecodeConfig(bytes.NewReader(raw)); err != nil || c.Width*c.Height > 100_000_000 {
			continue
		}
		img, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			continue
		}
		data, w, h, err := fillScreen(img, screenW, screenH, maxWidth)
		if err != nil {
			continue
		}
		s.key, s.data, s.w, s.h = key, data, w, h
		return data, w, h, nil
	}
	return nil, 0, 0, errNoWallpaper
}

// fillScreen is img covering a screen of that shape, cut evenly on both sides, as a JPEG.
func fillScreen(img image.Image, screenW, screenH, maxWidth int) ([]byte, int, int, error) {
	b := img.Bounds()
	if b.Empty() {
		return nil, 0, 0, errNoWallpaper
	}
	from := b
	if cw := b.Dy() * screenW / screenH; cw < b.Dx() {
		from.Min.X += (b.Dx() - cw) / 2
		from.Max.X = from.Min.X + max(cw, 1)
	} else if ch := b.Dx() * screenH / screenW; ch < b.Dy() {
		from.Min.Y += (b.Dy() - ch) / 2
		from.Max.Y = from.Min.Y + max(ch, 1)
	}
	w, h := fitWidth(screenW, screenH, maxWidth)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.BiLinear.Scale(dst, dst.Bounds(), img, from, draw.Src, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 80}); err != nil {
		return nil, 0, 0, err
	}
	return out.Bytes(), w, h, nil
}

// oneColor is a small picture of one color.
func oneColor(r, g, b byte) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{r, g, b, 255}), image.Point{}, draw.Src)
	return img
}
