//go:build darwin && !ios

package platform

import (
	"image"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

// A VideoPicture is a decoded frame in NV12: Y then interleaved CbCr, rows packed.
type VideoPicture struct {
	W, H              int
	Y, UV             []byte
	YStride, UVStride int
	BT709             bool
}

type vdecFuncs struct {
	decode     func(id int32, data unsafe.Pointer, n, hevc int32, y unsafe.Pointer, yCap int32, uv unsafe.Pointer, uvCap int32, info unsafe.Pointer) int32
	decodeRGBA func(id int32, data unsafe.Pointer, n, hevc int32, rgba unsafe.Pointer, rgbaCap int32, info unsafe.Pointer) int32
	reset      func(id int32)
	free       func(id int32)
	maxHz      func() int32
	hardware   func(id int32) int32
}

var (
	vdecOnce sync.Once
	vdecLib  *vdecFuncs
)

func vdec() *vdecFuncs {
	vdecOnce.Do(func() {
		p, err := NewProvider()
		if err != nil {
			return
		}
		lib := p.(*darwinProvider).lib
		if _, err := purego.Dlsym(lib, "ar_vdec_free"); err != nil {
			return // an older library
		}
		f := &vdecFuncs{}
		purego.RegisterLibFunc(&f.decode, lib, "ar_vdec_decode")
		purego.RegisterLibFunc(&f.reset, lib, "ar_vdec_reset")
		purego.RegisterLibFunc(&f.free, lib, "ar_vdec_free")
		if _, err := purego.Dlsym(lib, "ar_vdec_decode_rgba"); err == nil {
			purego.RegisterLibFunc(&f.decodeRGBA, lib, "ar_vdec_decode_rgba")
		}
		if _, err := purego.Dlsym(lib, "ar_max_screen_hz"); err == nil {
			purego.RegisterLibFunc(&f.maxHz, lib, "ar_max_screen_hz")
		}
		if _, err := purego.Dlsym(lib, "ar_vdec_hardware"); err == nil {
			purego.RegisterLibFunc(&f.hardware, lib, "ar_vdec_hardware")
		}
		vdecLib = f
	})
	return vdecLib
}

// A VideoDecoder decodes one window's stream; several windows of the app each have their own.
type VideoDecoder struct{ id int32 }

var vdecIDs atomic.Int32

func NewVideoDecoder() *VideoDecoder { return &VideoDecoder{id: vdecIDs.Add(1)} }

// Close lets the decoder go. It may still be used: it then starts anew.
func (d *VideoDecoder) Close() {
	if f := vdec(); f != nil {
		f.free(d.id)
	}
}

// FrameHint is a no-op on macOS where VideoToolbox parses SPS/VPS dimensions directly.
func (d *VideoDecoder) FrameHint(w, h int) {}

func CanDecodeH264() bool { return CanDecodeVideo() }

// CanDecodeVideo says whether this Mac can show HEVC/H.264 window streams.
func CanDecodeVideo() bool { return vdec() != nil }

// CanDecodeVideoRGBA says whether this Mac can decode full-chroma HEVC 4:4:4 directly to 32-bit RGBA.
func CanDecodeVideoRGBA() bool {
	f := vdec()
	return f != nil && f.decodeRGBA != nil
}

// CanDecodeHEVC says whether to ask for HEVC; H.264 otherwise.
func CanDecodeHEVC() bool { return vdec() != nil }

// PreferH264 is false on macOS where VideoToolbox decodes HEVC in hardware too.
func PreferH264() bool { return false }

// MaxVideoSize is the largest picture the decoder takes; 0, 0 when it has no limit to mind.
func MaxVideoSize() (w, h int) { return 0, 0 }

// Kind says what decoded the last video: "hardware", "software", or "" when unknown.
func (d *VideoDecoder) Kind() string {
	if f := vdec(); f != nil && f.hardware != nil {
		switch f.hardware(d.id) {
		case 1:
			return "hardware"
		case 0:
			return "software"
		}
	}
	return ""
}

// ScreenHz is how often this computer's fastest screen refreshes.
func ScreenHz() int {
	if f := vdec(); f != nil && f.maxHz != nil {
		return int(f.maxHz())
	}
	return 60
}

// Reset forgets the stream's parameter sets, for a new stream.
func (d *VideoDecoder) Reset() {
	if f := vdec(); f != nil {
		f.reset(d.id)
	}
}

// Decode decodes one access unit (Annex B) into pic's buffers, growing them as needed.
// It returns 1 with a picture, 0 with none to show, -1 when the stream needs a keyframe.
func (d *VideoDecoder) Decode(data []byte, hevc bool, pic *VideoPicture) int {
	f := vdec()
	if f == nil || len(data) == 0 {
		return -1
	}
	var info [6]int32
	h := int32(0)
	if hevc {
		h = 1
	}
	dataPtr := unsafe.Pointer(&data[0])
	dataLen := int32(len(data))
	for try := 0; try < 2; try++ {
		if len(pic.Y) == 0 {
			pic.Y = make([]byte, 1)
			pic.UV = make([]byte, 1)
		}
		r := f.decode(d.id, dataPtr, dataLen, h,
			unsafe.Pointer(&pic.Y[0]), int32(len(pic.Y)), unsafe.Pointer(&pic.UV[0]), int32(len(pic.UV)), unsafe.Pointer(&info[0]))
		if r == -2 {
			w, hh := int(info[0]), int(info[1])
			if w <= 0 || hh <= 0 {
				return -1
			}
			pic.Y = make([]byte, w*hh)
			pic.UV = make([]byte, 2*((w+1)/2)*((hh+1)/2))
			// Copy out the retained CVPixelBuffer on try 1 without dropping the frame!
			dataPtr = nil
			dataLen = 0
			continue
		}
		if r != 1 {
			return int(r)
		}
		pic.W, pic.H = int(info[0]), int(info[1])
		pic.YStride, pic.UVStride = int(info[2]), int(info[3])
		pic.BT709 = info[5] == 1
		return 1
	}
	return -1
}

// DecodeRGBA decodes one access unit (Annex B) into a full-chroma 32-bit *image.RGBA buffer,
// preserving 100% 4:4:4 colored UI text sharpness without 4:2:0 chroma subsampling blur.
func (d *VideoDecoder) DecodeRGBA(data []byte, hevc bool, out **image.RGBA) int {
	f := vdec()
	if f == nil || f.decodeRGBA == nil || len(data) == 0 || out == nil {
		return -1
	}
	var info [6]int32
	h := int32(0)
	if hevc {
		h = 1
	}
	dataPtr := unsafe.Pointer(&data[0])
	dataLen := int32(len(data))
	for try := 0; try < 2; try++ {
		if *out == nil || len((*out).Pix) == 0 {
			*out = image.NewRGBA(image.Rect(0, 0, 1, 1))
		}
		pix := (*out).Pix
		r := f.decodeRGBA(d.id, dataPtr, dataLen, h, unsafe.Pointer(&pix[0]), int32(len(pix)), unsafe.Pointer(&info[0]))
		if r == -2 {
			w, hh := int(info[0]), int(info[1])
			if w <= 0 || hh <= 0 {
				return -1
			}
			*out = image.NewRGBA(image.Rect(0, 0, w, hh))
			dataPtr = nil
			dataLen = 0
			continue
		}
		if r != 1 {
			return int(r)
		}
		w, hh := int(info[0]), int(info[1])
		if (*out).Rect.Dx() != w || (*out).Rect.Dy() != hh {
			(*out).Rect = image.Rect(0, 0, w, hh)
			(*out).Stride = w * 4
		}
		return 1
	}
	return -1
}
