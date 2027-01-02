//go:build linux && !android

package uiapp

import (
	"bytes"
	"image/png"
	"testing"
)

// A light desktop may have a dark panel or vice versa. Both edges must
// survive rendering, including after the connection state changes.
func TestLinuxTrayContrast(t *testing.T) {
	var idle int
	for _, state := range []trayIcon{trayIdle, trayConnected, trayOff} {
		im, err := png.Decode(bytes.NewReader(trayPNG(state)))
		if err != nil {
			t.Fatal(err)
		}
		dark, light := 0, 0
		var peak uint32
		for y := 0; y < im.Bounds().Dy(); y++ {
			for x := 0; x < im.Bounds().Dx(); x++ {
				r, g, b, a := im.At(x, y).RGBA()
				peak = max(peak, a)
				if a < 0x4000 {
					continue
				}
				if max(r, g, b) < a/3 {
					dark++
				}
				if min(r, g, b) > a*2/3 {
					light++
				}
			}
		}
		if dark < 30 || light < 30 {
			t.Errorf("state %d: %d dark, %d light pixels", state, dark, light)
		}
		switch state {
		case trayIdle:
			idle = light
		case trayConnected:
			if light <= idle {
				t.Error("connected icon should be filled")
			}
		case trayOff:
			if peak >= 0xffff {
				t.Error("disabled icon should be dimmed")
			}
		}
	}
}
