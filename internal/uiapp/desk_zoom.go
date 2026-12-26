package uiapp

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// MARK: - From the picture on the 主页 into the desktop
//
// 进入桌面 opens the picture where it stands: in this window it grows into the main area, and shrinks
// back on leaving; in a window of its own (beside.go) that window grows from it. Until the first
// frame comes, the picture of the 主页 stands in for it.

// deskPicture is what the picture on the 主页 and the one streamed share.
type deskPicture struct{ host string }

// deskFlight takes one into the other's place.
func deskFlight(host string) ui.ElementTransition {
	return ui.ElementTransition{Animation: &ui.Animation{Spring: ui.SpringOptions{Duration: 380 * time.Millisecond}}, Colors: true, Match: deskPicture{host}, Fly: true}
}

type deskZoomState struct {
	homeStill   *ui.Bitmap // the picture on the 主页 last shown
	homeStillAt ui.Rect    // where it was in this window
	homeStillOf string     // the computer it is of
	zoomTo      mygo.Rectangle
	zooming     bool // this window is on its way to zoomTo
	zoomedAt    time.Time
}

// noteHomeStill remembers the picture on the 主页, for a desktop opened from it. It does before the
// computer is connected too: 进入桌面 connects, and opens the desktop before the page shows again.
func (a *App) noteHomeStill(host string, still *ui.Bitmap, at ui.Rect) {
	if at.W <= 0 {
		still = nil
	}
	a.homeStill, a.homeStillAt, a.homeStillOf = still, at, host
}

// stillForDesktop is that picture for the connected computer's desktop opened now, nil from another page.
func (a *App) stillForDesktop() *ui.Bitmap {
	if a.page != navDevices || a.mode == modeWindowStream || a.homeStillOf != a.snapshot.Host.HostID || a.snapshot.Host.ScreenLocked {
		return nil
	}
	return a.homeStill
}

// zoomFrom sets v, a window about to be made for the display id, to grow from the picture in a's.
func (v *App) zoomFrom(a *App, id uint32) {
	still := a.stillForDesktop()
	if still == nil || a.win == nil {
		return
	}
	v.viewerStills = map[uint32]*ui.Bitmap{id: still}
	w, h := still.Size()
	if d, ok := a.chosenDisplay(); ok && d.Bounds.Width > 0 && d.Bounds.Height > 0 {
		w, h = int(d.Bounds.Width), int(d.Bounds.Height)
	}
	win, at := a.win.ContentBounds(), a.homeStillAt
	from := mygo.Rectangle{X: win.X + int(at.X), Y: win.Y + int(at.Y) - ViewerBarHeight, Width: int(at.W), Height: int(at.H) + ViewerBarHeight}
	area := mygo.Screen.DisplayMatching(a.win.Bounds()).WorkArea
	n := len(openViewers()) % 6
	v.zoomTo = zoomTarget(float64(w), float64(h), area, n)
	v.homeStillAt = ui.Rect{X: float32(from.X), Y: float32(from.Y), W: float32(from.Width), H: float32(from.Height)}
	v.zoomedAt = time.Now()
}

// zoomTarget is where such a window ends: as large as fitViewerWindow makes it, in the middle, the nth
// a little lower.
func zoomTarget(fw, fh float64, area mygo.Rectangle, n int) mygo.Rectangle {
	w, h, ok := viewerFit(fw, fh, area)
	if !ok || area.Width <= 300 || area.Height <= 300 {
		return mygo.Rectangle{}
	}
	return mygo.Rectangle{X: area.X + (area.Width-w)/2 + 28*n, Y: area.Y + (area.Height-h)/2 + 28*n, Width: w, Height: h}
}

const zoomTime = 260 * time.Millisecond

// zoomIn grows the window to zoomTo.
func (a *App) zoomIn() {
	if a.zoomTo.Width == 0 {
		return
	}
	win, to := a.win, a.zoomTo
	f := a.homeStillAt
	from := mygo.Rectangle{X: int(f.X), Y: int(f.Y), Width: int(f.W), Height: int(f.H)}
	if mygo.Theme.Preferences().ReduceMotion {
		win.SetContentBounds(to)
		return
	}
	a.zooming = true
	win.SetContentBounds(from)
	go func() {
		start := time.Now()
		for {
			k := float64(time.Since(start)) / float64(zoomTime)
			if k >= 1 {
				break
			}
			win.SetContentBounds(between(from, to, 1-math.Pow(1-k, 3)))
			time.Sleep(8 * time.Millisecond)
		}
		win.SetContentBounds(to)
		a.runUI(func() { a.zooming = false })
	}()
}

func between(a, b mygo.Rectangle, k float64) mygo.Rectangle {
	at := func(x, y int) int { return int(math.Round(float64(x) + float64(y-x)*k)) }
	return mygo.Rectangle{X: at(a.X, b.X), Y: at(a.Y, b.Y), Width: at(a.Width, b.Width), Height: at(a.Height, b.Height)}
}

// openingStill is what a window opened from the 主页 shows while it connects, nil once it doesn't.
func (a *App) openingStill() *ui.Bitmap {
	if !a.viewer || a.autoOpenWinID == 0 || a.mode == modeWindowStream || a.failedMsg != "" || a.errorBanner != "" ||
		!a.connecting && time.Since(a.zoomedAt) > time.Second {
		return nil
	}
	return a.viewerStills[a.autoOpenWinID]
}

func (a *App) renderOpeningStill(c *ui.Context, still *ui.Bitmap) {
	ui.Box(c).Height(ViewerBarHeight).FillWidth().Shrink(0)
	ui.Box(c.Key("ds-opening")).Grow(1).Basis(0).FillWidth().Clip().Background(ui.Hex("#111113")).Children(func() {
		ui.Image(c, still).Fit(ui.Contain).Fill()
		waitingPill(c, tr("正在连接…"))
	})
}

// waitingPill says at the top right of a picture what it waits for.
func waitingPill(c *ui.Context, text string) {
	ui.Row(c).Absolute().Right(12).Top(12).Padding(6, 10).Radius(8).Gap(6).AlignItems(ui.Center).
		Background(ui.RGBA(18, 18, 20, 0.88)).Border(1, ui.RGBA(255, 255, 255, 0.16)).Children(func() {
		ui.Spinner(c)
		ui.Text(c, text).FontSize(11.5).TextColor(ui.RGB(240, 240, 245))
	})
}
