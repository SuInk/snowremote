package platform

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWallpaperFillsTheScreen(t *testing.T) {
	// A square picture, red at the top and bottom, green between: a 2:1 screen shows only the middle.
	img := image.NewRGBA(image.Rect(0, 0, 400, 400))
	for y := range 400 {
		for x := range 400 {
			c := color.RGBA{0, 200, 0, 255}
			if y < 90 || y >= 310 {
				c = color.RGBA{200, 0, 0, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	dir := t.TempDir()
	bad, good := filepath.Join(dir, "bad"), filepath.Join(dir, "TranscodedWallpaper")
	_ = os.WriteFile(bad, []byte("not a picture"), 0o600)
	_ = os.WriteFile(good, buf.Bytes(), 0o600)

	var s wallpaperStill
	files := []string{"", filepath.Join(dir, "gone"), dir, bad, good}
	data, w, h, err := s.of(files, 2000, 1000, 300)
	if err != nil || w != 300 || h != 150 {
		t.Fatalf("still %d×%d, %v", w, h, err)
	}
	got, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for _, y := range []int{2, 75, 147} {
		if r, g, _, _ := got.At(150, y).RGBA(); r>>8 > 60 || g>>8 < 140 {
			t.Errorf("row %d is %d,%d: not the middle of the picture", y, r>>8, g>>8)
		}
	}
	again, _, _, _ := s.of(files, 2000, 1000, 300)
	if &again[0] != &data[0] {
		t.Error("the same picture was made again")
	}
	_ = os.Chtimes(good, time.Now(), time.Now().Add(time.Hour))
	if again, _, _, _ = s.of(files, 2000, 1000, 300); &again[0] == &data[0] {
		t.Error("a changed picture was not made again")
	}
	if _, _, _, err := s.of([]string{bad}, 2000, 1000, 300); err == nil {
		t.Error("a still from no picture")
	}
}
