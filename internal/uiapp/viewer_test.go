package uiapp

import (
	"bytes"
	"image"
	"testing"
)

func TestAnyRemoteBadgeOnIcon(t *testing.T) {
	out := withAnyRemoteBadge(appIconPNG)
	img, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 512 || b.Dy() != 512 {
		t.Fatalf("badged icon %v, want 512x512", b)
	}
	if got := withAnyRemoteBadge([]byte("not a png")); string(got) != "not a png" {
		t.Fatal("an undecodable icon should come back as it was")
	}
}
