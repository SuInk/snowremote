package uiapp

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
)

// The in-app banner names the device that watches this computer, from when it does until it stops:
// not one that is only connected, nor with the setting off.
func TestControlledInAppBanner(t *testing.T) {
	a, srv, _ := macApp(t)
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
	wait := func(want string) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); a.controlledText() != want; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("says %q, want %q", a.controlledText(), want)
			}
		}
	}
	wait("") // connected, watching nothing
	var win uint32
	for _, app := range snap.Apps {
		for _, w := range app.Windows {
			win = w.WindowID
		}
	}
	if win == 0 {
		t.Fatal("no window to watch")
	}
	if err := cli.StartWindowStream(win, 10, 640, 50, false); err != nil {
		t.Fatal(err)
	}
	wait("我的 iPhone 正在控制这台电脑")

	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.Frame()
	if !tt.HasText("我的 iPhone 正在控制这台电脑") {
		t.Fatalf("expected in-app controlled banner; texts: %v", tt.Texts())
	}

	if err := cli.StopWindowStream(); err != nil {
		t.Fatal(err)
	}
	wait("")
	if err := cli.StartWindowStream(win, 10, 640, 50, false); err != nil {
		t.Fatal(err)
	}
	wait("我的 iPhone 正在控制这台电脑")

	a.settings.ControlledNoticeOff = true
	wait("")
	a.settings.ControlledNoticeOff = false
	wait("我的 iPhone 正在控制这台电脑")

	srv.DisconnectClient(srv.ActiveClients()[0].DeviceID)
	wait("")
}
