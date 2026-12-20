package uiapp

import (
	"bytes"
	"image/jpeg"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// Window thumbnails: while the windows page is open, the app asks the computer for a small still of
// every open window and shows it on the window's card. Stills are refreshed every thumbRefresh, and
// at once when a window shows up that has none yet.

const (
	thumbRefresh  = 8 * time.Second
	thumbMaxWidth = 640 // pixels: sharp enough for a card on a Retina display, ~30 KB each
	thumbAspect   = 1.6 // cards show the top of the window in a 16:10 frame
)

// thumbState is the app's thumbnail cache; it lives on App.
type thumbState struct {
	// screenPeek is each computer's screen as last seen, by endpoint: its main display while
	// connected, its desktop picture otherwise; the device page draws it in the laptop.
	screenPeek map[string]*ui.Bitmap
	peekAt     time.Time
	thumbs     map[uint32]*ui.Bitmap
	thumbAt    time.Time       // when the last batch was asked for
	thumbSeen  map[uint32]bool // windows the last batch covered
}

// onThumbnail decodes a still off the UI thread and stores it.
func (a *App) onThumbnail(th protocol.WindowThumbnail) {
	img, err := jpeg.Decode(bytes.NewReader(th.JPEG))
	if err != nil {
		return
	}
	bmp := ui.NewBitmap(img)
	a.runUI(func() {
		if a.thumbs == nil {
			a.thumbs = map[uint32]*ui.Bitmap{}
		}
		a.thumbs[th.WindowID] = bmp
		if (protocol.IsDisplayStream(th.WindowID) || th.WindowID == protocol.WallpaperStillID) && a.conn != nil {
			if a.screenPeek == nil {
				a.screenPeek = map[string]*ui.Bitmap{}
			}
			ep := a.conn.Endpoint()
			// The screen as it is beats the desktop picture: the picture only fills in.
			if th.WindowID != protocol.WallpaperStillID || a.screenPeek[ep] == nil {
				a.screenPeek[ep] = bmp
			}
		}
	})
}

// maybeRequestScreenPeek asks the connected computer for a still of its main screen, every few
// seconds while its page shows; the desktop picture too, the first time, in case the screen
// can't be captured.
func (a *App) maybeRequestScreenPeek() {
	if a.conn == nil || time.Since(a.peekAt) < thumbRefresh {
		return
	}
	a.peekAt = time.Now()
	var ids []uint32
	for _, d := range a.snapshot.Displays {
		if d.Main {
			ids = append(ids, d.DisplayID)
		}
	}
	if len(ids) == 0 && len(a.snapshot.Displays) > 0 {
		ids = append(ids, a.snapshot.Displays[0].DisplayID)
	}
	if a.screenPeek[a.conn.Endpoint()] == nil {
		ids = append(ids, protocol.WallpaperStillID)
	}
	if len(ids) > 0 {
		_ = a.conn.GetThumbnails(ids, 960)
	}
	go func() {
		time.Sleep(thumbRefresh + 100*time.Millisecond)
		a.runUI(func() {})
	}()
}

// maybeRequestThumbnails asks for stills of the open windows when they are due. It is called while the
// windows page renders, so it costs nothing on other pages.
func (a *App) maybeRequestThumbnails() {
	if a.conn == nil {
		return
	}
	var ids []uint32
	missing := false
	for _, app := range a.snapshot.Apps {
		for _, w := range app.Windows {
			if w.Minimized {
				continue
			}
			ids = append(ids, w.WindowID)
			if !a.thumbSeen[w.WindowID] {
				missing = true
			}
		}
	}
	if len(ids) == 0 || (!missing && time.Since(a.thumbAt) < thumbRefresh) {
		return
	}
	a.thumbAt = time.Now()
	a.thumbSeen = make(map[uint32]bool, len(ids))
	for _, id := range ids {
		a.thumbSeen[id] = true
	}
	_ = a.conn.GetThumbnails(ids, thumbMaxWidth)
	// Come back when the next refresh is due, even if nothing else redraws the page.
	go func() {
		time.Sleep(thumbRefresh + 100*time.Millisecond)
		a.runUI(func() {})
	}()
}

// renderWindowThumb shows a window's still in a 16:10 frame, or its app icon until the still arrives.
func (a *App) renderWindowThumb(c *ui.Context, app protocol.AppEntry, win protocol.WindowInfo, radius float32) {
	t := c.Theme()
	if bmp := a.thumbs[win.WindowID]; bmp != nil {
		ui.Image(c, bmp).FillWidth().AspectRatio(thumbAspect).Fit(ui.Cover).ObjectPosition(0.5, 0).
			Radius(radius).Clip().Label(app.Name + tr(" 窗口预览"))
		return
	}
	ui.Box(c).FillWidth().AspectRatio(thumbAspect).Radius(radius).Background(secondaryFill(t)).Center().Children(func() {
		a.renderAppIcon(c, app, 36)
	})
}
