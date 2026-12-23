package host

import (
	"testing"

	"anyremote/internal/protocol"
)

// TestThumbnailWidth: whole screens may be sharp enough for the device page; windows stay small.
func TestThumbnailWidth(t *testing.T) {
	screen := protocol.DisplayStreamFlag | 1
	for _, tc := range []struct {
		id         uint32
		want, give int
	}{
		{42, 640, 640}, {42, 1600, 800}, {42, 0, 240},
		{screen, 1600, 1600}, {screen, 9000, 2560}, {protocol.WallpaperStillID, 1600, 1600},
	} {
		if got := thumbnailWidth(tc.id, tc.want); got != tc.give {
			t.Errorf("%#x at %d: %d, want %d", tc.id, tc.want, got, tc.give)
		}
	}
}
