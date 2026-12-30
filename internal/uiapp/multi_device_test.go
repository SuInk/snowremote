package uiapp

import (
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

func TestDesktopSplitComputers(t *testing.T) {
	left := fakeDesktop{newFakeComputer(color.RGBA{40, 90, 160, 255})}
	right := fakeDesktop{newFakeComputer(color.RGBA{160, 70, 50, 255})}
	one, ep1 := startFakeHost(t, left)
	two, ep2 := startFakeHost(t, right)
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	app.sideHidden = true
	tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Dark: true})
	wait := func(what string, cond func() bool) {
		t.Helper()
		if !pump(t, tt, 6*time.Second, cond) {
			t.Fatalf("%s: %v %s", what, tt.Texts(), app.failedMsg)
		}
	}
	trustOn(t, app, ep1, "886644")
	trustOn(t, app, ep2, "886644")
	a, b := sideComputer{id: one.HostID(), ep: ep1}, sideComputer{id: two.HostID(), ep: ep2}
	app.openComputer(b, true)
	wait("B", func() bool { return app.sideConnected(b) })
	oldB := app.conn
	app.openComputer(a, true)
	wait("A", func() bool { return app.sideConnected(a) })
	oldA := app.conn
	if !app.retained.Has(b.id) {
		t.Fatal("B not retained")
	}
	app.startSplit(b)
	wait("both pictures", func() bool { return app.streamBitmap != nil && app.split != nil && app.split.streamBitmap != nil })
	if app.split.conn != oldB {
		t.Fatal("B redialed")
	}
	tt.Frame()
	saveSnap(t, tt, "split.png")
	for _, x := range []float32{320, 960} {
		tt.ClickAt(x, 380)
		tt.Frame()
		if x < 640 {
			tt.Type("left")
		} else {
			tt.Type("right")
		}
	}
	typed := func(p fakeDesktop) string {
		var text string
		for _, e := range p.got() {
			if e.Kind == protocol.InputIMEText {
				text += e.Text
			}
		}
		return text
	}
	wait("typed input", func() bool { return typed(left) != "" && typed(right) != "" })
	if typed(left) != "left" || typed(right) != "right" {
		t.Fatalf("input crossed hosts: %v %v", left.got(), right.got())
	}
	if err := tt.Click("关闭分屏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if app.split != nil || app.conn != oldA || !app.retained.Has(b.id) {
		t.Fatal("close affected other connection")
	}
	app.chooseDevice(sideDevice{kind: devPC, key: pcKey(b), pc: b})
	wait("switch back", func() bool { return app.conn == oldB && app.retained.Has(a.id) })
	app.startSplit(a)
	wait("A on right", func() bool { return app.split != nil && app.split.conn == oldA })
	app.disconnectOther(a.id)
	wait("only A disconnected", func() bool {
		return app.split == nil && app.conn == oldB && len(one.ActiveClients()) == 0 && len(two.ActiveClients()) == 1
	})
	app.disconnectRemote()
	wait("B disconnected", func() bool { return len(two.ActiveClients()) == 0 })
}
