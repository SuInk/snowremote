package platform

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
)

// dibToPNG converts a Windows CF_DIB (BITMAPINFOHEADER + pixels) payload into PNG bytes.
// Supports 24-bit BGR and 32-bit BGRA/BGRX (BI_RGB and standard BI_BITFIELDS), both bottom-up and top-down.
func dibToPNG(dib []byte) ([]byte, error) {
	if len(dib) < 40 {
		return nil, errors.New("dib too short")
	}
	hdrSize := int(binary.LittleEndian.Uint32(dib[0:4]))
	if hdrSize < 40 || hdrSize > len(dib) {
		return nil, errors.New("invalid dib header size")
	}
	w := int(int32(binary.LittleEndian.Uint32(dib[4:8])))
	hRaw := int(int32(binary.LittleEndian.Uint32(dib[8:12])))
	bpp := int(binary.LittleEndian.Uint16(dib[14:16]))
	comp := binary.LittleEndian.Uint32(dib[16:20])
	clrUsed := int(binary.LittleEndian.Uint32(dib[32:36]))

	topDown := hRaw < 0
	h := hRaw
	if h < 0 {
		h = -h
	}
	if w <= 0 || h <= 0 || w > 16384 || h > 16384 || int64(w)*int64(h) > 32<<20 {
		return nil, errors.New("unsupported dib dimensions")
	}
	if bpp != 24 && bpp != 32 {
		return nil, errors.New("unsupported dib bit depth")
	}
	const (
		biRGB       = 0
		biBitfields = 3
	)
	if comp != biRGB && comp != biBitfields {
		return nil, errors.New("unsupported dib compression")
	}

	pixOff := hdrSize
	if comp == biBitfields && hdrSize == 40 {
		// BITMAPINFOHEADER with BI_BITFIELDS places three 4-byte color masks right after the 40-byte header.
		pixOff += 12
	}
	if clrUsed > 0 {
		pixOff += clrUsed * 4
	}
	rowStride := ((w*bpp + 31) / 32) * 4
	if pixOff < 0 || pixOff+rowStride*h > len(dib) {
		return nil, errors.New("dib pixel buffer truncated")
	}

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	hasAlpha := false
	if bpp == 32 {
		// Detect whether alpha channel is actually populated (many Windows screenshots leave A=0).
		for y := 0; y < h && !hasAlpha; y++ {
			row := dib[pixOff+y*rowStride : pixOff+y*rowStride+w*4]
			for x := 3; x < len(row); x += 4 {
				if row[x] != 0 {
					hasAlpha = true
					break
				}
			}
		}
	}

	for y := 0; y < h; y++ {
		srcY := y
		if !topDown {
			srcY = h - 1 - y
		}
		src := dib[pixOff+srcY*rowStride:]
		dst := img.Pix[y*img.Stride:]
		if bpp == 32 {
			for x := 0; x < w; x++ {
				si, di := x*4, x*4
				dst[di+0] = src[si+2] // R
				dst[di+1] = src[si+1] // G
				dst[di+2] = src[si+0] // B
				if hasAlpha {
					dst[di+3] = src[si+3]
				} else {
					dst[di+3] = 255
				}
			}
		} else {
			for x := 0; x < w; x++ {
				si, di := x*3, x*4
				dst[di+0] = src[si+2] // R
				dst[di+1] = src[si+1] // G
				dst[di+2] = src[si+0] // B
				dst[di+3] = 255
			}
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// pngToDIB converts PNG bytes into a 32-bit bottom-up Windows CF_DIB payload.
func pngToDIB(pngData []byte) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(pngData))
	if err != nil {
		return nil, err
	}
	return imageToDIB(img)
}

func imageToDIB(img image.Image) ([]byte, error) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || w > 16384 || h > 16384 {
		return nil, errors.New("invalid image dimensions")
	}
	const hdrSize = 40
	pixSize := w * h * 4
	out := make([]byte, hdrSize+pixSize)
	binary.LittleEndian.PutUint32(out[0:4], hdrSize)
	binary.LittleEndian.PutUint32(out[4:8], uint32(int32(w)))
	binary.LittleEndian.PutUint32(out[8:12], uint32(int32(h))) // positive = bottom-up
	binary.LittleEndian.PutUint16(out[12:14], 1)               // planes
	binary.LittleEndian.PutUint16(out[14:16], 32)              // bpp
	binary.LittleEndian.PutUint32(out[16:20], 0)               // BI_RGB
	binary.LittleEndian.PutUint32(out[20:24], uint32(pixSize))

	for y := 0; y < h; y++ {
		dstY := h - 1 - y
		row := out[hdrSize+dstY*w*4:]
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			di := x * 4
			row[di+0] = c.B
			row[di+1] = c.G
			row[di+2] = c.R
			row[di+3] = c.A
		}
	}
	return out, nil
}

// imageFileToClipboardPNGAndDIB loads a single image file (PNG/JPEG/GIF) as both PNG and Windows
// CF_DIB bytes so Windows apps that accept pasted images (chat boxes, browsers, Electron) get the
// picture alongside CF_HDROP.
func imageFileToClipboardPNGAndDIB(path string) (pngData, dibData []byte, ok bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif":
	default:
		return nil, nil, false
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 || len(raw) > 32<<20 {
		return nil, nil, false
	}
	img, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, false
	}
	dib, err := imageToDIB(img)
	if err != nil {
		return nil, nil, false
	}
	if format == "png" {
		return raw, dib, true
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, dib, true
	}
	return buf.Bytes(), dib, true
}
