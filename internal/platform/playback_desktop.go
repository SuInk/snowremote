//go:build (linux && !android) || windows

package platform

import (
	"io"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/audio/aac"
	"github.com/egoist/mygo/audio/mp4"
)

const maxQueuedAudioPackets = 8 // ~170 ms at 48 kHz (1024 samples/packet) to prevent latency buildup

type liveAACStream struct {
	mu      sync.Mutex
	cond    *sync.Cond
	rate    int
	ch      int
	codec   mp4.Codec
	packets [][]byte
	pcmBuf  []float32
	closed  bool
	decoded atomic.Int64
}

func newLiveAACStream(sampleRate, channels int) (*liveAACStream, error) {
	if sampleRate <= 0 {
		sampleRate = 48000
	}
	if channels <= 0 {
		channels = 2
	}
	c, err := aac.NewCodec(aacSpecificConfig(sampleRate, channels))
	if err != nil {
		return nil, err
	}
	s := &liveAACStream{
		rate:  sampleRate,
		ch:    2, // aac.NewCodec always outputs interleaved stereo float32 frames
		codec: c,
	}
	s.cond = sync.NewCond(&s.mu)
	return s, nil
}

func (s *liveAACStream) SampleRate() int               { return s.rate }
func (s *liveAACStream) Channels() int                 { return 2 }
func (s *liveAACStream) SetPosition(frame int64) error { return nil }
func (s *liveAACStream) Len() int64                    { return -1 }

func (s *liveAACStream) push(pkt []byte) {
	raw := stripADTSHeader(pkt)
	if len(raw) == 0 {
		return
	}
	cp := make([]byte, len(raw))
	copy(cp, raw)

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	if len(s.packets) >= maxQueuedAudioPackets {
		// Drop oldest packet so network jitter never causes permanent audio lag.
		copy(s.packets, s.packets[1:])
		s.packets[len(s.packets)-1] = cp
	} else {
		s.packets = append(s.packets, cp)
	}
	s.cond.Signal()
	s.mu.Unlock()
}

func (s *liveAACStream) Read(dst []float32) (int, error) {
	s.mu.Lock()
	for len(s.pcmBuf) == 0 && len(s.packets) == 0 && !s.closed {
		s.cond.Wait()
	}
	if s.closed {
		s.mu.Unlock()
		return 0, io.EOF
	}
	for len(s.pcmBuf) == 0 && len(s.packets) > 0 {
		pkt := s.packets[0]
		copy(s.packets, s.packets[1:])
		s.packets[len(s.packets)-1] = nil
		s.packets = s.packets[:len(s.packets)-1]
		s.mu.Unlock()

		out, err := s.codec.Decode(nil, pkt)
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return 0, io.EOF
		}
		if err == nil && len(out) > 0 {
			s.decoded.Add(1)
			s.pcmBuf = append(s.pcmBuf, out...)
			break
		}
		for len(s.pcmBuf) == 0 && len(s.packets) == 0 && !s.closed {
			s.cond.Wait()
		}
	}
	n := copy(dst, s.pcmBuf)
	n -= n % 2
	if n > 0 {
		copy(s.pcmBuf, s.pcmBuf[n:])
		s.pcmBuf = s.pcmBuf[:len(s.pcmBuf)-n]
	}
	s.mu.Unlock()
	return n, nil
}

func (s *liveAACStream) Close() error {
	s.mu.Lock()
	s.closed = true
	s.packets = nil
	s.pcmBuf = nil
	s.cond.Broadcast()
	s.mu.Unlock()
	return nil
}

func (s *liveAACStream) queued() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.packets)
}

var deskAudio struct {
	mu      sync.Mutex
	enabled bool
	rate    int
	ch      int
	stream  *liveAACStream
	player  *audio.Player
}

// CanPlayAudio reports that Windows (WASAPI) and Linux (PulseAudio/PipeWire/ALSA) can play remote sound.
func CanPlayAudio() bool { return true }

// SetAudioPlayback starts or stops playing remote AAC-LC audio packets at interactive (~40 ms) latency.
func SetAudioPlayback(on bool) {
	deskAudio.mu.Lock()
	defer deskAudio.mu.Unlock()
	if on == deskAudio.enabled {
		return
	}
	deskAudio.enabled = on
	if !on {
		stopDeskAudioLocked()
	} else {
		audio.SetLatency(audio.LatencyInteractive)
	}
}

func stopDeskAudioLocked() {
	if deskAudio.stream != nil {
		_ = deskAudio.stream.Close()
		deskAudio.stream = nil
	}
	if deskAudio.player != nil {
		deskAudio.player.Close()
		deskAudio.player = nil
	}
}

// PlayAudioPacket decodes and plays one live AAC-LC packet on Windows or Linux.
func PlayAudioPacket(sampleRate, channels int, data []byte) {
	if len(data) == 0 {
		return
	}
	if sampleRate <= 0 {
		sampleRate = 48000
	}
	if channels <= 0 {
		channels = 2
	}
	deskAudio.mu.Lock()
	if !deskAudio.enabled {
		deskAudio.mu.Unlock()
		return
	}
	if deskAudio.stream == nil || deskAudio.rate != sampleRate || deskAudio.ch != channels {
		stopDeskAudioLocked()
		st, err := newLiveAACStream(sampleRate, channels)
		if err != nil {
			deskAudio.mu.Unlock()
			return
		}
		audio.SetLatency(audio.LatencyInteractive)
		pl := audio.NewPlayer(st)
		pl.Play()
		deskAudio.rate = sampleRate
		deskAudio.ch = channels
		deskAudio.stream = st
		deskAudio.player = pl
	}
	st := deskAudio.stream
	deskAudio.mu.Unlock()
	st.push(data)
}

func AudioPlaybackStats() (decoded int64, queued int, playing bool) {
	deskAudio.mu.Lock()
	defer deskAudio.mu.Unlock()
	if deskAudio.stream == nil {
		return 0, 0, false
	}
	return deskAudio.stream.decoded.Load(), deskAudio.stream.queued(), deskAudio.enabled
}
