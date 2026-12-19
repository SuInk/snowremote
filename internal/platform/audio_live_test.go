//go:build darwin && !ios

package platform

import (
	"context"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestAudioCaptureLive plays a system sound and checks AAC packets come out at ~47 a second.
// Needs screen recording permission: ANYREMOTE_LIVE_AUDIO=1 go test -run AudioCaptureLive ./internal/platform
func TestAudioCaptureLive(t *testing.T) {
	if os.Getenv("ANYREMOTE_LIVE_AUDIO") == "" {
		t.Skip("set ANYREMOTE_LIVE_AUDIO=1")
	}
	prov, err := NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	ac, ok := prov.(AudioCapturer)
	if !ok {
		t.Fatal("no AudioCapturer")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var n, bytes atomic.Int64
	var mu sync.Mutex
	var adts []byte
	if err := ac.StartAudio(ctx, func(p AudioPacket) {
		n.Add(1)
		bytes.Add(int64(len(p.Data)))
		mu.Lock()
		adts = append(adts, adtsHeader(len(p.Data))...)
		adts = append(adts, p.Data...)
		mu.Unlock()
	}); err != nil {
		t.Fatal(err)
	}
	play := exec.Command("sh", "-c", "for i in 1 2 3; do afplay /System/Library/Sounds/Submarine.aiff; done")
	_ = play.Start()
	time.Sleep(3 * time.Second)
	_ = play.Process.Kill()
	got := n.Load()
	t.Logf("%d packets, %d bytes in 3 s", got, bytes.Load())
	if got < 100 {
		t.Fatalf("only %d packets in 3 s", got)
	}
	// ANYREMOTE_AUDIO_DUMP=file.aac keeps what was heard, as ADTS, to decode and listen to.
	if out := os.Getenv("ANYREMOTE_AUDIO_DUMP"); out != "" {
		mu.Lock()
		_ = os.WriteFile(out, adts, 0o644)
		mu.Unlock()
	}
}

// adtsHeader is the 7-byte ADTS header of an AAC-LC 48 kHz stereo packet of n bytes.
func adtsHeader(n int) []byte {
	l := n + 7
	return []byte{0xFF, 0xF1, 0x4C, 0x80 | byte(l>>11), byte(l >> 3), byte(l<<5) | 0x1F, 0xFC}
}
