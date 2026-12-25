package uiapp

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"image"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
	"anyremote/internal/securechan"
)

// Window thumbnails: while the windows page is open, the app asks the computer for a small still of
// every open window and shows it on the window's card. Stills are refreshed every thumbRefresh, and
// at once when a window shows up that has none yet.

const (
	thumbRefresh  = 8 * time.Second
	thumbMaxWidth = 640  // pixels: sharp enough for a card on a Retina display, ~30 KB each
	peekMinWidth  = 960  // a computer's screen: at least this wide, for the small cards
	peekMaxWidth  = 2560 // and at most this, which is the host's own limit
	thumbAspect   = 1.6  // cards show the top of the window in a 16:10 frame
)

// thumbState is the app's thumbnail cache; it lives on App.
type thumbState struct {
	// screenPeek is each computer's screen as last seen, by endpoint: its main display while
	// connected, its desktop picture otherwise; the device page draws it in the laptop.
	screenPeek   map[string]*ui.Bitmap
	peekAt       time.Time
	peekWidth    int // pixels asked for at peekAt
	remotePeekAt map[string]time.Time
	peekLocked   map[string]bool
	peekUser     map[string]string
	peekAspect   map[string]float32 // the main screen's width over height, by endpoint
	thumbs       map[uint32]*ui.Bitmap
	thumbAt      time.Time       // when the last batch was asked for
	thumbSeen    map[uint32]bool // windows the last batch covered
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
		if !protocol.IsDisplayStream(th.WindowID) && th.WindowID != protocol.WallpaperStillID {
			a.noteStill(th.WindowID, th.JPEG, bmp, false)
		}
		if (protocol.IsDisplayStream(th.WindowID) || th.WindowID == protocol.WallpaperStillID) && a.conn != nil {
			if a.screenPeek == nil {
				a.screenPeek = map[string]*ui.Bitmap{}
			}
			ep := a.conn.Endpoint()
			// The screen as it is beats the desktop picture, unless it's asleep or black.
			real := th.WindowID != protocol.WallpaperStillID && !mostlyBlack(img)
			if real || (th.WindowID == protocol.WallpaperStillID && (a.screenPeek[ep] == nil || a.snapshot.Host.ScreenLocked)) {
				a.screenPeek[ep] = bmp
				go saveScreenPeek(ep, th.JPEG)
				a.noteStill(th.WindowID, th.JPEG, bmp, true)
			}
		}
	})
}

// screenPeekPath is where a computer's last screen still is kept, so the device page shows it
// while the computer is away or asleep, as UU 远程 does.
func screenPeekPath(key string) string {
	h := sha1.Sum([]byte(key))
	return filepath.Join(auth.DefaultConfigDir(), "screens", hex.EncodeToString(h[:8])+".jpg")
}

func saveScreenPeek(key string, data []byte) {
	p := screenPeekPath(key)
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	_ = os.WriteFile(p, data, 0o600)
}

// screenPeekFor is the still to draw for a computer: the one in memory, else the one kept on disk
// (read once), else none.
func (a *App) screenPeekFor(key string) *ui.Bitmap {
	if bmp, ok := a.screenPeek[key]; ok {
		return bmp
	}
	if a.screenPeek == nil {
		a.screenPeek = map[string]*ui.Bitmap{}
	}
	var bmp *ui.Bitmap
	if data, err := os.ReadFile(screenPeekPath(key)); err == nil {
		if img, err := jpeg.Decode(bytes.NewReader(data)); err == nil {
			bmp = ui.NewBitmap(img)
		}
	}
	a.screenPeek[key] = bmp // nil too: don't read again
	return bmp
}

// maybeRemotePeek fetches a still of an online computer's screen for its device page without
// connecting to it, as UU 远程 shows one: a short connection that asks for the main screen
// (and its desktop picture, the first time), keeps them, and closes. Every 45 s while it shows.
func (a *App) maybeRemotePeek(pc sideComputer, width int) {
	if pc.ep == "" || pc.server || a.authStore == nil {
		return
	}
	if a.remotePeekAt == nil {
		a.remotePeekAt = map[string]time.Time{}
	}
	if time.Since(a.remotePeekAt[pc.ep]) < 45*time.Second {
		return
	}
	a.remotePeekAt[pc.ep] = time.Now()
	key, store := pc.ep, a.authStore
	expect := ""
	if securechan.IsHostID(pc.id) {
		expect = pc.id
	}
	needWallpaper := a.screenPeekFor(key) == nil
	go func() {
		got := make(chan struct{}, 4)
		cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
			Endpoint: key, Store: store, ForceTCP: true, Peek: true, ExpectedHostID: expect,
			DialTimeout: 4 * time.Second,
			Callbacks: clientconn.Callbacks{OnThumbnail: func(th protocol.WindowThumbnail) {
				img, err := jpeg.Decode(bytes.NewReader(th.JPEG))
				if err != nil {
					return
				}
				bmp := ui.NewBitmap(img)
				// A screen that's asleep or black says nothing: the desktop picture shows instead.
				real := th.WindowID != protocol.WallpaperStillID && !mostlyBlack(img)
				if th.WindowID != protocol.WallpaperStillID && !real {
					got <- struct{}{}
					return
				}
				a.runUI(func() {
					if a.screenPeek == nil {
						a.screenPeek = map[string]*ui.Bitmap{}
					}
					if real || a.screenPeek[key] == nil {
						a.screenPeek[key] = bmp
						go saveScreenPeek(key, th.JPEG)
					}
				})
				got <- struct{}{}
			}},
		})
		if err != nil {
			return
		}
		defer cli.Close()
		locked := snap.Host.ScreenLocked
		aspect := float32(0)
		for i, d := range snap.Displays {
			if (i == 0 || d.Main) && d.Bounds.Height > 0 {
				aspect = float32(d.Bounds.Width / d.Bounds.Height)
			}
		}
		user := snap.Host.LoginUser
		a.runUI(func() {
			if a.peekLocked == nil {
				a.peekLocked = map[string]bool{}
			}
			if a.peekUser == nil {
				a.peekUser = map[string]string{}
			}
			a.peekLocked[key] = locked
			if aspect > 0 {
				if a.peekAspect == nil {
					a.peekAspect = map[string]float32{}
				}
				a.peekAspect[key] = aspect
			}
			if user != "" {
				a.peekUser[key] = user
			}
		})
		var ids []uint32
		for _, d := range snap.Displays {
			if d.Main {
				ids = append(ids, d.DisplayID)
			}
		}
		if len(ids) == 0 && len(snap.Displays) > 0 {
			ids = append(ids, snap.Displays[0].DisplayID)
		}
		if locked {
			ids = nil // the lock screen: the desktop picture is the nicer still
		}
		if needWallpaper || len(ids) == 0 {
			ids = append(ids, protocol.WallpaperStillID)
		}
		if cli.GetThumbnails(ids, width) != nil {
			return
		}
		for range ids {
			select {
			case <-got:
			case <-time.After(5 * time.Second):
				return
			}
		}
	}()
}

// maybeRequestScreenPeek asks the connected computer for a still of its main screen, every few
// seconds while its page shows; the desktop picture too, the first time, in case the screen
// can't be captured. A preview that has grown well past the last still gets a new one sooner.
func (a *App) maybeRequestScreenPeek(width int) {
	wait := thumbRefresh
	if width > a.peekWidth+a.peekWidth/10 {
		wait = time.Second
	}
	if a.conn == nil || time.Since(a.peekAt) < wait {
		return
	}
	a.peekAt, a.peekWidth = time.Now(), width
	var ids []uint32
	if d, ok := a.chosenDisplay(); ok {
		ids = append(ids, d.DisplayID)
	}
	if a.snapshot.Host.ScreenLocked {
		ids = []uint32{protocol.WallpaperStillID}
	} else if a.screenPeekFor(a.conn.Endpoint()) == nil {
		ids = append(ids, protocol.WallpaperStillID)
	}
	if len(ids) > 0 {
		_ = a.conn.GetThumbnails(ids, width)
	}
	go func() {
		time.Sleep(thumbRefresh + 100*time.Millisecond)
		a.runUI(func() {})
	}()
}

// peekPixels is how many pixels wide a screen's still must be to fill a w×h point preview without
// being stretched.
func (a *App) peekPixels(w, h, aspect float32) int {
	px := int(math.Ceil(float64(max(w, h*aspect)) * a.localDisplayScale()))
	return min(max(px, peekMinWidth), peekMaxWidth)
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

// mostlyBlack says whether a still is a screen asleep or blank: its pixels, sampled, nearly all dark.
func mostlyBlack(img image.Image) bool {
	b := img.Bounds()
	if b.Empty() {
		return true
	}
	dark, n := 0, 0
	for y := b.Min.Y; y < b.Max.Y; y += max(1, b.Dy()/24) {
		for x := b.Min.X; x < b.Max.X; x += max(1, b.Dx()/32) {
			r, g, bl, _ := img.At(x, y).RGBA()
			if (r+g+bl)/3 < 0x0C00 {
				dark++
			}
			n++
		}
	}
	return dark*100 >= n*97
}
