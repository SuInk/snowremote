package uiapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

func TestZoomTarget(t *testing.T) {
	area := mygo.Rectangle{X: 0, Y: 25, Width: 1512, Height: 900}
	to := zoomTarget(1920, 1080, area, 0)
	if to.Width != 1472 || to.Height != 828+ViewerBarHeight || to.X != 20 || to.Y < area.Y || to.Y+to.Height > area.Y+area.Height {
		t.Errorf("a large screen's window %+v", to)
	}
	if b := zoomTarget(1920, 1080, area, 2); b.X != to.X+56 || b.Y != to.Y+56 {
		t.Errorf("the third one %+v", b)
	}
	if z := zoomTarget(0, 0, area, 0); z.Width != 0 {
		t.Errorf("of nothing %+v", z)
	}
	from := mygo.Rectangle{X: 100, Y: 100, Width: 500, Height: 300}
	if between(from, to, 0) != from || between(from, to, 1) != to {
		t.Error("doesn't start and end at the two")
	}
}

// The desktop opens with the picture of the 主页, and going back leads there again.
func TestDesktopOpensFromPicture(t *testing.T) {
	a, tt, _ := connectedHome(t, true)
	d := protocol.DisplayInfo{DisplayID: protocol.DisplayStreamFlag | 1, Name: "内建", Main: true, Bounds: protocol.Rect{Width: 1600, Height: 1000}}
	a.snapshot.Displays = []protocol.DisplayInfo{d}
	still := ui.NewBitmap(testPicture(320, 200))
	a.noteHomeStill(a.snapshot.Host.HostID, still, ui.Rect{X: 260, Y: 80, W: 500, H: 300})
	a.openDisplay(d)
	if a.viewerStills[d.DisplayID] != still {
		t.Error("it opens without the picture")
	}
	for range 4 { // on its way, and there
		tt.Frame()
		time.Sleep(60 * time.Millisecond)
	}
	if a.mode != modeWindowStream || a.activeWindow == nil {
		t.Fatal("the desktop isn't open")
	}
	saveSnap(t, tt, "desk_opening.png")
	a.leaveStreamToBrowser()
	if !pump(t, tt, 3*time.Second, func() bool { return a.mode == modeBrowser && tt.HasText("进入桌面") }) {
		t.Errorf("not back on its page: %v", tt.Texts())
	}

	v := &App{}
	v.viewer, v.autoOpenWinID, v.connecting = true, d.DisplayID, true
	v.viewerStills = map[uint32]*ui.Bitmap{d.DisplayID: still}
	if v.openingStill() != still {
		t.Error("a window of its own opens without the picture")
	}
	if v.failedMsg = "连不上"; v.openingStill() != nil {
		t.Error("the picture hides why it failed")
	}
}

func TestDeleteMessages(t *testing.T) {
	a, tt := deskWithAway(t, true)
	a.addChat(chatItem{hostID: "imac", kind: chatText, text: "第一条", state: chatDone})
	b := a.addChat(chatItem{hostID: "imac", kind: chatText, text: "第二条", state: chatDone})
	a.addChat(chatItem{hostID: "other", kind: chatText, text: "别人的", state: chatDone})
	going := a.addChat(chatItem{hostID: "imac", kind: chatText, text: "正在发", state: chatSending})

	a.chatDelAsk = chatDelete{open: true, id: b}
	if !pump(t, tt, 2*time.Second, func() bool { return tt.HasText("删除这条消息？") }) {
		t.Fatalf("doesn't ask: %v", tt.Texts())
	}
	if len(a.chatOf("imac")) != 3 {
		t.Error("gone before the answer")
	}
	saveSnap(t, tt, "chat_delete.png")
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	if tt.Frame(); len(a.chatOf("imac")) != 2 || a.chatDelAsk.open {
		t.Errorf("left: %+v", a.chatOf("imac"))
	}
	a.askClearChat([]string{"imac"})
	if !pump(t, tt, 2*time.Second, func() bool { return tt.HasText("清空会话？") }) {
		t.Fatal("doesn't ask before clearing")
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if left := a.chatOf("imac"); len(left) != 1 || left[0].id != going {
		t.Errorf("the one on its way should stay alone: %+v", left)
	}
	if len(a.chatOf("other")) != 1 {
		t.Error("another computer's went too")
	}
}
