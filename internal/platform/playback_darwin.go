//go:build darwin && !ios

package platform

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

type playbackFuncs struct {
	start func()
	stop  func()
	push  func(sampleRate, channels int32, data unsafe.Pointer, n int32)
	stats func(outQueued, outPlaying *int32) int64
}

var (
	playbackOnce sync.Once
	playbackLib  *playbackFuncs
)

func playback() *playbackFuncs {
	playbackOnce.Do(func() {
		p, err := NewProvider()
		if err != nil {
			return
		}
		lib := p.(*darwinProvider).lib
		if _, err := purego.Dlsym(lib, "ar_audio_play_push"); err != nil {
			return // an older library
		}
		f := &playbackFuncs{}
		purego.RegisterLibFunc(&f.start, lib, "ar_audio_play_start")
		purego.RegisterLibFunc(&f.stop, lib, "ar_audio_play_stop")
		purego.RegisterLibFunc(&f.push, lib, "ar_audio_play_push")
		purego.RegisterLibFunc(&f.stats, lib, "ar_audio_play_stats")
		playbackLib = f
	})
	return playbackLib
}

// CanPlayAudio says whether this Mac can play another computer's sound.
func CanPlayAudio() bool { return playback() != nil }

// SetAudioPlayback starts or stops playing another computer's sound (远程声音).
func SetAudioPlayback(on bool) {
	f := playback()
	if f == nil {
		return
	}
	if on {
		f.start()
	} else {
		f.stop()
	}
}

// PlayAudioPacket plays one AAC-LC packet of another computer's sound, while playback is on.
func PlayAudioPacket(sampleRate, channels int, data []byte) {
	f := playback()
	if f == nil || len(data) == 0 {
		return
	}
	f.push(int32(sampleRate), int32(channels), unsafe.Pointer(&data[0]), int32(len(data)))
}

// AudioPlaybackStats is how many packets have been decoded, how many buffers wait, and whether
// sound is playing (tests).
func AudioPlaybackStats() (decoded int64, queued int, playing bool) {
	f := playback()
	if f == nil {
		return 0, 0, false
	}
	var q, p int32
	d := f.stats(&q, &p)
	return d, int(q), p == 1
}
