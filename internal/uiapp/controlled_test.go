package uiapp

import (
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
)

// The notice follows an active stream across layout changes. An idle connection doesn't count.
func TestSidebarSaysWhoControls(t *testing.T) {
	win := protocol.WindowInfo{WindowID: 701, PID: 9001, AppName: "Preview", Title: "plan.pdf"}
	srv, ep := startFakeHost(t, newFakeComputer(color.RGBA{40, 90, 160, 255}, win))
	a := newTestApp(t)
	a.simulateMobile, a.localHost, a.localHostOn, a.page = false, srv, true, navDevices
	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.SetScale(2)
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	store.SetDeviceName("我的 iPhone")
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, PIN: "886644", Store: store, ForceTCP: true})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	wait := func(what string, watched bool) {
		t.Helper()
		if !pump(t, tt, 20*time.Second, func() bool { return tt.HasText("断开") == watched && len(a.controllers()) > 0 == watched }) {
			t.Fatalf("%s; controllers %v; texts: %v", what, a.controllers(), tt.Texts())
		}
	}
	if !pump(t, tt, 20*time.Second, func() bool { return len(srv.ActiveClients()) == 1 }) {
		t.Fatal("never connected")
	}
	wait("only connected", false)
	watch := func() {
		t.Helper()
		if err := cli.StartWindowStream(win.WindowID, 10, 640, 50, false); err != nil {
			t.Fatal(err)
		}
		wait("watching", true)
	}
	watch()
	if got := a.controllers(); len(got) != 1 || got[0].name != "我的 iPhone" || !tt.HasText("正在控制这台电脑") {
		t.Fatalf("controllers %v; texts: %v", got, tt.Texts())
	}
	if dir := os.Getenv("ANYREMOTE_SNAP_DIR"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "controlled.png"))
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, tt.Image())
		_ = f.Close()
	}
	a.page = navPreferences // there too
	wait("in 设置", true)
	a.page = navDevices
	if err := cli.StopWindowStream(); err != nil {
		t.Fatal(err)
	}
	wait("stopped", false)
	watch()
	for _, size := range []struct {
		width int
		hide  bool
		page  navPage
	}{
		{1120, true, navDevices}, {390, false, navDevices}, {390, false, navTerminals},
		{320, false, navPreferences}, {1120, false, navDevices}, {390, false, navDevices},
	} {
		a.sideHidden, a.page = size.hide, size.page
		tt.SetSize(size.width, 800)
		tt.Frame()
		for _, text := range []string{"我的 iPhone", "正在控制这台电脑", "断开"} {
			r, ok := tt.Find(text)
			if !ok || r.X < 0 || r.X+r.W > float32(size.width) || r.Y < 0 || r.Y+r.H > 800 {
				t.Fatalf("%+v: %q not visible: %+v; texts %v", size, text, r, tt.Texts())
			}
		}
	}
	snap(t, tt, "controlled_phone.png")
	if err := tt.Click("断开"); err != nil {
		t.Fatal(err)
	}
	wait("disconnected", false)
	if !pump(t, tt, time.Second, func() bool { return len(srv.ActiveClients()) == 0 && !tt.HasText("正在控制这台电脑") }) {
		t.Fatal("the controller or its notice stayed after disconnect")
	}
}

func TestDesktopRespectsHostDisconnect(t *testing.T) {
	srv, ep := startFakeHost(t, newFakeComputer(color.RGBA{40, 90, 160, 255}))
	a := newTestApp(t)
	a.simulateMobile, a.settings.ForceTCP = false, true
	tt := ui.NewTesterWith(a.View, 1024, 720, ui.TesterOptions{})
	trustOn(t, a, ep, "886644")
	connect := func() {
		t.Helper()
		a.connectToEndpoint(ep)
		if !pump(t, tt, 5*time.Second, func() bool { return a.conn != nil }) {
			t.Fatalf("not connected: %s %s", a.failedMsg, a.errorBanner)
		}
	}
	connect()
	srv.DisconnectClient(a.authStore.Identity().DeviceID)
	if !pump(t, tt, 3*time.Second, func() bool { return a.conn == nil }) ||
		a.reconnecting || a.desiredEndpoint != "" || !tt.HasText("对方电脑已断开连接") {
		t.Fatalf("after host disconnect: reconnecting %v, endpoint %q, texts %v", a.reconnecting, a.desiredEndpoint, tt.Texts())
	}
	connect()
	defer a.disconnectRemote()
	// A subsequent network drop should still reconnect without another click.
	old := a.conn
	_ = old.Close()
	if !pump(t, tt, 5*time.Second, func() bool { return a.conn != nil && a.conn != old && !a.reconnecting }) {
		t.Fatal("ordinary connection loss did not reconnect")
	}
}
