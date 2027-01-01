package uiapp

import (
	"image/color"
	"runtime"
	"testing"
	"time"

	"anyremote/internal/permissionflow"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/discovery"
	"anyremote/internal/protocol"
)

// What macOS hasn't granted stands on this Mac's 主页, not only on its windows, until it is granted, and
// moves nothing there.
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
	at := map[string]ui.Rect{}                  // where the page's other things are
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
		for range 30 { // the page has come in
			tt.Advance(25 * time.Millisecond)
			tt.Frame()
		}
		for _, s := range []string{"屏幕预览", "收起会话", "进入桌面"} {
			r, ok := tt.Find(s)
			if was, seen := at[s]; !ok || seen && was != r {
				t.Errorf("granted %v %v: %s at %v (%v), was %v", scr, acc, s, r, ok, was)
			}
			at[s] = r
		}
		if tt.HasText("仅观看") {
			t.Errorf("仅观看 is on the page, not only in the device's menu: %v", tt.Texts())
		}
	}
	home(false, false, true, true)
	saveSnap(t, tt, "perms_home.png")
	if tt.HasText("重启生效") || !tt.HasText("去开启…") {
		t.Fatalf("before asking: %v", tt.Texts())
	}
	app.perms.asked = map[permissionflow.Permission]bool{permissionflow.ScreenRecording: true}
	home(false, false, true, true)
	if !tt.HasText("重启生效") {
		t.Fatalf("no restart after asking: %v", tt.Texts())
	}
	saveSnap(t, tt, "perms_home_asked.png")
	home(true, false, false, true)
	home(true, true, false, false)
	saveSnap(t, tt, "perms_home_granted.png")
}

// Another Mac's missing permissions are told in words, without buttons that would act on this one.
func TestRemotePermsNeeded(t *testing.T) {
	for _, tc := range []struct {
		os       string
		scr, acc bool
		want     []string
		not      []string
	}{
		{"darwin", false, false, []string{"Studio 缺少权限", "屏幕录制：无法采集屏幕与窗口画面", "辅助功能：无法执行鼠标点击与键盘输入"}, []string{"去开启…"}},
		{"darwin", true, false, []string{"辅助功能：无法执行鼠标点击与键盘输入"}, []string{"屏幕录制：无法采集屏幕与窗口画面"}},
		{"darwin", true, true, nil, []string{"Studio 缺少权限"}},
		{"linux", true, false, nil, []string{"Studio 缺少权限"}},
	} {
		h := protocol.HostInfo{Hostname: "Studio", OS: tc.os, HasGUI: true, ScreenRecordingGranted: tc.scr, AccessibilityGranted: tc.acc}
		tt := ui.NewTesterWith(func(c *ui.Context) { renderRemotePermsNeeded(c, h) }, 900, 140, ui.TesterOptions{Dark: true})
		tt.Frame()
		for _, s := range tc.want {
			if !tt.HasText(s) {
				t.Errorf("%+v: no %q in %v", tc, s, tt.Texts())
			}
		}
		for _, s := range tc.not {
			if tt.HasText(s) {
				t.Errorf("%+v: shows %q", tc, s)
			}
		}
		if len(tc.want) == 3 {
			saveSnap(t, tt, "perms_remote.png")
		}
	}
}
