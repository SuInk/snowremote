package uiapp

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
)

// pairAs pairs a device named name with srv, as a phone does with a code.
func pairAs(t *testing.T, srv *host.Server, ep, name string) {
	t.Helper()
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	store.SetDeviceName(name)
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, PIN: "246810", Store: store, ForceTCP: true})
	if err != nil {
		t.Fatal(err)
	}
	_ = cli.Close()
}

func macApp(t *testing.T) (*App, *host.Server, *ui.Tester) {
	srv := startHost(t, host.Config{FixedPIN: "246810"})
	a := newTestApp(t)
	a.simulateMobile = false
	a.localHost, a.localHostOn, a.page = srv, true, navDevices
	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.SetScale(2)
	return a, srv, tt
}

// A paired phone is removed from its row's right click or its page; the older pairing of the same
// phone goes with it, and other phones stay.
func TestRemovePairedPhone(t *testing.T) {
	a, srv, tt := macApp(t)
	ep := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	pairAs(t, srv, ep, "iPhone")
	pairAs(t, srv, ep, "iPhone") // set up again after a reinstall
	pairAs(t, srv, ep, "Pixel")
	a.deviceSel = "all"
	if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText("iPhone") && tt.HasText("Pixel") }) {
		t.Fatalf("phones not listed: %v", tt.Texts())
	}

	if err := tt.RightClick("Pixel"); err != nil {
		t.Fatal(err)
	}
	if m := tt.Menu(); !slices.Contains(m, "移除设备…") {
		t.Fatalf("a phone's menu: %v", m)
	}
	if err := tt.ChooseMenuItem("移除设备…"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, time.Second, func() bool { return tt.HasText("移除“Pixel”？") }) {
		t.Fatalf("no question: %v", tt.Texts())
	}
	snap(t, tt, "remove_ask.png")
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, 400*time.Millisecond, func() bool { return false })
	if n := len(srv.TrustedPeers()); n != 3 {
		t.Fatalf("取消 removed something: %d peers", n)
	}

	if err := tt.Click("iPhone"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, 200*time.Millisecond, func() bool { return false })
	snap(t, tt, "remove_page.png")
	if err := tt.Click("移除设备"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, 300*time.Millisecond, func() bool { return false })
	if err := tt.Click("移除"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, time.Second, func() bool { return !tt.HasText("iPhone") }) {
		t.Fatalf("iPhone still listed: %v", tt.Texts())
	}
	if p := srv.TrustedPeers(); len(p) != 1 || p[0].DeviceName != "Pixel" {
		t.Fatalf("peers left: %+v", p)
	}
	if !a.showingAllDevices() {
		t.Fatalf("still on the removed device: %q", a.deviceSel)
	}
}

// The gap beside the sidebar resizes it, within limits, hides it past them, and keeps the width.
func TestSidebarDrag(t *testing.T) {
	a, _, tt := macApp(t)
	tt.Frame()
	tt.Frame()
	width := func() float32 { return a.sideWidth(1120) }
	drag := func(from float32, to ...float32) {
		tt.Move(from, 400)
		tt.Frame()
		tt.Press(from, 400)
		tt.Frame()
		for _, x := range to {
			tt.Move(x, 400)
			tt.Frame()
		}
	}
	drop := func(x float32) { tt.Release(x, 400); tt.Frame(); tt.Frame() }

	tt.Move(252, 400)
	tt.Frame()
	if tt.Cursor() != ui.CursorResizeEW {
		t.Fatalf("no resize cursor over the edge: %v", tt.Cursor())
	}
	pump(t, tt, 200*time.Millisecond, func() bool { return false })
	snap(t, tt, "side_hover.png")

	drag(252, 280, 322)
	pump(t, tt, 200*time.Millisecond, func() bool { return false })
	snap(t, tt, "side_dragging.png")
	drop(322)
	if width() != 326 || loadUserSettings(a.configDir).SidebarWidth != 326 {
		t.Fatalf("dragged to %v, saved %v; want 326", width(), loadUserSettings(a.configDir).SidebarWidth)
	}

	drag(322, 700)
	drop(700)
	if width() != sidebarMax {
		t.Fatalf("widest %v", width())
	}
	// Past the narrowest it stops, then hides; the same drag brings it back.
	drag(396, 160)
	if width() != sidebarMin || a.sideHidden {
		t.Fatalf("narrowest %v, hidden %v", width(), a.sideHidden)
	}
	snap(t, tt, "side_narrow.png")
	tt.Move(60, 400)
	tt.Frame()
	if !a.sideHidden {
		t.Fatal("dragged to the window's edge, the sidebar still shows")
	}
	tt.Move(300, 400)
	tt.Frame()
	if a.sideHidden || width() != 304 {
		t.Fatalf("dragged back: hidden %v, width %v", a.sideHidden, width())
	}
	tt.Move(40, 400)
	tt.Frame()
	drop(40)
	if !a.sideHidden || width() != sidebarMax {
		t.Fatalf("tucked away: hidden %v, width to come back to %v", a.sideHidden, width())
	}
	a.sideHidden = false
	tt.Frame()
	tt.Frame()
	tt.ClickAt(396, 400)
	tt.ClickAt(396, 400)
	tt.Frame()
	if width() != sidebarWidth {
		t.Fatalf("a double click left it at %v", width())
	}
}
