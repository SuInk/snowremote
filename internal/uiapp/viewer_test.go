package uiapp

import (
	"bytes"
	"image"
	"testing"
)

func TestSnowRemoteBadgeOnIcon(t *testing.T) {
	out := withSnowRemoteBadge(appIconPNG)
	img, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 512 || b.Dy() != 512 {
		t.Fatalf("badged icon %v, want 512x512", b)
	}
	if got := withSnowRemoteBadge([]byte("not a png")); string(got) != "not a png" {
		t.Fatal("an undecodable icon should come back as it was")
	}
}

func TestViewerNeedsTailnet(t *testing.T) {
	old := systemTailnet
	defer func() { systemTailnet = old }()
	for _, tc := range []struct {
		ep     string
		system bool
		want   bool
	}{
		{"192.168.3.77:7890", false, false},
		{"100.65.190.41:7890", true, false},
		{"100.65.190.41:7890", false, true},
		{"ws://100.65.190.41:7890/ws", false, true},
		{"", false, false},
	} {
		systemTailnet = func() bool { return tc.system }
		if got := viewerNeedsTailnet(tc.ep); got != tc.want {
			t.Errorf("viewerNeedsTailnet(%q), Tailscale app %v: %v, want %v", tc.ep, tc.system, got, tc.want)
		}
	}
}
