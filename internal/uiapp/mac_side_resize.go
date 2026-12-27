package uiapp

import (
	"github.com/egoist/mygo/ui"
)

// MARK: - The sidebar's width
//
// The gap between the sidebar card and the page is the handle: drag it to resize, past the narrowest
// to tuck the sidebar away (and back out in the same drag), double click for the usual width.

const (
	sidebarMin      = 208 // the traffic lights and the two buttons beside them still fit
	sidebarMax      = 400
	sidebarMainMin  = 440 // the least the page keeps
	sidebarTuck     = 130 // dragged narrower than this, it is hidden
	sideHandleWidth = 14
)

// clampSidebar holds a width within what a window winW wide has room for.
func clampSidebar(w, winW float32) float32 {
	return max(sidebarMin, min(w, sidebarMax, winW-sidebarMainMin))
}

// sideWidth is the sidebar's width now, the margin around its card included.
func (a *App) sideWidth(winW float32) float32 {
	w := a.settings.SidebarWidth
	if w <= 0 {
		w = sidebarWidth
	}
	return clampSidebar(w, winW)
}

// renderSideHandle is that handle, over the gap. It stays through a drag that hides the sidebar, so
// the same drag can bring it back.
func (a *App) renderSideHandle(c *ui.Context, winW float32) {
	if a.sideHidden && !a.sideDragging {
		return
	}
	edge := float32(0)
	if !a.sideHidden {
		edge = a.sideWidth(winW)
	}
	// Centered on the gap, reaching a little over the card and the page.
	left := max(0, edge-sideMargin/2-sideHandleWidth/2)
	h := ui.Box(c.Key("side-handle")).Absolute().Left(left).Top(0).Bottom(0).Width(sideHandleWidth).Center()

	dx, _, held := h.Dragged()
	switch {
	case h.DoubleClicked():
		a.settings.SidebarWidth = 0
		a.saveSettings()
	case held:
		if !a.sideDragging {
			a.sideDragging, a.sideDragTo, a.sideDragFrom = true, edge, a.settings.SidebarWidth
		}
		if dx != 0 {
			// The pointer's own place, limits aside: coming back moves the edge once it is there again.
			a.sideDragTo += dx
			a.sideHidden = a.sideDragTo < sidebarTuck
			if !a.sideHidden {
				a.settings.SidebarWidth = clampSidebar(a.sideDragTo, winW)
			}
		}
	case a.sideDragging:
		a.sideDragging = false
		if a.sideHidden {
			a.settings.SidebarWidth = a.sideDragFrom // shown again, it is as wide as before the drag
		}
		a.saveSettings()
	}

	cur := ui.CursorResizeEW
	if w := a.sideWidth(winW); !a.sideHidden && w >= clampSidebar(sidebarMax, winW) {
		cur = ui.CursorResizeW
	}
	h.Cursor(cur)
}
