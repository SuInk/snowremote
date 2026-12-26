package platform

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"sync"
	"testing"
	"time"
	"unsafe"
)

func tone(frames int, hz float64) []byte {
	b := make([]byte, 0, frames*soundFrame)
	for i := range frames {
		v := uint16(int16(8000 * math.Sin(2*math.Pi*hz*float64(i)/soundRate)))
		b = binary.LittleEndian.AppendUint16(b, v)
		b = binary.LittleEndian.AppendUint16(b, v)
	}
	return b
}

// Every 1024 frames come out as one packet, raw: no ADTS header, which phones don't take.
func TestAACEncoderWindows(t *testing.T) {
	done := make(chan struct{})
	mfThread(func() {
		defer close(done)
		e, err := newAACEncoder()
		if err != nil {
			t.Error(err)
			return
		}
		defer e.close()
		const in = 50
		pcm := tone(in*1024, 440)
		n, bytes := 0, 0
		for i := range in {
			if err := e.encode(pcm[i*soundPacket:(i+1)*soundPacket], func(b []byte) {
				n++
				bytes += len(b)
				if len(stripADTSHeader(b)) != len(b) {
					t.Error("a packet with a header")
				}
			}); err != nil {
				t.Error(err)
				return
			}
		}
		t.Logf("%d packets in, %d out, %d bytes", in, n, bytes)
		if n < in-3 || n > in {
			t.Errorf("%d packets in, %d out", in, n)
		}
	})
	<-done
}

// Plays a tone twice, with a pause, and hears it: ANYREMOTE_LIVE_AUDIO=1. ANYREMOTE_AUDIO_DUMP=file.aac
// keeps what was heard.
func TestAudioCaptureLiveWindows(t *testing.T) {
	if os.Getenv("ANYREMOTE_LIVE_AUDIO") == "" {
		t.Skip("set ANYREMOTE_LIVE_AUDIO=1")
	}
	p, err := NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	var n int
	var adts []byte
	if err := p.(AudioCapturer).StartAudio(ctx, func(pk AudioPacket) {
		mu.Lock()
		defer mu.Unlock()
		n++
		l := len(pk.Data) + 7
		adts = append(adts, 0xFF, 0xF1, 0x4C, 0x80|byte(l>>11), byte(l>>3), byte(l<<5)|0x1F, 0xFC)
		adts = append(adts, pk.Data...)
	}); err != nil {
		t.Fatal(err)
	}
	count := func() int { mu.Lock(); defer mu.Unlock(); return n }
	time.Sleep(1500 * time.Millisecond) // the first look for speakers
	for i := range 2 {
		before := count()
		playTone(t, tone(soundRate, 440))
		time.Sleep(700 * time.Millisecond)
		got := count() - before
		t.Logf("tone %d: %d packets for 1 s", i+1, got)
		if got < 45 {
			t.Errorf("tone %d: %d packets for 1 s", i+1, got)
		}
	}
	before := count()
	time.Sleep(time.Second)
	t.Logf("quiet: %d packets in 1 s", count()-before)
	if out := os.Getenv("ANYREMOTE_AUDIO_DUMP"); out != "" {
		mu.Lock()
		_ = os.WriteFile(out, adts, 0o644)
		mu.Unlock()
	}
}

// playTone plays 48 kHz stereo on the default speakers and waits for its end.
func playTone(t *testing.T, pcm []byte) {
	const mapper = 0xffffffff
	var h uintptr
	format := wavePCM{1, soundChannels, soundRate, soundRate * soundFrame, soundFrame, 16, 0}
	if rc, _, _ := micOpen.Call(uintptr(unsafe.Pointer(&h)), mapper, uintptr(unsafe.Pointer(&format)), 0, 0, 0); rc != 0 {
		t.Skipf("no speakers here (WinMM %d)", rc)
	}
	defer micClose.Call(h)
	hd := &micHeader{data: uintptr(unsafe.Pointer(&pcm[0])), length: uint32(len(pcm))}
	micPrepare.Call(h, uintptr(unsafe.Pointer(hd)), unsafe.Sizeof(*hd))
	micWrite.Call(h, uintptr(unsafe.Pointer(hd)), unsafe.Sizeof(*hd))
	time.Sleep(time.Duration(len(pcm)/soundFrame)*time.Second/soundRate + 300*time.Millisecond)
	micReset.Call(h)
	micUnprepare.Call(h, uintptr(unsafe.Pointer(hd)), unsafe.Sizeof(*hd))
}
