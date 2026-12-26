//go:build windows

package platform

import (
	"bytes"
	"io"
	"testing"
	"time"

	"github.com/tailscale/go-winio"
)

func TestCableStalled(t *testing.T) {
	m := &cableMic{}
	m.blocks[0].queued = true
	if err := m.write([]byte{1, 2}); err != nil || m.blockedSince.IsZero() {
		t.Fatal("transient backlog should drop a frame", err)
	}
	m.blockedSince = time.Now().Add(-4 * time.Second)
	if err := m.write([]byte{1, 2}); err == nil {
		t.Fatal("stalled cable did not stop")
	}
}

func TestLocalMicPipe(t *testing.T) {
	sink, err := openMicPipe(48000)
	if err != nil {
		t.Fatal(err)
	}
	m := desktopMic{output: sink}
	defer m.CloseMicrophone()
	if m.MicrophoneRoute() != "pipe" {
		t.Fatal("incorrect destination")
	}
	timeout := 2 * time.Second
	c, err := winio.DialPipe(WindowsMicPipe, &timeout)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(timeout))
	h := make([]byte, 44)
	if _, err := io.ReadFull(c, h); err != nil || string(h[:4]) != "RIFF" {
		t.Fatal("WAV header", err)
	}
	frame := []byte{0, 128, 255, 127}
	if err := m.WriteMicrophone(frame); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(frame))
	if _, err := io.ReadFull(c, got); err != nil || !bytes.Equal(frame, got) {
		t.Fatalf("audio %x %v", got, err)
	}
	m.CloseMicrophone()
	if m.WriteMicrophone(frame) == nil {
		t.Fatal("write after stop")
	}
}
