//go:build darwin && !ios

package platform

import (
	"sync"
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
	decode func(data unsafe.Pointer, n, hevc int32, y unsafe.Pointer, yCap int32, uv unsafe.Pointer, uvCap int32, info unsafe.Pointer) int32
	reset  func()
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
		if _, err := purego.Dlsym(lib, "ar_vdec_decode"); err != nil {
			return // an older library
		}
		f := &vdecFuncs{}
		purego.RegisterLibFunc(&f.decode, lib, "ar_vdec_decode")
		purego.RegisterLibFunc(&f.reset, lib, "ar_vdec_reset")
		vdecLib = f
	})
	return vdecLib
}

// CanDecodeVideo says whether this Mac can show HEVC/H.264 window streams.
func CanDecodeVideo() bool { return vdec() != nil }

// ResetVideoDecoder forgets the stream's parameter sets, for a new stream.
func ResetVideoDecoder() {
	if f := vdec(); f != nil {
		f.reset()
	}
}

// DecodeVideo decodes one access unit (Annex B) into pic's buffers, growing them as needed.
// It returns 1 with a picture, 0 with none to show, -1 when the stream needs a keyframe.
func DecodeVideo(data []byte, hevc bool, pic *VideoPicture) int {
	f := vdec()
	if f == nil || len(data) == 0 {
		return -1
	}
	var info [6]int32
	h := int32(0)
	if hevc {
		h = 1
	}
	for try := 0; try < 2; try++ {
		if len(pic.Y) == 0 {
			pic.Y = make([]byte, 1)
			pic.UV = make([]byte, 1)
		}
		r := f.decode(unsafe.Pointer(&data[0]), int32(len(data)), h,
			unsafe.Pointer(&pic.Y[0]), int32(len(pic.Y)), unsafe.Pointer(&pic.UV[0]), int32(len(pic.UV)), unsafe.Pointer(&info[0]))
		if r == -2 {
			// Too small: size the buffers and decode the next picture into them (this one is lost,
			// so ask for a keyframe).
			w, hh := int(info[0]), int(info[1])
			pic.Y = make([]byte, w*hh)
			pic.UV = make([]byte, 2*((w+1)/2)*((hh+1)/2))
			return -1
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
