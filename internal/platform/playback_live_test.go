//go:build darwin && !ios

package platform

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

// TestPlaybackLive captures this Mac's sound and plays it back through the client's player:
// ANYREMOTE_LIVE_PLAYBACK=1 (needs Screen Recording).
func TestPlaybackLive(t *testing.T) {
	if os.Getenv("ANYREMOTE_LIVE_PLAYBACK") == "" {
		t.Skip("set ANYREMOTE_LIVE_PLAYBACK=1")
	}
	if !CanPlayAudio() {
		t.Fatal("library has no playback")
	}
	p, err := NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	SetAudioPlayback(true)
	got := 0
	if err := p.(AudioCapturer).StartAudio(ctx, func(pk AudioPacket) {
		got++
		PlayAudioPacket(pk.SampleRate, pk.Channels, pk.Data)
	}); err != nil {
		t.Fatal(err)
	}
	go func() {
		for i := 0; i < 3; i++ {
			_ = exec.Command("afplay", "/System/Library/Sounds/Submarine.aiff").Run()
		}
	}()
	time.Sleep(3 * time.Second)
	d, q, playing := AudioPlaybackStats()
	t.Logf("captured %d, decoded %d, queued %d, playing %v", got, d, q, playing)
	if d < 50 || !playing {
		t.Fatalf("playback didn't run: decoded %d playing %v", d, playing)
	}
	SetAudioPlayback(false)
	time.Sleep(200 * time.Millisecond)
	d2, _, _ := AudioPlaybackStats()
	time.Sleep(500 * time.Millisecond)
	d3, _, playing := AudioPlaybackStats()
	if d3 != d2 || playing {
		t.Fatalf("still playing after stop: %d -> %d, playing %v", d2, d3, playing)
	}
}
