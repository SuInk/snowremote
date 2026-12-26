package platform

import (
	"errors"
	"fmt"
	"log"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The graphics card's own H.264 encoder (NVIDIA, AMD, Intel and Qualcomm each bring one to Media
// Foundation). It works on its own and says by events when it wants a picture and when it has one.
// A picture that doesn't come out before the next goes in would always be seen one late, so one that
// keeps them, or fails in any way, is left for Windows' own.

var (
	pMFTEnumEx = mfplatDLL.NewProc("MFTEnumEx")

	mftFriendlyName   = windows.GUID{Data1: 0x314ffbae, Data2: 0x5b41, Data3: 0x4c95, Data4: [8]byte{0x9c, 0x19, 0x4e, 0x7d, 0x58, 0x6f, 0xac, 0xe3}}
	mftVideoEncoders  = windows.GUID{Data1: 0xf79eac7d, Data2: 0xe545, Data3: 0x4387, Data4: [8]byte{0xbd, 0xee, 0xd6, 0x47, 0xd7, 0xbd, 0xe4, 0x2a}}
	mftAsyncUnlock    = windows.GUID{Data1: 0xe5666d6b, Data2: 0x3422, Data3: 0x4eb6, Data4: [8]byte{0xa4, 0x21, 0xda, 0x7d, 0xb1, 0xf8, 0xe2, 0x07}}
	iidEventGenerator = windows.GUID{Data1: 0x2cd0bd52, Data2: 0xbcd5, Data3: 0x4b89, Data4: [8]byte{0xb6, 0x2c, 0xea, 0xdc, 0x0c, 0x03, 0x1e, 0x7d}}
	encMinQP          = windows.GUID{Data1: 0x0ee22c6a, Data2: 0xa37c, Data3: 0x4568, Data4: [8]byte{0xb5, 0xf1, 0x9d, 0x4c, 0x2b, 0x3a, 0xb8, 0x86}}
	encBPictures      = windows.GUID{Data1: 0x8d390aac, Data2: 0xdc5c, Data3: 0x4200, Data4: [8]byte{0xb5, 0x7f, 0x81, 0x4d, 0x04, 0xba, 0xba, 0xb2}}
)

const (
	activateObject   = 33
	activateShutdown = 34
	eventsGet        = 3
	eventGetType     = 33

	mfENoEvents = 0xc00d3e80

	transformNeedInput  = 601
	transformHaveOutput = 602
)

// cardFinest is the finest a graphics card may encode (H.264's QP, less is finer). Left alone, it
// spends all the bits it is allowed on what no one can see, such as the noise of a moving wallpaper;
// Windows' own encoder stops by itself.
var cardFinest uint32 = 22

// cardCantEncode: its encoder never gave a picture. Not tried again.
var cardCantEncode atomic.Bool

// cardEncoders are the graphics cards' H.264 encoders, Windows' choice first.
func cardEncoders() []uintptr { return h264Encoders(0x4 | 0x40) } // hardware, sorted

// h264Encoders are those of a kind (MFT_ENUM_FLAG), as IMFActivate. The caller frees them.
func h264Encoders(kind uintptr) []uintptr {
	if mfStart() != nil || pMFTEnumEx.Find() != nil {
		return nil
	}
	type typeInfo struct{ major, sub windows.GUID }
	in, out := typeInfo{mfVideo, mfNV12}, typeInfo{mfVideo, mfH264}
	var list uintptr
	var n uint32
	var hr uintptr
	pin, pout := uintptr(unsafe.Pointer(&in)), uintptr(unsafe.Pointer(&out))
	if category := mftVideoEncoders; runtime.GOARCH == "arm64" { // the GUID itself in two registers
		two := *(*[2]uint64)(unsafe.Pointer(&category))
		hr, _, _ = pMFTEnumEx.Call(uintptr(two[0]), uintptr(two[1]), kind, pin, pout, uintptr(unsafe.Pointer(&list)), uintptr(unsafe.Pointer(&n)))
	} else {
		hr, _, _ = pMFTEnumEx.Call(uintptr(unsafe.Pointer(&category)), kind, pin, pout, uintptr(unsafe.Pointer(&list)), uintptr(unsafe.Pointer(&n)))
	}
	runtime.KeepAlive(&in)
	runtime.KeepAlive(&out)
	if comFailed(hr) || list == 0 {
		return nil
	}
	defer pCoTaskMemFree.Call(list)
	return append([]uintptr(nil), unsafe.Slice((*uintptr)(nativePtr(list)), int(n))...)
}

var sayEncoder, sayQP sync.Once

// newWinEncoder is the graphics card's encoder when it may be and there is one, else Windows' own.
func newWinEncoder(w, h, bitrate, fps int, card bool) (*mfEncoder, error) {
	if card && !cardCantEncode.Load() {
		acts := cardEncoders()
		var found *mfEncoder
		for i := range acts {
			if found == nil {
				e, err := makeEncoder(acts[i], w, h, bitrate, fps)
				if err == nil {
					found = e
					e.name = encoderBrand(friendlyName(acts[i]))
					sayEncoder.Do(func() { log.Printf("Windows 图形: 视频由显卡编码（%s），%d×%d", e.name, w, h) })
				} else {
					log.Printf("Windows 图形: 显卡的编码器用不了：%v", err)
				}
			}
			comFree(&acts[i])
		}
		if found != nil {
			return found, nil
		}
	}
	return newMFEncoder(w, h, bitrate, fps)
}

func (e *mfEncoder) onCard() bool { return e.events != 0 }

// friendlyName is the name an encoder (IMFActivate) goes by, "" when it has none.
func friendlyName(act uintptr) string {
	var buf [128]uint16
	var n uint32
	if hr := comCall(act, attrGetString, uintptr(unsafe.Pointer(&mftFriendlyName)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n))); comFailed(hr) {
		return ""
	}
	return windows.UTF16ToString(buf[:])
}

// activate makes the transform of act and lets it be used as an encoder of its kind is.
func (e *mfEncoder) activate(act uintptr) error {
	if hr := comCall(act, activateObject, uintptr(unsafe.Pointer(&iidIMFTransform)), uintptr(unsafe.Pointer(&e.t))); comFailed(hr) {
		return hrErr("ActivateObject", hr)
	}
	comCall(act, comAddRef)
	e.act = act
	var attrs uintptr
	if hr := comCall(e.t, mftGetAttributes, uintptr(unsafe.Pointer(&attrs))); comFailed(hr) {
		return hrErr("GetAttributes", hr)
	}
	defer comFree(&attrs)
	if hr := comCall(attrs, attrSetUINT32, uintptr(unsafe.Pointer(&mftAsyncUnlock)), 1); comFailed(hr) {
		return hrErr("unlock", hr)
	}
	comCall(attrs, attrSetUINT32, uintptr(unsafe.Pointer(&mfLowLatency)), 1)
	if hr := comCall(e.t, comQueryInterface, uintptr(unsafe.Pointer(&iidEventGenerator)), uintptr(unsafe.Pointer(&e.events))); comFailed(hr) {
		return hrErr("IMFMediaEventGenerator", hr)
	}
	return nil
}

// await reads the encoder's events until n is above zero.
func (e *mfEncoder) await(n *int, until time.Time) error {
	for *n <= 0 {
		const noWait = 1
		var ev uintptr
		hr := comCall(e.events, eventsGet, noWait, uintptr(unsafe.Pointer(&ev)))
		if uint32(hr) == mfENoEvents {
			if time.Now().After(until) {
				return errors.New("the graphics card's encoder takes too long")
			}
			time.Sleep(200 * time.Microsecond)
			continue
		}
		if comFailed(hr) {
			return hrErr("GetEvent", hr)
		}
		var kind uint32
		comCall(ev, eventGetType, uintptr(unsafe.Pointer(&kind)))
		comFree(&ev)
		switch kind {
		case transformNeedInput:
			e.needs++
		case transformHaveOutput:
			e.has++
		}
	}
	return nil
}

func (e *mfEncoder) onCardEncode(sample uintptr, forceKey bool) (data []byte, key bool, err error) {
	patience := 500 * time.Millisecond
	if e.outs == 0 {
		patience = 2 * time.Second
	}
	until := time.Now().Add(patience)
	if err := e.await(&e.needs, until); err != nil {
		return nil, false, err
	}
	if hr := comCall(e.t, mftProcessInput, 0, sample, 0); comFailed(hr) {
		return nil, false, hrErr("ProcessInput", hr)
	}
	e.needs--
	for range 4 { // the first may only say what the output is like
		if err := e.await(&e.has, until); err != nil {
			return nil, false, err
		}
		e.has--
		if data, _, err = e.takeOutput(); err != nil {
			return nil, false, err
		}
		if len(data) > 0 {
			break
		}
	}
	if len(data) == 0 {
		return nil, false, errors.New("the graphics card's encoder gave nothing")
	}
	data, key = e.withHeaders(plainH264(data))
	switch {
	case key:
		e.keyOwed = 0
	case e.outs == 0:
		return nil, false, errors.New("the first picture isn't a keyframe")
	case forceKey || e.keyOwed > 0:
		// Whoever watches sees nothing until one comes.
		if e.keyOwed++; e.keyOwed > 5 {
			return nil, false, fmt.Errorf("no keyframe in %d pictures", e.keyOwed)
		}
	}
	e.outs++
	return data, key, nil
}

// acceptOutput takes the output the encoder now says it has.
func (e *mfEncoder) acceptOutput() error {
	var t uintptr
	if hr := comCall(e.t, mftGetOutputAvailableType, 0, 0, uintptr(unsafe.Pointer(&t))); comFailed(hr) {
		return hrErr("GetOutputAvailableType", hr)
	}
	defer comFree(&t)
	if hr := comCall(e.t, mftSetOutputType, 0, t, 0); comFailed(hr) {
		return hrErr("SetOutputType", hr)
	}
	if hr := comCall(e.t, mftGetOutputStreamInfo, 0, uintptr(unsafe.Pointer(&e.info))); comFailed(hr) {
		return hrErr("GetOutputStreamInfo", hr)
	}
	return nil
}
