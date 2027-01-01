//go:build linux && !android

package platform

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"anyremote/internal/protocol"
)

func TestWaylandCaptureProbe(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("DISPLAY", ":99")
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", "wayland-test")
	tool := filepath.Join(dir, "grim")
	if err := os.WriteFile(tool, []byte(`#!/bin/sh
[ "$2" = png ] || exit 1
exec /bin/cat "$XDG_RUNTIME_DIR/frame.png"
`), 0700); err != nil {
		t.Fatal(err)
	}
	if probeWaylandSession("wayland-test") != nil {
		t.Fatal("advertised capture without a working compositor")
	}
	var frame bytes.Buffer
	if err := png.Encode(&frame, image.NewRGBA(image.Rect(0, 0, 120, 60))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "frame.png"), frame.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	provider, err := NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	p := provider.(*linuxProvider)
	defer p.Close()
	if p.wl == nil || !p.wl.grimPNG || p.Permissions().Accessibility {
		t.Fatal("mixed desktop should use native PNG capture without claiming input")
	}
	data, w, h, err := p.WindowThumbnail(waylandDisplayID, 60)
	if err != nil || w != 60 || h != 30 {
		t.Fatal(w, h, err)
	}
	if _, err := jpeg.Decode(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(tool); err != nil {
		t.Fatal(err)
	}
	if _, err := p.StartWindowStream(context.Background(), StreamOptions{WindowID: waylandDisplayID}, func(CapturedFrame) {}); err == nil {
		t.Fatal("missing capture tool should fail immediately")
	}
}

func TestWaylandInputCapabilities(t *testing.T) {
	ws := &waylandSession{wtype: "wtype", width: 120, height: 60}
	if ws.hasInput() || ws.injectInput(protocol.InputEvent{Kind: protocol.InputMouseDown}) == nil {
		t.Fatal("keyboard alone cannot click")
	}
	if waylandKey("enter") != "Return" || waylandKey("arrowleft") != "Left" {
		t.Fatal("expected XKB key names")
	}
}
