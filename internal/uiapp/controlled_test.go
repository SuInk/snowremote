package uiapp

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
)

// The sidebar names the device that watches this computer, from when it does until it stops, not one
// that is only connected; its button disconnects it.
func TestSidebarSaysWhoControls(t *testing.T) {
	a, srv, tt := macApp(t)
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	store.SetDeviceName("我的 iPhone")
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "246810", Store: store, ForceTCP: true})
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
	var win uint32
	for _, app := range snap.Apps {
		for _, w := range app.Windows {
			win = w.WindowID
		}
	}
	if win == 0 {
		t.Fatal("no window to watch")
	}
	watch := func() {
		t.Helper()
		if err := cli.StartWindowStream(win, 10, 640, 50, false); err != nil {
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
	if err := tt.Click("断开"); err != nil {
		t.Fatal(err)
	}
	wait("disconnected", false)
	if n := len(srv.ActiveClients()); n != 0 {
		t.Fatalf("%d still connected", n)
	}
}
