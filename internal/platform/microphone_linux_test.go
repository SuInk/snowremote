//go:build linux && !android

package platform

import (
	"bytes"
	"testing"
)

func TestPipeWireRing(t *testing.T) {
	m := &pwMic{ring: make([]byte, 8), prefill: 4, priming: true}
	push := func(p ...byte) {
		t.Helper()
		if err := m.write(p); err != nil {
			t.Fatal(err)
		}
	}
	read := func(want ...byte) {
		t.Helper()
		dst := bytes.Repeat([]byte{99}, len(want))
		m.read(dst)
		if !bytes.Equal(dst, want) {
			t.Fatalf("got %v want %v", dst, want)
		}
	}
	push(1, 2)
	read(0, 0)
	push(3, 4, 5, 6)
	read(1, 2, 3, 4)
	push(7, 8, 9, 10, 11, 12, 13, 14)
	read(7, 8, 9, 10, 11, 12, 13, 14, 0, 0)
	push(15, 16)
	read(0, 0)
	push(17, 18)
	read(15, 16, 17, 18)
	m.failed.Store(true)
	if m.write([]byte{1, 2}) == nil {
		t.Fatal("disconnected source accepted audio")
	}
}

func TestMicRejectsNetworkPulseServer(t *testing.T) {
	t.Setenv("PULSE_SERVER", "tcp:127.0.0.1:4713")
	var m desktopMic
	if err := m.OpenMicrophone(48000); err == nil {
		m.CloseMicrophone()
		t.Fatal("allowed remote PulseAudio server")
	}
	m.CloseMicrophone()
}
