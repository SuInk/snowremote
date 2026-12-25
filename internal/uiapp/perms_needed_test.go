package uiapp

import (
	"image/color"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/discovery"
	"anyremote/internal/protocol"
)

// What macOS hasn't granted stands atop this Mac's 主页, not only on its windows, until it is granted.
func TestPermsNeededOnHome(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS permissions")
	}
	srv, ep := startFakeHost(t, newFakeComputer(color.RGBA{40, 90, 160, 255}))
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	tt := ui.NewTesterWith(app.View, 1280, 820, ui.TesterOptions{Dark: true})
	trustOn(t, app, ep, "886644")
	h := protocol.HostInfo{HostID: srv.HostInfo().HostID, Hostname: "Studio", HasGUI: true}
	app.connectToEndpoint(ep)
	home := func(scr, acc bool, want ...bool) { // want: 屏幕录制, 辅助功能
		t.Helper()
		if !pump(t, tt, 6*time.Second, func() bool {
			app.discovered = []discovery.DiscoveredHost{{Host: h, Endpoint: ep, Source: "lan", LastSeen: time.Now().Add(time.Hour)}}
			app.page, app.deviceSel = navDevices, "pc:"+h.HostID
			app.permScreenOK, app.permAccessOK = scr, acc // the 0.8 s check would set them
			_, drawn := tt.Find("屏幕预览")
			return drawn && app.conn != nil && tt.HasText("开启后才能看到画面") == want[0] && tt.HasText("开启后允许触控点击与打字") == want[1]
		}) {
			t.Fatalf("granted %v %v: %v", scr, acc, tt.Texts())
		}
	}
	home(false, false, true, true)
	saveSnap(t, tt, "perms_home.png")
	home(true, false, false, true)
	home(true, true, false, false)
}
