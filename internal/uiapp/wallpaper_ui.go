package uiapp

import (
	"bytes"
	"crypto/sha256"
	"image/jpeg"
	"time"

	"github.com/egoist/mygo/ui"
)

// A computer that isn't connected shows its desktop picture, as on the phones: how its screen looked
// some time ago would pass for how it looks now.

// wallpaperEvery is how often a computer is asked for its desktop picture again: it may have a new one.
const wallpaperEvery = 10 * time.Minute

type savedWallpaper struct {
	JPEG []byte `json:"jpeg"`
}

// wallpaperOf is a computer's desktop picture, nil when it hasn't given one.
func (a *App) wallpaperOf(host string) *ui.Bitmap {
	if host == "" {
		return nil
	}
	if bmp, ok := a.wallpapers[host]; ok {
		return bmp
	}
	if a.wallpapers == nil {
		a.wallpapers = map[string]*ui.Bitmap{}
	}
	var bmp *ui.Bitmap
	var saved savedWallpaper
	if a.records != nil && a.readRecord(host, recWallpaper, &saved) {
		if len(saved.JPEG) > 0 {
			if a.wallpaperHash == nil {
				a.wallpaperHash = map[string][32]byte{}
			}
			a.wallpaperHash[host] = sha256.Sum256(saved.JPEG)
		}
		if img, err := jpeg.Decode(bytes.NewReader(saved.JPEG)); err == nil {
			bmp = ui.NewBitmap(img)
		}
	}
	a.wallpapers[host] = bmp // nil too: don't read again
	return bmp
}

func (a *App) keepWallpaper(host string, data []byte, bmp *ui.Bitmap) {
	if host == "" {
		return
	}
	if a.wallpapers == nil {
		a.wallpapers = map[string]*ui.Bitmap{}
	}
	a.wallpapers[host] = bmp
	sum := sha256.Sum256(data)
	if prev, ok := a.wallpaperHash[host]; ok && prev == sum {
		return
	}
	if a.wallpaperHash == nil {
		a.wallpaperHash = map[string][32]byte{}
	}
	a.wallpaperHash[host] = sum
	a.makeAmbient(host, data)
	a.writeRecord(host, recWallpaper, savedWallpaper{data})
}

// wallpaperDue is whether to ask the connected computer for its desktop picture now.
func (a *App) wallpaperDue(host string) bool {
	if time.Since(a.wallpaperAsked[host]) < wallpaperEvery {
		return false
	}
	if a.wallpaperAsked == nil {
		a.wallpaperAsked = map[string]time.Time{}
	}
	a.wallpaperAsked[host] = time.Now()
	return true
}

// previewOf is what a computer's page and card show: its screen while connected, its desktop picture
// otherwise and while it is locked, and each for want of the other.
func (a *App) previewOf(pc sideComputer) *ui.Bitmap {
	connected := a.sideConnected(pc)
	ep, host := pc.ep, pc.id
	if connected {
		// The screen is kept by the address in use, and pc may list another one of the computer's first.
		ep, host = a.conn.Endpoint(), firstNonEmpty(a.snapshot.Host.HostID, host)
	}
	if connected && !a.snapshot.Host.ScreenLocked {
		if screen := a.screenPeekFor(ep); screen != nil {
			return screen
		}
	}
	if wall := a.wallpaperOf(host); wall != nil {
		return wall
	}
	return a.screenPeekFor(ep)
}
