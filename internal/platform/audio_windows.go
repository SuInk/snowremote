package platform

import (
	"context"
	"errors"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The computer's sound on Windows: what goes to the default speakers, as Windows hands it out
// (WASAPI's loopback), made AAC by Windows' own encoder. Nothing to install.

var (
	clsidDeviceEnumerator = windows.GUID{Data1: 0xbcde0395, Data2: 0xe52f, Data3: 0x467c, Data4: [8]byte{0x8e, 0x3d, 0xc4, 0x57, 0x92, 0x91, 0x69, 0x2e}}
	iidDeviceEnumerator   = windows.GUID{Data1: 0xa95664d2, Data2: 0x9614, Data3: 0x4f35, Data4: [8]byte{0xa7, 0x46, 0xde, 0x8d, 0xb6, 0x36, 0x17, 0xe6}}
	iidAudioClient        = windows.GUID{Data1: 0x1cb9ad4c, Data2: 0xdbfa, Data3: 0x4c32, Data4: [8]byte{0xb1, 0x78, 0xc2, 0xf5, 0x68, 0xa7, 0x03, 0xb2}}
	iidAudioCaptureClient = windows.GUID{Data1: 0xc8adbd64, Data2: 0xe71e, Data3: 0x48a0, Data4: [8]byte{0xa4, 0xde, 0x18, 0x5c, 0x39, 0x5c, 0xd3, 0x17}}

	clsidAACEncoder = windows.GUID{Data1: 0x93af0c51, Data2: 0x2275, Data3: 0x45d2, Data4: [8]byte{0xa3, 0x5b, 0xf2, 0xba, 0x21, 0xca, 0xed, 0x00}}
	mfAudio         = mfFormat("auds")
	mfPCM           = windows.GUID{Data1: 1, Data3: 0x10, Data4: mfAudio.Data4}
	mfAAC           = windows.GUID{Data1: 0x1610, Data3: 0x10, Data4: mfAudio.Data4}

	mfMTAudioChannels   = windows.GUID{Data1: 0x37e48bf5, Data2: 0x645e, Data3: 0x4c5b, Data4: [8]byte{0x89, 0xde, 0xad, 0xa9, 0xe2, 0x9b, 0x69, 0x6a}}
	mfMTAudioRate       = windows.GUID{Data1: 0x5faeeae7, Data2: 0x0290, Data3: 0x4c31, Data4: [8]byte{0x9e, 0x8a, 0xc5, 0x34, 0xf6, 0x8d, 0x9d, 0xba}}
	mfMTAudioBytesASec  = windows.GUID{Data1: 0x1aab75c8, Data2: 0xcfef, Data3: 0x451c, Data4: [8]byte{0xab, 0x95, 0xac, 0x03, 0x4b, 0x8e, 0x17, 0x31}}
	mfMTAudioBlockAlign = windows.GUID{Data1: 0x322de230, Data2: 0x9eeb, Data3: 0x43bd, Data4: [8]byte{0xab, 0x7a, 0xff, 0x41, 0x22, 0x51, 0x54, 0x1d}}
	mfMTAudioBits       = windows.GUID{Data1: 0xf2deb57f, Data2: 0x40fa, Data3: 0x4764, Data4: [8]byte{0xaa, 0x33, 0xed, 0x4f, 0x2d, 0x1f, 0xf6, 0x69}}
)

// Methods by their places in the interfaces' tables.
const (
	enumDefaultEndpoint = 4
	deviceActivate      = 3
	deviceGetID         = 5

	audioInitialize = 3
	audioStart      = 10
	audioStop       = 11
	audioGetService = 14

	captureGetBuffer     = 3
	captureReleaseBuffer = 4
	captureNextSize      = 5
)

const (
	soundRate     = 48000
	soundChannels = 2
	soundFrame    = soundChannels * 2     // bytes: 16 bits a channel
	soundPacket   = 1024 * soundFrame     // what the encoder makes one packet of
	soundBytes    = 128_000 / 8           // of AAC, a second
	soundQuiet    = 60 * time.Millisecond // no news for this long: nothing plays
)

// speakers takes what goes to the default speakers, as 48 kHz stereo of 16 bits.
type speakers struct {
	enum, client, capture uintptr // IMMDeviceEnumerator, IAudioClient, IAudioCaptureClient
	id                    string
}

// defaultSpeakers is the device sound goes to now (IMMDevice) and its ID.
func defaultSpeakers(enum uintptr) (dev uintptr, id string, err error) {
	const render, console = 0, 0
	if hr := comCall(enum, enumDefaultEndpoint, render, console, uintptr(unsafe.Pointer(&dev))); comFailed(hr) {
		return 0, "", hrErr("no speakers", hr)
	}
	var p uintptr
	if hr := comCall(dev, deviceGetID, uintptr(unsafe.Pointer(&p))); !comFailed(hr) && p != 0 {
		id = windows.UTF16PtrToString((*uint16)(nativePtr(p)))
		pCoTaskMemFree.Call(p)
	}
	return dev, id, nil
}

func openSpeakers() (s *speakers, err error) {
	s = &speakers{}
	defer func() {
		if err != nil {
			s.close()
			s = nil
		}
	}()
	const inProcess, all = 1, 23
	if hr, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidDeviceEnumerator)), 0, inProcess,
		uintptr(unsafe.Pointer(&iidDeviceEnumerator)), uintptr(unsafe.Pointer(&s.enum))); comFailed(hr) {
		return s, hrErr("audio devices", hr)
	}
	dev, id, err := defaultSpeakers(s.enum)
	if err != nil {
		return s, err
	}
	defer comFree(&dev)
	s.id = id
	if hr := comCall(dev, deviceActivate, uintptr(unsafe.Pointer(&iidAudioClient)), all, 0, uintptr(unsafe.Pointer(&s.client))); comFailed(hr) {
		return s, hrErr("IAudioClient", hr)
	}
	format := wavePCM{1, soundChannels, soundRate, soundRate * soundFrame, soundFrame, 16, 0}
	const (
		shared         = 0
		loopback       = 0x00020000
		convert        = 0x80000000 // whatever the speakers' own format is
		convertQuality = 0x08000000
		buffer         = 2_000_000 // 200 ms, in 100 ns
	)
	if hr := comCall(s.client, audioInitialize, shared, loopback|convert|convertQuality, buffer, 0, uintptr(unsafe.Pointer(&format)), 0); comFailed(hr) {
		return s, hrErr("sound capture", hr)
	}
	if hr := comCall(s.client, audioGetService, uintptr(unsafe.Pointer(&iidAudioCaptureClient)), uintptr(unsafe.Pointer(&s.capture))); comFailed(hr) {
		return s, hrErr("IAudioCaptureClient", hr)
	}
	if hr := comCall(s.client, audioStart); comFailed(hr) {
		return s, hrErr("sound capture start", hr)
	}
	return s, nil
}

func (s *speakers) close() {
	if s.client != 0 {
		comCall(s.client, audioStop)
	}
	comFree(&s.capture)
	comFree(&s.client)
	comFree(&s.enum)
}

// moved says whether sound goes to another device by now, as after headphones were plugged in.
func (s *speakers) moved() bool {
	dev, id, err := defaultSpeakers(s.enum)
	comFree(&dev)
	return err != nil || id != s.id
}

// read adds what was played since the last time to pcm. An error: the device is gone.
func (s *speakers) read(pcm []byte) ([]byte, error) {
	for {
		var frames, flags uint32
		if hr := comCall(s.capture, captureNextSize, uintptr(unsafe.Pointer(&frames))); comFailed(hr) {
			return pcm, hrErr("GetNextPacketSize", hr)
		}
		if frames == 0 {
			return pcm, nil
		}
		var p uintptr
		if hr := comCall(s.capture, captureGetBuffer, uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(&frames)),
			uintptr(unsafe.Pointer(&flags)), 0, 0); comFailed(hr) {
			return pcm, hrErr("GetBuffer", hr)
		}
		n := int(frames) * soundFrame
		const silent = 2
		if flags&silent != 0 || p == 0 {
			pcm = append(pcm, make([]byte, n)...)
		} else {
			pcm = append(pcm, unsafe.Slice((*byte)(nativePtr(p)), n)...)
		}
		comCall(s.capture, captureReleaseBuffer, uintptr(frames))
	}
}

// aacEncoder is Windows' AAC-LC encoder. It stays on the thread it was made on.
type aacEncoder struct {
	mf   mfEncoder // only its transform, and how to take from it
	sent int64     // packets put in
}

func newAACEncoder() (e *aacEncoder, err error) {
	if err := mfStart(); err != nil {
		return nil, err
	}
	e = &aacEncoder{}
	defer func() {
		if err != nil {
			e.close()
			e = nil
		}
	}()
	const inProcess = 1
	if hr, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidAACEncoder)), 0, inProcess,
		uintptr(unsafe.Pointer(&iidIMFTransform)), uintptr(unsafe.Pointer(&e.mf.t))); comFailed(hr) {
		return e, hrErr("AAC encoder", hr)
	}
	set := func(method int, what string, sub *windows.GUID, bytesASec, align uintptr) error {
		var t uintptr
		if hr, _, _ := pMFCreateMediaType.Call(uintptr(unsafe.Pointer(&t))); comFailed(hr) {
			return hrErr("MFCreateMediaType", hr)
		}
		defer comFree(&t)
		comCall(t, attrSetGUID, uintptr(unsafe.Pointer(&mfMTMajorType)), uintptr(unsafe.Pointer(&mfAudio)))
		comCall(t, attrSetGUID, uintptr(unsafe.Pointer(&mfMTSubtype)), uintptr(unsafe.Pointer(sub)))
		u32 := func(k *windows.GUID, v uintptr) { comCall(t, attrSetUINT32, uintptr(unsafe.Pointer(k)), v) }
		u32(&mfMTAudioBits, 16)
		u32(&mfMTAudioRate, soundRate)
		u32(&mfMTAudioChannels, soundChannels)
		u32(&mfMTAudioBytesASec, bytesASec)
		if align > 0 {
			u32(&mfMTAudioBlockAlign, align)
		}
		if hr := comCall(e.mf.t, method, 0, t, 0); comFailed(hr) {
			return hrErr(what, hr)
		}
		return nil
	}
	if err := set(mftSetInputType, "SetInputType", &mfPCM, soundRate*soundFrame, soundFrame); err != nil {
		return e, err
	}
	if err := set(mftSetOutputType, "SetOutputType", &mfAAC, soundBytes, 0); err != nil { // raw packets, as told nothing else
		return e, err
	}
	if hr := comCall(e.mf.t, mftGetOutputStreamInfo, 0, uintptr(unsafe.Pointer(&e.mf.info))); comFailed(hr) {
		return e, hrErr("GetOutputStreamInfo", hr)
	}
	comCall(e.mf.t, mftProcessMessage, mftBeginStreaming, 0)
	comCall(e.mf.t, mftProcessMessage, mftStartOfStream, 0)
	return e, nil
}

func (e *aacEncoder) close() { comFree(&e.mf.t) }

// encode puts soundPacket bytes in and hands on the packets that come out: of what went in a
// little earlier, as AAC looks ahead.
func (e *aacEncoder) encode(pcm []byte, out func([]byte)) error {
	sample, buf, err := mfSample(len(pcm))
	if err != nil {
		return err
	}
	defer comFree(&sample)
	defer comFree(&buf)
	var p uintptr
	if hr := comCall(buf, bufferLock, uintptr(unsafe.Pointer(&p)), 0, 0); comFailed(hr) {
		return hrErr("Lock", hr)
	}
	copy(unsafe.Slice((*byte)(nativePtr(p)), len(pcm)), pcm)
	comCall(buf, bufferUnlock)
	comCall(buf, bufferSetCurrentLength, uintptr(len(pcm)))
	at := func(n int64) int64 { return n * 1024 * 10_000_000 / soundRate } // in 100 ns
	comCall(sample, sampleSetTime, uintptr(at(e.sent)))
	comCall(sample, sampleSetDuration, uintptr(at(e.sent+1)-at(e.sent)))
	e.sent++
	if hr := comCall(e.mf.t, mftProcessInput, 0, sample, 0); comFailed(hr) {
		return hrErr("ProcessInput", hr)
	}
	for {
		b, more, err := e.mf.takeOutput()
		if err != nil {
			return err
		}
		if !more {
			return nil
		}
		if len(b) > 0 {
			out(b)
		}
	}
}

// StartAudio sends what the computer plays as AAC-LC, 48 kHz stereo, until ctx ends. While nothing
// plays nothing is sent. It follows the sound from one device to the next, and waits for one while
// there is none.
func (p *winProvider) StartAudio(ctx context.Context, onPacket func(AudioPacket)) error {
	ready := make(chan error, 1)
	mfThread(func() {
		enc, err := newAACEncoder()
		ready <- err
		if err != nil {
			return
		}
		defer enc.close()
		sendSound(ctx, enc, func(b []byte) {
			onPacket(AudioPacket{SampleRate: soundRate, Channels: soundChannels, TimestampUs: uint64(time.Now().UnixMicro()), Data: b})
		})
	})
	select {
	case err := <-ready:
		return err
	case <-time.After(5 * time.Second):
		return errors.New("sound capture timed out")
	}
}

func sendSound(ctx context.Context, enc *aacEncoder, out func([]byte)) {
	const lookAhead = 3 // packets the encoder keeps back
	var s *speakers
	defer func() {
		if s != nil {
			s.close()
		}
	}()
	var pcm []byte
	var heard, looked time.Time
	playing := false
	tk := time.NewTicker(10 * time.Millisecond)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
		}
		now := time.Now()
		if now.Sub(looked) >= time.Second {
			looked = now
			if s != nil && s.moved() {
				s.close()
				s = nil
			}
			if s == nil {
				s, _ = openSpeakers() // none: looked for again in a second
			}
		}
		if s != nil {
			was := len(pcm)
			var err error
			if pcm, err = s.read(pcm); err != nil {
				s.close()
				s = nil
			}
			if len(pcm) > was {
				heard, playing = now, true
			}
		}
		if playing && now.Sub(heard) > soundQuiet {
			// The end of what played is still in here and in the encoder: silence pushes it out.
			playing = false
			fill := (soundPacket - len(pcm)%soundPacket) % soundPacket
			pcm = append(pcm, make([]byte, fill+lookAhead*soundPacket)...)
		}
		used := 0
		for ; len(pcm)-used >= soundPacket; used += soundPacket {
			if enc.encode(pcm[used:used+soundPacket], out) != nil {
				return
			}
		}
		pcm = append(pcm[:0], pcm[used:]...)
	}
}
