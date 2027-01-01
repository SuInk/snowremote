package platform

import (
	"errors"
	"fmt"
	"log"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"anyremote/internal/protocol"
)

// Windows' own H.264 decoder (Media Foundation's), on the graphics card where that can, else on the
// processor: nothing to install. Its HEVC decoder isn't on every computer and has no 4:4:4, so
// computers are asked for H.264 here.

var (
	mfplatDLL = windows.NewLazySystemDLL("mfplat.dll")
	d3d11DLL  = windows.NewLazySystemDLL("d3d11.dll")
	ole32DLL  = windows.NewLazySystemDLL("ole32.dll")

	pMFStartup                 = mfplatDLL.NewProc("MFStartup")
	pMFCreateMediaType         = mfplatDLL.NewProc("MFCreateMediaType")
	pMFCreateSample            = mfplatDLL.NewProc("MFCreateSample")
	pMFCreateMemoryBuffer      = mfplatDLL.NewProc("MFCreateMemoryBuffer")
	pMFCreateDXGIDeviceManager = mfplatDLL.NewProc("MFCreateDXGIDeviceManager")
	pD3D11CreateDevice         = d3d11DLL.NewProc("D3D11CreateDevice")
	pCoInitializeEx            = ole32DLL.NewProc("CoInitializeEx")
	pCoCreateInstance          = ole32DLL.NewProc("CoCreateInstance")
)

func mfFormat(fourcc string) windows.GUID {
	c := []byte(fourcc)
	return windows.GUID{Data1: uint32(c[0]) | uint32(c[1])<<8 | uint32(c[2])<<16 | uint32(c[3])<<24,
		Data3: 0x10, Data4: [8]byte{0x80, 0, 0, 0xaa, 0, 0x38, 0x9b, 0x71}}
}

var (
	clsidH264Decoder  = windows.GUID{Data1: 0x62ce7e72, Data2: 0x4c71, Data3: 0x4d20, Data4: [8]byte{0xb1, 0x5d, 0x45, 0x28, 0x31, 0xa8, 0x7d, 0x9d}}
	iidIMFTransform   = windows.GUID{Data1: 0xbf94c121, Data2: 0x5b05, Data3: 0x4e6f, Data4: [8]byte{0x80, 0x00, 0xba, 0x59, 0x89, 0x61, 0x41, 0x4d}}
	iidIMF2DBuffer2   = windows.GUID{Data1: 0x33ae5ea6, Data2: 0x4316, Data3: 0x436f, Data4: [8]byte{0x8d, 0xdd, 0xd7, 0x3d, 0x22, 0xf8, 0x29, 0xec}}
	iidD3DMultithread = windows.GUID{Data1: 0x9b7e4e00, Data2: 0x342c, Data3: 0x4106, Data4: [8]byte{0xa1, 0x9f, 0x4f, 0x27, 0x04, 0xf6, 0x89, 0xf0}}
	mfLowLatency      = windows.GUID{Data1: 0x9c27891a, Data2: 0xed7a, Data3: 0x40e1, Data4: [8]byte{0x88, 0xe8, 0xb2, 0x27, 0x27, 0xa0, 0x24, 0xee}}
	mfD3D11Aware      = windows.GUID{Data1: 0x206b4fc8, Data2: 0xfcf9, Data3: 0x4c51, Data4: [8]byte{0xaf, 0xe3, 0x97, 0x64, 0x36, 0x9e, 0x33, 0xa0}}
	mfMTMajorType     = windows.GUID{Data1: 0x48eba18e, Data2: 0xf8c9, Data3: 0x4687, Data4: [8]byte{0xbf, 0x11, 0x0a, 0x74, 0xc9, 0xf9, 0x6a, 0x8f}}
	mfMTSubtype       = windows.GUID{Data1: 0xf7e34c9a, Data2: 0x42e8, Data3: 0x4714, Data4: [8]byte{0xb7, 0x4b, 0xcb, 0x29, 0xd7, 0x2c, 0x35, 0xe5}}
	mfMTFrameSize     = windows.GUID{Data1: 0x1652c33d, Data2: 0xd6b2, Data3: 0x4012, Data4: [8]byte{0xb8, 0x34, 0x72, 0x03, 0x08, 0x49, 0xa3, 0x7d}}
	mfMTDefaultStride = windows.GUID{Data1: 0x644b4e48, Data2: 0x1e02, Data3: 0x4516, Data4: [8]byte{0xb0, 0xeb, 0xc0, 0x1c, 0xa9, 0xd4, 0x9a, 0xc6}}
	mfMTYUVMatrix     = windows.GUID{Data1: 0x3e23d450, Data2: 0x2c75, Data3: 0x4d25, Data4: [8]byte{0xa0, 0x0e, 0xb9, 0x16, 0x70, 0xd1, 0x23, 0x27}}
	mfVideo           = mfFormat("vids")
	mfH264            = mfFormat("H264")
	mfNV12            = mfFormat("NV12")
)

// Methods by their places in the interfaces' tables.
const (
	comQueryInterface = 0
	comAddRef         = 1
	comRelease        = 2

	attrGetUINT32 = 7
	attrGetUINT64 = 8
	attrGetGUID   = 10
	attrGetString = 12
	attrSetUINT32 = 21
	attrSetUINT64 = 22
	attrSetGUID   = 24

	sampleSetTime          = 36
	sampleSetDuration      = 38
	sampleGetBufferByIndex = 40
	sampleAddBuffer        = 42

	bufferLock             = 3
	bufferUnlock           = 4
	bufferSetCurrentLength = 6

	buffer2DUnlock   = 4
	buffer2DLockSize = 10

	mftGetOutputStreamInfo    = 7
	mftGetAttributes          = 8
	mftGetOutputAvailableType = 14
	mftSetInputType           = 15
	mftSetOutputType          = 16
	mftProcessMessage         = 23
	mftProcessInput           = 24
	mftProcessOutput          = 25

	managerResetDevice      = 7
	multithreadSetProtected = 5
)

const (
	mfENeedMoreInput = 0xc00d6d72
	mfEStreamChange  = 0xc00d6d61

	mftSetD3DManager    = 2
	mftBeginStreaming   = 0x10000000
	mftStartOfStream    = 0x10000003
	mftProvidesSamples  = 0x100
	mftCanProvideSample = 0x200
)

// The H.264 decoder takes pictures from 48×48 up to these.
const (
	mfMinSide = 48
	mfMaxW    = nativeMaxW
	mfMaxH    = nativeMaxH
)

// mfMaxWait is how many pictures may go in before the first comes out.
const mfMaxWait = 10

type mftOutputInfo struct{ flags, size, align uint32 }

type mftOutputBuffer struct {
	stream uint32
	sample uintptr
	status uint32
	events uintptr
}

func comFailed(hr uintptr) bool { return int32(uint32(hr)) < 0 }

// comCall calls method i of a COM object. Pointers turned into uintptr in the call stay valid until
// it returns.
//
//go:uintptrescapes
func comCall(obj uintptr, i int, args ...uintptr) uintptr {
	table := *(*uintptr)(nativePtr(obj))
	fn := *(*uintptr)(nativePtr(table + uintptr(i)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

// nativePtr is the pointer of an address outside Go's memory.
func nativePtr(a uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&a)) }

func comFree(p *uintptr) {
	if *p != 0 {
		comCall(*p, comRelease)
		*p = 0
	}
}

func hrErr(what string, hr uintptr) error { return fmt.Errorf("%s: %#x", what, uint32(hr)) }

// mfStart loads Media Foundation. An N edition of Windows without its media pack has none.
var mfStart = sync.OnceValue(func() error {
	if unsafe.Sizeof(uintptr(0)) == 4 {
		return errors.New("use JPEG on 32-bit Windows")
	}
	for _, p := range []*windows.LazyProc{pMFStartup, pMFCreateMediaType, pMFCreateSample, pMFCreateMemoryBuffer, pCoInitializeEx, pCoCreateInstance} {
		if err := p.Find(); err != nil {
			return err
		}
	}
	const version, lite = 0x00020070, 1
	if hr, _, _ := pMFStartup.Call(version, lite); comFailed(hr) {
		return hrErr("MFStartup", hr)
	}
	return nil
})

// mfThread runs f on a thread of its own with COM on it.
func mfThread(f func()) {
	go func() {
		runtime.LockOSThread() // the thread ends with this goroutine, and COM on it
		const multithreaded = 0
		pCoInitializeEx.Call(0, multithreaded)
		f()
	}()
}

func newMFTransform() (uintptr, error) {
	var t uintptr
	const inProcess = 1
	if hr, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidH264Decoder)), 0, inProcess,
		uintptr(unsafe.Pointer(&iidIMFTransform)), uintptr(unsafe.Pointer(&t))); comFailed(hr) {
		return 0, hrErr("H.264 decoder", hr)
	}
	return t, nil
}

// mfAvailable says whether this Windows has its H.264 decoder.
var mfAvailable = sync.OnceValue(func() bool {
	if mfStart() != nil {
		return false
	}
	ok := make(chan bool)
	mfThread(func() {
		t, err := newMFTransform()
		comFree(&t)
		ok <- err == nil
	})
	return <-ok
})

// mfDecoder decodes one H.264 stream of one size. All but its fields' owner thread stay out: use it
// through mfWorker.
type mfDecoder struct {
	t            uintptr // IMFTransform
	dev, ctx, mg uintptr // the Direct3D device and its manager; 0 on the processor
	w, h         int     // the pictures', as sent
	cw, ch       int     // with the padding the decoder adds
	stride       int     // of pictures in plain memory
	bt601        bool
	info         mftOutputInfo
	n, outs      int64 // pictures in, and out
}

func newMFDecoder(w, h int, gpu bool) (d *mfDecoder, err error) {
	if w < mfMinSide || h < mfMinSide || w > mfMaxW || h > mfMaxH {
		return nil, fmt.Errorf("no H.264 decoding at %d×%d", w, h)
	}
	d = &mfDecoder{w: w, h: h}
	defer func() {
		if err != nil {
			d.close()
			d = nil
		}
	}()
	if d.t, err = newMFTransform(); err != nil {
		return d, err
	}
	var attrs uintptr
	if hr := comCall(d.t, mftGetAttributes, uintptr(unsafe.Pointer(&attrs))); comFailed(hr) {
		return d, hrErr("GetAttributes", hr)
	}
	defer comFree(&attrs)
	// Each picture out as soon as it is in, not after the ones that could come before it.
	if hr := comCall(attrs, attrSetUINT32, uintptr(unsafe.Pointer(&mfLowLatency)), 1); comFailed(hr) {
		return d, hrErr("low latency", hr)
	}
	if gpu {
		if err = d.useGPU(attrs); err != nil {
			return d, err
		}
	}

	var in uintptr
	if hr, _, _ := pMFCreateMediaType.Call(uintptr(unsafe.Pointer(&in))); comFailed(hr) {
		return d, hrErr("MFCreateMediaType", hr)
	}
	defer comFree(&in)
	comCall(in, attrSetGUID, uintptr(unsafe.Pointer(&mfMTMajorType)), uintptr(unsafe.Pointer(&mfVideo)))
	comCall(in, attrSetGUID, uintptr(unsafe.Pointer(&mfMTSubtype)), uintptr(unsafe.Pointer(&mfH264)))
	comCall(in, attrSetUINT64, uintptr(unsafe.Pointer(&mfMTFrameSize)), uintptr(uint64(w)<<32|uint64(h)))
	if hr := comCall(d.t, mftSetInputType, 0, in, 0); comFailed(hr) {
		return d, hrErr("SetInputType", hr)
	}
	if err = d.chooseOutput(); err != nil {
		return d, err
	}
	comCall(d.t, mftProcessMessage, mftBeginStreaming, 0)
	comCall(d.t, mftProcessMessage, mftStartOfStream, 0)
	return d, nil
}

// useGPU gives the decoder a Direct3D 11 device to decode on.
func (d *mfDecoder) useGPU(attrs uintptr) error {
	var aware uint32
	if hr := comCall(attrs, attrGetUINT32, uintptr(unsafe.Pointer(&mfD3D11Aware)), uintptr(unsafe.Pointer(&aware))); comFailed(hr) || aware == 0 {
		return errors.New("the decoder has no Direct3D 11")
	}
	if err := pD3D11CreateDevice.Find(); err != nil {
		return err
	}
	if err := pMFCreateDXGIDeviceManager.Find(); err != nil {
		return err
	}
	const hardware, videoSupport, sdk = 1, 0x800, 7
	levels := []uint32{0xb100, 0xb000, 0xa100, 0xa000, 0x9300} // 11.1 to 9.3
	create := func(ls []uint32) uintptr {
		hr, _, _ := pD3D11CreateDevice.Call(0, hardware, 0, videoSupport, uintptr(unsafe.Pointer(&ls[0])), uintptr(len(ls)), sdk,
			uintptr(unsafe.Pointer(&d.dev)), 0, uintptr(unsafe.Pointer(&d.ctx)))
		return hr
	}
	hr := create(levels)
	if comFailed(hr) {
		hr = create(levels[1:]) // one that doesn't know 11.1
	}
	if comFailed(hr) {
		return hrErr("D3D11CreateDevice", hr)
	}
	// The decoder uses the device from threads of its own.
	var mt uintptr
	if hr := comCall(d.dev, comQueryInterface, uintptr(unsafe.Pointer(&iidD3DMultithread)), uintptr(unsafe.Pointer(&mt))); comFailed(hr) {
		return hrErr("ID3D10Multithread", hr)
	}
	comCall(mt, multithreadSetProtected, 1)
	comFree(&mt)
	var token uint32
	if hr, _, _ := pMFCreateDXGIDeviceManager.Call(uintptr(unsafe.Pointer(&token)), uintptr(unsafe.Pointer(&d.mg))); comFailed(hr) {
		return hrErr("MFCreateDXGIDeviceManager", hr)
	}
	if hr := comCall(d.mg, managerResetDevice, d.dev, uintptr(token)); comFailed(hr) {
		return hrErr("ResetDevice", hr)
	}
	if hr := comCall(d.t, mftProcessMessage, mftSetD3DManager, d.mg); comFailed(hr) {
		return hrErr("the decoder with Direct3D", hr)
	}
	return nil
}

// chooseOutput asks for NV12 pictures and reads their layout: at the start, and when the decoder
// has read the stream's own.
func (d *mfDecoder) chooseOutput() error {
	for i := uintptr(0); ; i++ {
		var mt uintptr
		if hr := comCall(d.t, mftGetOutputAvailableType, 0, i, uintptr(unsafe.Pointer(&mt))); comFailed(hr) {
			return hrErr("no NV12 pictures", hr)
		}
		var sub windows.GUID
		comCall(mt, attrGetGUID, uintptr(unsafe.Pointer(&mfMTSubtype)), uintptr(unsafe.Pointer(&sub)))
		if sub != mfNV12 {
			comFree(&mt)
			continue
		}
		hr := comCall(d.t, mftSetOutputType, 0, mt, 0)
		var size uint64
		var stride, matrix uint32
		comCall(mt, attrGetUINT64, uintptr(unsafe.Pointer(&mfMTFrameSize)), uintptr(unsafe.Pointer(&size)))
		comCall(mt, attrGetUINT32, uintptr(unsafe.Pointer(&mfMTDefaultStride)), uintptr(unsafe.Pointer(&stride)))
		comCall(mt, attrGetUINT32, uintptr(unsafe.Pointer(&mfMTYUVMatrix)), uintptr(unsafe.Pointer(&matrix)))
		comFree(&mt)
		if comFailed(hr) {
			return hrErr("SetOutputType", hr)
		}
		d.cw, d.ch = int(size>>32), int(uint32(size))
		if d.stride = int(int32(stride)); d.stride < d.cw {
			d.stride = d.cw
		}
		d.bt601 = matrix == 2 // MFVideoTransferMatrix_BT601
		if hr := comCall(d.t, mftGetOutputStreamInfo, 0, uintptr(unsafe.Pointer(&d.info))); comFailed(hr) {
			return hrErr("GetOutputStreamInfo", hr)
		}
		return nil
	}
}

func (d *mfDecoder) close() {
	if d.t != 0 && d.mg != 0 {
		comCall(d.t, mftProcessMessage, mftSetD3DManager, 0)
	}
	comFree(&d.t)
	comFree(&d.mg)
	comFree(&d.ctx)
	comFree(&d.dev)
}

// mfSample is a sample with an empty buffer of n bytes.
func mfSample(n int) (sample, buf uintptr, err error) {
	if hr, _, _ := pMFCreateMemoryBuffer.Call(uintptr(n), uintptr(unsafe.Pointer(&buf))); comFailed(hr) {
		return 0, 0, hrErr("MFCreateMemoryBuffer", hr)
	}
	if hr, _, _ := pMFCreateSample.Call(uintptr(unsafe.Pointer(&sample))); comFailed(hr) {
		comFree(&buf)
		return 0, 0, hrErr("MFCreateSample", hr)
	}
	comCall(sample, sampleAddBuffer, buf)
	return sample, buf, nil
}

// decode puts one picture in and leaves the newest one out in pic; got is false when none is yet.
func (d *mfDecoder) decode(data []byte, pic *VideoPicture) (got bool, err error) {
	sample, buf, err := mfSample(len(data))
	if err != nil {
		return false, err
	}
	defer comFree(&sample)
	defer comFree(&buf)
	var p uintptr
	if hr := comCall(buf, bufferLock, uintptr(unsafe.Pointer(&p)), 0, 0); comFailed(hr) {
		return false, hrErr("Lock", hr)
	}
	in := unsafe.Slice((*byte)(nativePtr(p)), len(data))
	copy(in, data)
	capH264Level(in)
	comCall(buf, bufferUnlock)
	comCall(buf, bufferSetCurrentLength, uintptr(len(data)))
	const frame = int64(time.Second / 100 / 60) // in 100 ns; only the order matters
	comCall(sample, sampleSetTime, uintptr(d.n*frame))
	comCall(sample, sampleSetDuration, uintptr(frame))
	d.n++
	if hr := comCall(d.t, mftProcessInput, 0, sample, 0); comFailed(hr) {
		return false, hrErr("ProcessInput", hr)
	}
	for {
		more, err := d.takeOutput(pic)
		if err != nil {
			return false, err
		}
		if !more {
			if d.outs == 0 && d.n >= mfMaxWait {
				return false, fmt.Errorf("%d pictures in, none out", d.n)
			}
			return got, nil
		}
		got = true
		d.outs++
	}
}

// takeOutput reads one decoded picture into pic; false when the decoder has none ready.
func (d *mfDecoder) takeOutput(pic *VideoPicture) (bool, error) {
	for range 8 { // a change of layout comes once or twice, not forever
		var out mftOutputBuffer
		var mine uintptr
		if d.info.flags&(mftProvidesSamples|mftCanProvideSample) == 0 {
			s, b, err := mfSample(int(d.info.size))
			if err != nil {
				return false, err
			}
			comFree(&b)
			mine, out.sample = s, s
		}
		var status uint32
		hr := comCall(d.t, mftProcessOutput, 0, 1, uintptr(unsafe.Pointer(&out)), uintptr(unsafe.Pointer(&status)))
		comFree(&out.events)
		var err error
		switch {
		case uint32(hr) == mfENeedMoreInput:
		case uint32(hr) == mfEStreamChange:
			err = d.chooseOutput()
		case comFailed(hr):
			err = hrErr("ProcessOutput", hr)
		case out.sample == 0:
			err = errors.New("ProcessOutput gave no picture")
		default:
			err = d.read(out.sample, pic)
		}
		if out.sample != mine {
			comFree(&out.sample)
		}
		comFree(&mine)
		if err != nil || uint32(hr) == mfENeedMoreInput {
			return false, err
		}
		if uint32(hr) != mfEStreamChange {
			return true, nil
		}
	}
	return false, errors.New("the decoder keeps changing its output")
}

// read copies a decoded picture out, from the graphics card's memory when it is there.
func (d *mfDecoder) read(sample uintptr, pic *VideoPicture) error {
	var buf uintptr
	if hr := comCall(sample, sampleGetBufferByIndex, 0, uintptr(unsafe.Pointer(&buf))); comFailed(hr) {
		return hrErr("GetBufferByIndex", hr)
	}
	defer comFree(&buf)
	var p, start uintptr
	var n uint32
	stride, rows := d.stride, d.ch
	var b2 uintptr
	if hr := comCall(buf, comQueryInterface, uintptr(unsafe.Pointer(&iidIMF2DBuffer2)), uintptr(unsafe.Pointer(&b2))); !comFailed(hr) {
		defer comFree(&b2)
		const forReading = 1
		var pitch int32
		if hr := comCall(b2, buffer2DLockSize, forReading, uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(&pitch)),
			uintptr(unsafe.Pointer(&start)), uintptr(unsafe.Pointer(&n))); comFailed(hr) {
			return hrErr("Lock2DSize", hr)
		}
		defer comCall(b2, buffer2DUnlock)
		if pitch <= 0 || p != start {
			return fmt.Errorf("a picture with rows %d bytes apart", pitch)
		}
		// The card's picture may have more padding than the decoder says.
		stride, rows = int(pitch), int(n)/int(pitch)*2/3
	} else {
		if hr := comCall(buf, bufferLock, uintptr(unsafe.Pointer(&p)), 0, uintptr(unsafe.Pointer(&n))); comFailed(hr) {
			return hrErr("Lock", hr)
		}
		defer comCall(buf, bufferUnlock)
	}
	return copyNV12(pic, unsafe.Slice((*byte)(nativePtr(p)), int(n)), stride, rows, min(d.w, d.cw), min(d.h, d.ch), !d.bt601)
}

// mfWorker keeps the decoder of the stream now shown, on its own thread.
type mfWorker struct {
	start  sync.Once
	jobs   chan func()
	d      *mfDecoder // only on the thread, as noGPU
	noGPU  bool       // the card could not: not tried again
	reset  atomic.Bool
	onGPU  atomic.Bool // where the last decoder made decodes
	broken atomic.Bool // Windows' decoder takes pictures and shows none
}

var mfWork mfWorker

// run has the thread do f, and waits for it.
func (m *mfWorker) run(f func()) {
	m.start.Do(func() {
		m.jobs = make(chan func())
		mfThread(func() {
			for f := range m.jobs {
				f()
			}
		})
	})
	done := make(chan struct{})
	m.jobs <- func() {
		defer close(done)
		f()
	}
	<-done
}

func (m *mfWorker) drop() {
	if m.d != nil {
		m.d.close()
		m.d = nil
	}
}

// decode returns 1 with a picture, 0 with none to show yet, -1 when the stream needs a keyframe.
// Only on the thread.
func (m *mfWorker) decode(data []byte, keyframe bool, w, h int, pic *VideoPicture) int {
	if m.reset.Swap(false) || m.d != nil && (m.d.w != w || m.d.h != h) {
		m.drop()
	}
	for {
		if m.d == nil {
			if !keyframe || m.broken.Load() {
				return -1
			}
			var err error
			if !m.noGPU {
				if m.d, err = newMFDecoder(w, h, true); err != nil {
					log.Printf("video: not on the graphics card: %v", err)
				}
			}
			if m.d == nil {
				if m.d, err = newMFDecoder(w, h, false); err != nil {
					log.Printf("video: Windows' decoder: %v", err)
					return -1
				}
			}
		}
		got, err := m.d.decode(data, pic)
		if err == nil {
			// Given the card, the decoder may still decode without it, into plain memory.
			m.onGPU.Store(m.d.mg != 0 && m.d.info.flags&mftProvidesSamples != 0)
			if got {
				return 1
			}
			return 0
		}
		log.Printf("video: Windows' decoder: %v", err)
		first, shown, gpu := m.d.n == 1, m.d.outs > 0, m.d.mg != 0
		m.drop()
		switch {
		case shown:
			return -1 // the stream or the card had a hiccup: the next keyframe starts over
		case !gpu:
			if !first {
				m.broken.Store(true)
			}
			return -1
		}
		m.noGPU = true // nothing ever came from the card: the processor from now on
		if !first {
			return -1
		}
	}
}

func nativeVideo() bool { return !mfWork.broken.Load() && mfAvailable() }

func nativeOnGPU() bool { return mfWork.onGPU.Load() }

func nativeDecode(data []byte, w, h int, pic *VideoPicture) (rc int) {
	key := protocol.H264IsKeyframe(data)
	mfWork.run(func() { rc = mfWork.decode(data, key, w, h, pic) })
	return rc
}

// nativeReset ends the decoder without waiting for it.
func nativeReset() {
	mfWork.reset.Store(true)
	go mfWork.run(func() {
		if mfWork.reset.Load() {
			mfWork.drop()
		}
	})
}
