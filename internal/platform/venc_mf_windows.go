package platform

import (
	"errors"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"anyremote/internal/protocol"
)

// Windows' own H.264 encoder (Media Foundation's, on the processor): the screen as video, which is
// sharp in a tenth of what pictures one by one take.

var (
	clsidH264Encoder = windows.GUID{Data1: 0x6ca50344, Data2: 0x051a, Data3: 0x4ded, Data4: [8]byte{0x97, 0x79, 0xa4, 0x33, 0x05, 0x16, 0x5e, 0x35}}
	iidICodecAPI     = windows.GUID{Data1: 0x901db4c7, Data2: 0x31ce, Data3: 0x41a2, Data4: [8]byte{0x85, 0xdc, 0x8f, 0xa0, 0xbf, 0x41, 0xb8, 0xda}}

	mfMTAvgBitrate   = windows.GUID{Data1: 0x20332624, Data2: 0xfb0d, Data3: 0x4d9e, Data4: [8]byte{0xbd, 0x0d, 0xcb, 0xf6, 0x78, 0x6c, 0x10, 0x2e}}
	mfMTFrameRate    = windows.GUID{Data1: 0xc459a2e8, Data2: 0x3d2c, Data3: 0x4e44, Data4: [8]byte{0xb1, 0x32, 0xfe, 0xe5, 0x15, 0x6c, 0x7b, 0xb0}}
	mfMTPixelAspect  = windows.GUID{Data1: 0xc6376a1e, Data2: 0x8d0a, Data3: 0x4027, Data4: [8]byte{0xbe, 0x45, 0x6d, 0x9a, 0x0a, 0xd3, 0x9b, 0xb6}}
	mfMTInterlace    = windows.GUID{Data1: 0xe2724bb8, Data2: 0xe676, Data3: 0x4806, Data4: [8]byte{0xb4, 0xb2, 0xa8, 0xd6, 0xef, 0xb4, 0x4c, 0xcd}}
	mfMTProfile      = windows.GUID{Data1: 0xad76a80b, Data2: 0x2d5c, Data3: 0x4e0b, Data4: [8]byte{0xb3, 0x75, 0x64, 0xe5, 0x20, 0x13, 0x70, 0x36}}
	mfMTNominalRange = windows.GUID{Data1: 0xc21b8ee5, Data2: 0xb956, Data3: 0x4071, Data4: [8]byte{0x8d, 0xaf, 0x32, 0x5e, 0xdf, 0x5c, 0xab, 0x11}}
	mfMTPrimaries    = windows.GUID{Data1: 0xdbfbe4d7, Data2: 0x0740, Data3: 0x4ee0, Data4: [8]byte{0x81, 0x92, 0x85, 0x0a, 0xb0, 0xe2, 0x19, 0x35}}
	mfMTTransfer     = windows.GUID{Data1: 0x5fb0fce9, Data2: 0xbe5c, Data3: 0x4935, Data4: [8]byte{0xa8, 0x11, 0xec, 0x83, 0x8f, 0x8e, 0xed, 0x93}}

	encRateControl    = windows.GUID{Data1: 0x1c0608e9, Data2: 0x370c, Data3: 0x4710, Data4: [8]byte{0x8a, 0x58, 0xcb, 0x61, 0x81, 0xc4, 0x24, 0x23}}
	encMeanBitrate    = windows.GUID{Data1: 0xf7222374, Data2: 0x2144, Data3: 0x4815, Data4: [8]byte{0xb5, 0x50, 0xa3, 0x7f, 0x8e, 0x12, 0xee, 0x52}}
	encQualityVsSpeed = windows.GUID{Data1: 0x98332df8, Data2: 0x03cd, Data3: 0x476b, Data4: [8]byte{0x89, 0xfa, 0x3f, 0x9e, 0x44, 0x2d, 0xec, 0x9f}}
	encGOP            = windows.GUID{Data1: 0x95f31b26, Data2: 0x95a4, Data3: 0x41aa, Data4: [8]byte{0x93, 0x03, 0x24, 0x6a, 0x7f, 0xc6, 0xee, 0xf1}}
	encForceKey       = windows.GUID{Data1: 0x398c1b98, Data2: 0x8353, Data3: 0x475a, Data4: [8]byte{0x9e, 0xf2, 0x8f, 0x26, 0x5d, 0x26, 0x03, 0x45}}
)

const (
	codecSetValue      = 9
	sampleToContiguous = 41

	// What the encoder takes, and what every phone decodes.
	encMinSide = 64
	encMaxW    = 4096
	encMaxH    = 2304
)

// comVariant is a VARIANT holding a number, as on 64-bit Windows.
type comVariant struct {
	kind uint16
	_    [3]uint16
	val  uint64
	_    uint64
}

// mfEncoder encodes one H.264 stream of one size. It stays on the thread it was made on.
type mfEncoder struct {
	t, api  uintptr // IMFTransform, ICodecAPI
	w, h    int
	bitrate int
	info    mftOutputInfo
	began   time.Time
	last    int64
	headers []byte // the stream's parameter sets, for keyframes that come without
}

func (e *mfEncoder) set(what *windows.GUID, v uint32) uintptr {
	va := comVariant{kind: 19, val: uint64(v)} // VT_UI4
	return comCall(e.api, codecSetValue, uintptr(unsafe.Pointer(what)), uintptr(unsafe.Pointer(&va)))
}

func newMFEncoder(w, h, bitrate, fps int) (e *mfEncoder, err error) {
	if err := mfStart(); err != nil {
		return nil, err
	}
	if w < encMinSide || h < encMinSide || w > encMaxW || h > encMaxH || w&1 != 0 || h&1 != 0 {
		return nil, fmt.Errorf("no H.264 at %d×%d", w, h)
	}
	e = &mfEncoder{w: w, h: h, bitrate: bitrate, began: time.Now(), last: -1}
	defer func() {
		if err != nil {
			e.close()
			e = nil
		}
	}()
	const inProcess = 1
	if hr, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidH264Encoder)), 0, inProcess,
		uintptr(unsafe.Pointer(&iidIMFTransform)), uintptr(unsafe.Pointer(&e.t))); comFailed(hr) {
		return e, hrErr("H.264 encoder", hr)
	}
	if hr := comCall(e.t, comQueryInterface, uintptr(unsafe.Pointer(&iidICodecAPI)), uintptr(unsafe.Pointer(&e.api))); comFailed(hr) {
		return e, hrErr("ICodecAPI", hr)
	}
	// Before the types: these can't change later. What an older Windows doesn't know it leaves out.
	const unconstrained = 2
	low := comVariant{kind: 11, val: 0xffff} // VT_BOOL, true
	comCall(e.api, codecSetValue, uintptr(unsafe.Pointer(&mfLowLatency)), uintptr(unsafe.Pointer(&low)))
	e.set(&encRateControl, unconstrained)
	e.set(&encMeanBitrate, uint32(bitrate))
	e.set(&encQualityVsSpeed, 33)
	e.set(&encGOP, 3600) // keyframes are asked for

	mediaType := func(sub *windows.GUID, more func(t uintptr)) (uintptr, error) {
		var t uintptr
		if hr, _, _ := pMFCreateMediaType.Call(uintptr(unsafe.Pointer(&t))); comFailed(hr) {
			return 0, hrErr("MFCreateMediaType", hr)
		}
		comCall(t, attrSetGUID, uintptr(unsafe.Pointer(&mfMTMajorType)), uintptr(unsafe.Pointer(&mfVideo)))
		comCall(t, attrSetGUID, uintptr(unsafe.Pointer(&mfMTSubtype)), uintptr(unsafe.Pointer(sub)))
		u64 := func(k *windows.GUID, a, b int) {
			comCall(t, attrSetUINT64, uintptr(unsafe.Pointer(k)), uintptr(uint64(a)<<32|uint64(b)))
		}
		u32 := func(k *windows.GUID, v uintptr) { comCall(t, attrSetUINT32, uintptr(unsafe.Pointer(k)), v) }
		u64(&mfMTFrameSize, w, h)
		u64(&mfMTFrameRate, min(60, max(10, fps)), 1)
		u64(&mfMTPixelAspect, 1, 1)
		u32(&mfMTInterlace, 2) // progressive
		u32(&mfMTYUVMatrix, 1) // BT.709, as its primaries (2) and curve (5)
		u32(&mfMTPrimaries, 2)
		u32(&mfMTTransfer, 5)
		u32(&mfMTNominalRange, 2) // 16 to 235
		if more != nil {
			more(t)
		}
		return t, nil
	}
	out, err := mediaType(&mfH264, func(t uintptr) {
		const high = 100
		comCall(t, attrSetUINT32, uintptr(unsafe.Pointer(&mfMTAvgBitrate)), uintptr(bitrate))
		comCall(t, attrSetUINT32, uintptr(unsafe.Pointer(&mfMTProfile)), high)
	})
	if err != nil {
		return e, err
	}
	defer comFree(&out)
	if hr := comCall(e.t, mftSetOutputType, 0, out, 0); comFailed(hr) {
		return e, hrErr("SetOutputType", hr)
	}
	in, err := mediaType(&mfNV12, nil)
	if err != nil {
		return e, err
	}
	defer comFree(&in)
	if hr := comCall(e.t, mftSetInputType, 0, in, 0); comFailed(hr) {
		return e, hrErr("SetInputType", hr)
	}
	if hr := comCall(e.t, mftGetOutputStreamInfo, 0, uintptr(unsafe.Pointer(&e.info))); comFailed(hr) {
		return e, hrErr("GetOutputStreamInfo", hr)
	}
	comCall(e.t, mftProcessMessage, mftBeginStreaming, 0)
	comCall(e.t, mftProcessMessage, mftStartOfStream, 0)
	return e, nil
}

func (e *mfEncoder) close() {
	comFree(&e.api)
	comFree(&e.t)
}

func (e *mfEncoder) setBitrate(b int) {
	if b != e.bitrate {
		e.bitrate = b
		e.set(&encMeanBitrate, uint32(b))
	}
}

// encode puts one picture in and returns it as H.264 (Annex B); nothing when the encoder kept it.
func (e *mfEncoder) encode(pix []byte, stride int, lay pixelLayout, forceKey bool) (data []byte, key bool, err error) {
	n := e.w * e.h * 3 / 2
	sample, buf, err := mfSample(n)
	if err != nil {
		return nil, false, err
	}
	defer comFree(&sample)
	defer comFree(&buf)
	var p uintptr
	if hr := comCall(buf, bufferLock, uintptr(unsafe.Pointer(&p)), 0, 0); comFailed(hr) {
		return nil, false, hrErr("Lock", hr)
	}
	toNV12(unsafe.Slice((*byte)(nativePtr(p)), n), e.w, pix, stride, e.w, e.h, lay)
	comCall(buf, bufferUnlock)
	comCall(buf, bufferSetCurrentLength, uintptr(n))
	at := max(e.last+1, int64(time.Since(e.began)/100)) // in 100 ns
	e.last = at
	comCall(sample, sampleSetTime, uintptr(at))
	comCall(sample, sampleSetDuration, uintptr(time.Second/100/60))
	if forceKey {
		e.set(&encForceKey, 1)
	}
	if hr := comCall(e.t, mftProcessInput, 0, sample, 0); comFailed(hr) {
		return nil, false, hrErr("ProcessInput", hr)
	}
	for {
		b, more, err := e.takeOutput()
		if err != nil {
			return nil, false, err
		}
		if !more {
			break
		}
		data = append(data, b...)
	}
	if len(data) == 0 {
		return nil, false, nil
	}
	key = protocol.H264IsKeyframe(data)
	if key {
		if sets := h264Headers(data); sets != nil {
			e.headers = sets
		} else {
			data = append(append([]byte(nil), e.headers...), data...)
		}
	}
	return data, key, nil
}

func (e *mfEncoder) takeOutput() ([]byte, bool, error) {
	var out mftOutputBuffer
	var mine uintptr
	if e.info.flags&(mftProvidesSamples|mftCanProvideSample) == 0 {
		s, b, err := mfSample(max(int(e.info.size), e.w*e.h*3/2))
		if err != nil {
			return nil, false, err
		}
		comFree(&b)
		mine, out.sample = s, s
	}
	defer comFree(&mine)
	var status uint32
	hr := comCall(e.t, mftProcessOutput, 0, 1, uintptr(unsafe.Pointer(&out)), uintptr(unsafe.Pointer(&status)))
	comFree(&out.events)
	if out.sample != mine {
		defer comFree(&out.sample)
	}
	switch {
	case uint32(hr) == mfENeedMoreInput:
		return nil, false, nil
	case comFailed(hr):
		return nil, false, hrErr("ProcessOutput", hr)
	case out.sample == 0:
		return nil, false, errors.New("ProcessOutput gave nothing")
	}
	var buf, p uintptr
	if hr := comCall(out.sample, sampleToContiguous, uintptr(unsafe.Pointer(&buf))); comFailed(hr) {
		return nil, false, hrErr("ConvertToContiguousBuffer", hr)
	}
	defer comFree(&buf)
	var n uint32
	if hr := comCall(buf, bufferLock, uintptr(unsafe.Pointer(&p)), 0, uintptr(unsafe.Pointer(&n))); comFailed(hr) {
		return nil, false, hrErr("Lock", hr)
	}
	defer comCall(buf, bufferUnlock)
	return append([]byte(nil), unsafe.Slice((*byte)(nativePtr(p)), int(n))...), true, nil
}
