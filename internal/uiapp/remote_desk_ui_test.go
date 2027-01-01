package uiapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/rdpconn"
	"anyremote/internal/sshconn"
	"anyremote/internal/vncconn/vnctest"
)

func deskTester(t *testing.T, a *App) *ui.Tester {
	a.simulateMobile = false
	a.page = navDevices
	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.SetScale(2)
	tt.Frame()
	return tt
}

// A VNC server opens its screen on the Mac: password, picture, then the mouse and keys go to it.
func TestVNCDesktopOnTheMac(t *testing.T) {
	srv, err := vnctest.Start("pw", 400, 200, [3]byte{200, 10, 10})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	a := newTestApp(t)
	h, err := a.sshStore().Save(sshconn.Host{Name: "pi", Addr: srv.Addr, Port: srv.Port, Kind: sshconn.KindVNC})
	if err != nil {
		t.Fatal(err)
	}
	tt := deskTester(t, a)
	a.openSSH(h.ID)
	if !pump(t, tt, 5*time.Second, func() bool { return tt.HasText("输入密码") }) {
		t.Fatalf("no password asked: %+v %v", a.desks[h.ID], tt.Texts())
	}
	snap(t, tt, "desktop_vnc_password.png")
	a.sshPassword = "bad"
	tt.Frame()
	_ = tt.Click("连接")
	if !pump(t, tt, 5*time.Second, func() bool { return tt.HasText("用户名或密码不对，再试一次。") }) {
		t.Fatalf("a wrong password was not said so: %v", tt.Texts())
	}
	a.sshPassword, a.sshRemember = "pw", true
	tt.Frame()
	_ = tt.Click("连接")
	if !pump(t, tt, 5*time.Second, func() bool { d := a.desks[h.ID]; return d.phase == "open" && d.bmp != nil }) {
		t.Fatalf("no picture: %+v", a.desks[h.ID])
	}
	d := a.desks[h.ID]
	tt.Frame()
	snap(t, tt, "desktop_vnc_open.png")
	if r, g, _, _ := d.shown.At(20, 20).RGBA(); r>>8 < 180 || g>>8 > 40 {
		t.Fatalf("pixel %v", d.shown.At(20, 20))
	}

	// The middle of an 800×400 box is the middle of the 400×200 screen.
	a.deskInput(d, ui.InputEvent{Kind: ui.InputPointerDown, X: 400, Y: 200, Mods: ui.Shift}, 800, 400, 400, 200)
	a.deskInput(d, ui.InputEvent{Kind: ui.InputPointerUp, X: 400, Y: 200}, 800, 400, 400, 200)
	a.deskInput(d, ui.InputEvent{Kind: ui.InputScroll, X: 400, Y: 200, DY: 20}, 800, 400, 400, 200)
	a.deskInput(d, ui.InputEvent{Kind: ui.InputScroll, X: 400, Y: 200, DY: 20}, 800, 400, 400, 200) // a notch in all
	a.deskInput(d, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyMinus, Mods: ui.Ctrl}, 800, 400, 400, 200)
	a.deskInput(d, ui.InputEvent{Kind: ui.InputText, Text: "中"}, 800, 400, 400, 200)
	wantP := [][3]int{{200, 100, 1}, {200, 100, 0}, {200, 100, 16}, {200, 100, 0}}
	wantK := []uint32{0xffe1, 0xffe3, '-', 0x01000000 | '中'}
	if !pump(t, tt, 5*time.Second, func() bool { return len(srv.Keys()) >= len(wantK) && len(srv.Pointers()) >= len(wantP) }) {
		t.Fatalf("pointers %v keys %x", srv.Pointers(), srv.Keys())
	}
	for i, p := range srv.Pointers() {
		if p != wantP[i] {
			t.Errorf("pointer %d: %v, want %v", i, p, wantP[i])
		}
	}
	for i, k := range srv.Keys() {
		if k != wantK[i] {
			t.Errorf("key %d: %x, want %x", i, k, wantK[i])
		}
	}

	// The lock screen need not use the VNC connection credential.
	d.asking = true
	tt.Frame()
	if !tt.HasText("输入锁屏密码") {
		t.Fatal("missing manual lock password form")
	}
	d.password = "aA!"
	tt.Frame()
	_ = tt.Click("填入并回车")
	if !pump(t, tt, 3*time.Second, func() bool { return !d.asking && !d.sending && len(srv.Keys()) >= len(wantK)+4 }) {
		t.Fatal("manual password did not reach the test screen")
	}
	got := srv.Keys()[len(wantK):]
	if d.password != "" || len(got) != 4 || got[0] != 'a' || got[1] != 'A' || got[2] != '!' || got[3] != 0xff0d {
		t.Fatal("wrong lock password sequence or retained form data")
	}

	// 断开, then opened again with the password remembered.
	a.disconnectSSH(h.ID)
	if !pump(t, tt, 2*time.Second, func() bool { return tt.HasText("连接已断开") }) {
		t.Fatalf("not closed: %v", tt.Texts())
	}
	_ = tt.Click("重新连接")
	if !pump(t, tt, 5*time.Second, func() bool { return a.desks[h.ID].phase == "open" }) {
		t.Fatalf("the remembered password didn't open it: %+v", a.desks[h.ID])
	}
	// The server goes away: the page says so.
	a.desks[h.ID].sess.Close()
	if !pump(t, tt, 5*time.Second, func() bool { return a.desks[h.ID].phase == "closed" && tt.HasText("重新连接") }) {
		t.Fatalf("a lost desktop still shows: %+v", a.desks[h.ID])
	}
}

func TestRDPDesktopOnTheMac(t *testing.T) {
	srv, err := rdpconn.StartTestServer("alice", "pw", 1024, 700)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	a := newTestApp(t)
	h, err := a.sshStore().Save(sshconn.Host{Name: "win", Addr: srv.Addr, Port: srv.Port, User: "alice", Kind: sshconn.KindRDP})
	if err != nil {
		t.Fatal(err)
	}
	_ = a.sshStore().SetPassword(h.ID, "pw")
	tt := deskTester(t, a)
	a.openSSH(h.ID)
	if !pump(t, tt, 8*time.Second, func() bool { d := a.desks[h.ID]; return d != nil && d.phase == "open" && d.bmp != nil }) {
		t.Fatalf("not open: %+v", a.desks[h.ID])
	}
	snap(t, tt, "desktop_rdp_open.png")
}

// The dialog adds each kind with its usual port, and VNC without a user name.
func TestServerDialogKinds(t *testing.T) {
	a := newTestApp(t)
	tt := deskTester(t, a)
	a.editSSH("")
	a.sshForm.kind, a.sshForm.addr, a.sshForm.user, a.sshForm.port = 1, "127.0.0.1", "", ""
	tt.Frame()
	tt.Frame()
	snap(t, tt, "desktop_server_dialog.png")
	if tt.HasText("登录方式") || !tt.HasText("连接方式") {
		t.Errorf("VNC shows SSH's choice of keys: %v", tt.Texts())
	}
	a.saveSSHForm()
	hs := a.sshHosts()
	if len(hs) != 1 || hs[0].Kind != sshconn.KindVNC || hs[0].HostPort() != "127.0.0.1:5900" {
		t.Fatalf("saved %+v (%s)", hs, a.sshForm.err)
	}
	a.editSSH(hs[0].ID)
	if a.sshForm.kind != 1 || a.sshForm.port != "5900" {
		t.Errorf("edited as %+v", a.sshForm)
	}
	a.sshForm.kind, a.sshForm.port = 2, "3389"
	if a.saveSSHForm(); a.sshForm.err == "" {
		t.Error("RDP without a user name was saved")
	}
}

func TestDesktopZoomPanAndHitTest(t *testing.T) {
	a := &App{}
	d := &remoteDesk{zoom: 2, input: make(chan deskAction, 8)}
	input := func(ev ui.InputEvent) { a.deskInput(d, ev, 800, 400, 400, 200) }
	input(ui.InputEvent{Kind: ui.InputScroll, DX: 900, DY: -900})
	if d.panX != -400 || d.panY != 200 || len(d.input) != 0 {
		t.Fatal("local pan escaped bounds or sent remote wheel")
	}
	input(ui.InputEvent{Kind: ui.InputPointerDown, X: 400, Y: 200})
	got := (<-d.input).event
	if got.RX != 0.75 || got.RY != 0.25 {
		t.Fatalf("wrong zoomed click: %g, %g", got.RX, got.RY)
	}
	input(ui.InputEvent{Kind: ui.InputPointerUp, X: 400, Y: 200})
	<-d.input
	input(ui.InputEvent{Kind: ui.InputScroll, Mods: ui.Shift, DY: -900})
	if d.panX != 400 || d.panY != 200 {
		t.Fatal("shift wheel did not pan horizontally")
	}
	d.endInput()
	if d.zoom > 1 || d.panX != 0 || d.panY != 0 {
		t.Fatal("retained zoom on close")
	}
}

func TestRemoteDeskToolbarAndZoom(t *testing.T) {
	if len(deskTools(nil)) != 2 || len(deskTools([]string{})) != 0 {
		t.Fatal("default and empty must differ")
	}
	tools := deskTools([]string{"password", "bad", "password", "keys"})
	if len(tools) != 2 || tools[0] != "password" || tools[1] != "keys" {
		t.Fatal(tools)
	}
	d := remoteDesk{zoom: 1.5, panX: 800, panY: -800}
	rect := d.picture(800, 400, 400, 200)
	if rect.W != 1200 || rect.H != 600 || d.panX != 200 || d.panY != -100 {
		t.Fatal(rect)
	}
}
