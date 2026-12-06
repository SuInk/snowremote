package accountsession

import (
	"bytes"
	"errors"
	"image"
	_ "image/gif" // pictures people pick
	"image/jpeg"
	_ "image/png"

	"golang.org/x/image/draw"
)

// avatarSize is the side of the square picture the account keeps.
const avatarSize = 256

// ShrinkAvatar crops a picture to its centered square and scales it to avatarSize, as a JPEG small
// enough for the account service.
func ShrinkAvatar(raw []byte) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("这张图片打不开，请选 PNG 或 JPEG")
	}
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	if side < 1 {
		return nil, errors.New("图片是空的")
	}
	crop := image.Rect(b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2, 0, 0)
	crop.Max = crop.Min.Add(image.Pt(side, side))
	out := min(side, avatarSize)
	dst := image.NewRGBA(image.Rect(0, 0, out, out))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src) // transparent parts on white
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
