//go:build darwin && !ios

package platform

import (
	"context"
	"errors"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

type audioFuncs struct {
	start func() uint64
	stop  func(handle uint64)
	poll  func(handle uint64, outTs *uint64, outLen *int32) uintptr
}

var (
	audioOnce sync.Once
	audioLib  *audioFuncs
)

// audio is the library's sound capture, or nil when the library is older and has none.
func (p *darwinProvider) audio() *audioFuncs {
	audioOnce.Do(func() {
		if _, err := purego.Dlsym(p.lib, "ar_audio_poll"); err != nil {
			return
		}
		f := &audioFuncs{}
		purego.RegisterLibFunc(&f.start, p.lib, "ar_audio_start")
		purego.RegisterLibFunc(&f.stop, p.lib, "ar_audio_stop")
		purego.RegisterLibFunc(&f.poll, p.lib, "ar_audio_poll")
		audioLib = f
	})
	return audioLib
}

// StartAudio captures what the Mac plays as AAC-LC, 48 kHz stereo, until ctx ends.
func (p *darwinProvider) StartAudio(ctx context.Context, onPacket func(AudioPacket)) error {
	f := p.audio()
	if f == nil {
		return errors.New("this build can't capture sound")
	}
	h := f.start()
	if h == 0 {
		msg := p.takeLastError()
		if msg == "" {
			msg = "sound capture failed to start"
		}
		return errors.New(msg)
	}
	go func() {
		defer f.stop(h)
		tk := time.NewTicker(10 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
			}
			for {
				var ts uint64
				var n int32
				ptr := f.poll(h, &ts, &n)
				if ptr == 0 || n <= 0 {
					break
				}
				data := make([]byte, int(n))
				copy(data, unsafe.Slice((*byte)(unsafe.Pointer(ptr)), int(n)))
				p.freeBuffer(ptr)
				onPacket(AudioPacket{SampleRate: 48000, Channels: 2, TimestampUs: ts, Data: data})
			}
		}
	}()
	return nil
}
