package uiapp

import (
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

// ANYREMOTE_PREVIEW_UU=<prefix> renders the account page's UU Remote card, signed out and signed in.
func TestUUPreview(t *testing.T) {
	out := os.Getenv("ANYREMOTE_PREVIEW_UU")
	if out == "" {
		return
	}
	uuShown = func() bool { return true }
	defer func() { uuShown = uuAvailable }()
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	app.page = navAccount
	shot := func(name string) {
		img := ui.Render(func(c *ui.Context) { c.SetTheme(ui.LightTheme()); app.View(c) }, 1200, 1100, 2.0)
		f, _ := os.Create(out + "-" + name + ".png")
		defer f.Close()
		_ = png.Encode(f, img)
	}
	shot("signedout")
	app.uu.status = uuStatus{SignedIn: true, Nickname: "neko", Devices: []uuDevice{
		{ID: "a", Name: "MacBook Pro", Online: true, Platform: "Mac"},
		{ID: "b", Name: "Office PC", Online: false, Platform: "Windows"},
	}, Hosts: []uuHost{{DeviceID: "a", HostID: "h1", Name: "MacBook Pro", HasGUI: true, Endpoint: "127.0.0.1:50123", Via: "MacBook Pro"}}}
	shot("signedin")
	app.page = navDevices
	shot("devices")
}
