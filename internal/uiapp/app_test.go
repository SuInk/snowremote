package uiapp_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/uiapp"
)

func TestRenderDesktopAndMobileViewports(t *testing.T) {
	app, err := uiapp.New(uiapp.Options{
		ConfigDir:          t.TempDir(), // not the real one, nor its Keychain
		AutoStartLocalHost: false,
		InitialEndpoint:    "100.64.0.10:7890",
	})
	if err != nil {
		t.Fatalf("uiapp.New: %v", err)
	}

	// Render macOS / Desktop Retina viewport (1280x800 @ 2x)
	desktopImg := ui.Render(app.View, 1280, 800, 2.0)
	if desktopImg == nil || desktopImg.Bounds().Dx() == 0 {
		t.Fatal("expected non-empty rendered desktop frame")
	}

	// Render iOS iPhone portrait compact viewport (390x844 @ 3x)
	mobileImg := ui.Render(app.View, 390, 844, 3.0)
	if mobileImg == nil || mobileImg.Bounds().Dx() == 0 {
		t.Fatal("expected non-empty rendered iPhone portrait frame")
	}
}
