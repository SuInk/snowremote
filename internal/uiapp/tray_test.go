package uiapp

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
)

// The menu bar icon follows who is connected, and its menu disconnects them and turns control of
// this Mac back on; off is asked first.
func TestTrayMenu(t *testing.T) {
	a, srv, _ := macApp(t)
	find := func(label string) *trayItem {
		_, items := a.trayState()
		for i := range items {
			if items[i].label == label {
				return &items[i]
			}
		}
		return nil
	}
	if icon, items := a.trayState(); icon != trayIdle || items[0].click != nil {
		t.Fatalf("nobody connected: icon %v, first line %+v", icon, items[0])
	}

	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	store.SetDeviceName("我的 iPhone")
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "246810", Store: store, ForceTCP: true})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	idle := func() string { _, items := a.trayState(); return traySignature(items) }
	before := idle()
	if icon, _ := a.trayState(); icon != trayConnected {
		t.Fatalf("a phone connected: icon %v", icon)
	}
	off := find("断开 我的 iPhone")
	if off == nil {
		t.Fatalf("no way to disconnect the phone: %q", before)
	}
	off.click()
	for end := time.Now().Add(5 * time.Second); len(srv.ActiveClients()) > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("still connected")
		}
	}
	if idle() == before {
		t.Fatal("the menu didn't change")
	}

	allow := macText("允许其他设备控制这台 Mac", "允许其他设备控制这台电脑")
	sw := find(allow)
	if !sw.check || !sw.on {
		t.Fatalf("switch %+v", sw)
	}
	sw.click()
	if a.settings.HostOff || !a.hostOffAsk || a.localHost == nil {
		t.Fatal("turned off without asking")
	}
	a.settings.HostOff = true
	if icon, _ := a.trayState(); icon != trayOff || find(allow).on {
		t.Fatal("off isn't shown")
	}

	if dir := os.Getenv("ANYREMOTE_MOBILE_SNAP_DIR"); dir != "" {
		for icon, name := range map[trayIcon]string{trayIdle: "idle", trayConnected: "connected", trayOff: "off"} {
			_ = os.WriteFile(filepath.Join(dir, "tray-"+name+".png"), trayPNG(icon), 0o644)
		}
	}
}
