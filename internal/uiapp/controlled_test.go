package uiapp

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
)

// The capsule names the device that watches this computer, from when it does until it stops: not one
// that is only connected, nor with the setting off.
func TestControlledCapsule(t *testing.T) {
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

// The capsule is in the corner above the taskbar or Dock, and as wide as its text, whose length in a
// device's name is limited.
func TestControlledCapsuleFits(t *testing.T) {
	x, y := controlledPlace(mygo.Rectangle{X: 100, Y: 25, Width: 1440, Height: 800}, 300)
	if x+300 != 1540-controlledMargin || y+controlledH != 825-controlledMargin {
		t.Fatalf("at %d,%d", x, y)
	}
	a := newTestApp(t)
	for i, s := range []string{"我的 iPhone 正在控制这台电脑", "一台名字特别长长长长长长长长长… 等 12 台设备正在控制这台电脑"} {
		a.controlled.text, a.controlled.w = s, 0
		w := controlledGuess(s)
		tt := ui.NewTesterWith(a.viewControlled, w, controlledH, ui.TesterOptions{})
		tt.SetScale(2)
		if !tt.HasText(s) {
			t.Fatalf("texts: %v", tt.Texts())
		}
		if dir := os.Getenv("ANYREMOTE_SNAP_DIR"); dir != "" {
			f, err := os.Create(filepath.Join(dir, fmt.Sprintf("controlled_%d.png", i)))
			if err != nil {
				t.Fatal(err)
			}
			_ = png.Encode(f, tt.Image())
			_ = f.Close()
		}
	}
}
