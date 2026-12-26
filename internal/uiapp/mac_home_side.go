package uiapp

import "github.com/egoist/mygo/ui"

// MARK: - The conversation's side of a 主页
//
// As with the sidebar (mac_side_resize.go), the gap before it is the handle: drag it to resize, past the
// narrowest to close it (and open it again in the same drag), double click for the usual width.

const (
	homeChatMost = 640
	homeChatTuck = 160 // dragged narrower than this, it closes
)

// showHomeChat opens or closes it, for every computer.
func (a *App) showHomeChat(on bool) {
	a.settings.HomeChatHidden = !on
	a.saveSettings()
}

// renderHomeSideHandle is that handle, the gap itself. It stays through a drag that closes the
// conversation, so the same drag can bring it back. w is the conversation's width now, 0 closed.
func (a *App) renderHomeSideHandle(c *ui.Context, w float32) {
	h := ui.Box(c.Key("home-side-handle")).Width(homeGap).FillHeight().Shrink(0).Padding(0, 0, homePad, 0).Center().Cursor(ui.CursorResizeEW)
	dx, _, held := h.Dragged()
	switch {
	case h.DoubleClicked():
		a.chatDragging = false
		a.settings.HomeChatWidth = 0
		a.showHomeChat(true)
	case held:
		if !a.chatDragging {
			a.chatDragging, a.chatDragTo, a.chatDragFrom = true, w, a.settings.HomeChatWidth
		}
		if dx != 0 {
			// The pointer's own place, limits aside: coming back moves the edge once it is there again.
			a.chatDragTo -= dx
			a.settings.HomeChatHidden = a.chatDragTo < homeChatTuck
			if !a.settings.HomeChatHidden {
				a.settings.HomeChatWidth = min(max(a.chatDragTo, homeChatMin), homeChatMost)
			}
		}
	case a.chatDragging:
		a.chatDragging = false
		if a.settings.HomeChatHidden {
			a.settings.HomeChatWidth = a.chatDragFrom // opened again, it is as wide as before the drag
		} else if w > 0 && a.settings.HomeChatWidth > 0 {
			a.settings.HomeChatWidth = w // no wider than it got: the next drag starts at the edge
		}
		a.saveSettings()
	}
	renderGrip(c, h, "home-side-grip", held)
}
