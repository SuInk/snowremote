package uiapp

import (
	"image/color"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/host"
)

// TestHostPermAlert: while this Mac lets devices in without 屏幕录制 or 辅助功能, every page says
// so atop it and the sidebar's row turns red; once both are granted, neither shows.
func TestHostPermAlert(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS permissions")
	}
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), Platform: newFakeComputer(color.RGBA{A: 255})})
	if err != nil {
		t.Fatal(err)
	}
	app.localHost, app.localHostOn = srv, true
	tt := ui.NewTesterWith(app.View, 1280, 820, ui.TesterOptions{Dark: true})
	frame := func(scr, acc bool) {
		app.permScreenOK, app.permAccessOK = scr, acc // the 0.8 s check would set them
		tt.Frame()
	}
	frame(false, false)
	if !tt.HasText("还没授权 「"+screenRecordingTitle()+"」和「"+accessibilityTitle()+"」") || !tt.HasText("需要授权") || !tt.HasText("去授权…") {
		t.Fatalf("no alert: %v", tt.Texts())
	}
	saveSnap(t, tt, "perm_1_missing.png")
	app.page = navHostSharing
	frame(false, false)
	saveSnap(t, tt, "perm_2_share_page.png")
	frame(true, false)
	if !tt.HasText("还没授权 「"+accessibilityTitle()+"」") || tt.HasText("已打开，重新启动") {
		t.Fatalf("accessibility only: %v", tt.Texts())
	}
	frame(true, true)
	if tt.HasText("需要授权") || tt.HasText("去授权…") {
		t.Fatalf("alert stays after granting: %v", tt.Texts())
	}
	app.localHost = nil
	frame(false, false)
	if tt.HasText("需要授权") {
		t.Fatalf("alert while this Mac lets nobody in: %v", tt.Texts())
	}
}
