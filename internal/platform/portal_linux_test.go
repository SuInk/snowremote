//go:build linux && !android

package platform

import (
	"bufio"
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"anyremote/internal/protocol"
)

func TestPortalFraming(t *testing.T) {
	var frame bytes.Buffer
	if err := jpeg.Encode(&frame, image.NewRGBA(image.Rect(0, 0, 20, 12)), nil); err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReaderSize(bytes.NewReader(bytes.Repeat(frame.Bytes(), 2)), 17)
	for i := 0; i < 2; i++ {
		data, err := readPortalJPEG(r)
		if err != nil || !bytes.Equal(data, frame.Bytes()) {
			t.Fatalf("frame %d: %d bytes, %v", i, len(data), err)
		}
	}
	if _, err := readPortalJPEG(bufio.NewReader(bytes.NewReader(frame.Bytes()[:frame.Len()-1]))); err == nil {
		t.Fatal("accepted truncated frame")
	}
}

func TestPortalInputNeedsConsent(t *testing.T) {
	ws := &waylandSession{portal: true}
	check := func() {
		t.Helper()
		if ws.hasInput() {
			t.Fatal("advertised input before grant")
		}
		for _, ev := range []protocol.InputEvent{{Kind: protocol.InputMouseDown}, {Kind: protocol.InputIMEText, Text: "hello"}} {
			if err := ws.injectInput(ev); err == nil {
				t.Fatalf("forwarded %s", ev.Kind)
			}
		}
	}
	check()
	p := &portalStream{}
	ws.active.Store(p)
	check()
	p.ready.Store(true)
	check()
	if _, err := ws.startStream(context.Background(), StreamOptions{WindowID: waylandDisplayID}, nil); err == nil {
		t.Fatal("second connection reused an active session")
	}
	p.devices = 3
	if !ws.hasInput() {
		t.Fatal("missing granted pointer and keyboard")
	}
	p.ready.Store(false)
	check()
	if _, _, _, _, err := ws.captureJPEG(1280, 80, false); err == nil {
		t.Fatal("thumbnail bypassed local selection")
	}
}

func TestPortalOutputSelection(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	tool := filepath.Join(dir, "kscreen-doctor")
	for _, tc := range []struct {
		data string
		want bool
	}{
		{`{"outputs":[{"name":"Virtual-0","enabled":true,"connected":true}]}`, true},
		{`{"outputs":[{"name":"Virtual-0","enabled":true,"connected":true},{"name":"HDMI-1"}]}`, false},
		{`{"outputs":[{"name":"eDP-1","enabled":true,"connected":true}]}`, false},
		{`{"outputs":[{"name":"Virtual-0","enabled":false,"connected":true}]}`, false},
		{"invalid", false},
	} {
		if err := os.WriteFile(tool, []byte("#!/bin/sh\necho '"+tc.data+"'\n"), 0700); err != nil {
			t.Fatal(err)
		}
		if singleVirtualOutput(context.Background()) != tc.want {
			t.Fatal(tc.data)
		}
	}
}

func TestPortalPasteProtectsClipboard(t *testing.T) {
	for _, s := range []string{"", "image/png", "text/plain\ntext/html", "text/uri-list", "text/plain\n" + kdeHint, "text/plain\napplication/x-snowremote-123"} {
		if plainSelection(s) {
			t.Fatalf("would overwrite %q", s)
		}
	}
	if !plainSelection("text/plain;charset=utf-8\nUTF8_STRING\napplication/x-kde-onlyReplaceEmpty") {
		t.Fatal("rejected plain text")
	}
}
