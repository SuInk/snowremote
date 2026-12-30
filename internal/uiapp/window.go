package uiapp

import (
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// NewWindow makes the app's window: with a sidebar, or for a viewer the picture and a slim bar.
// Call it on the main thread, then AttachWindow.
func (a *App) NewWindow() *mygo.Window {
	// Narrowed below 720 points it turns into the phone layout; a viewer never does.
	w, h := 1120, 760
	barH, lights := TitleBarHeight, &mygo.Point{X: 20, Y: 20}
	if a.viewer {
		w, h = 1280, 820
		barH, lights = ViewerBarHeight, &mygo.Point{X: 12, Y: 10} // the traffic lights centered in it
	}
	if runtime.GOOS != "darwin" {
		lights = nil
	}
	w, h, x, y := fitWindow(w, h, mygo.Screen.PrimaryDisplay().WorkArea)
	if f := a.homeStillAt; a.zoomTo.Width > 0 { // it grows from there (desk_zoom.go)
		w, h, x, y = int(f.W), int(f.H), int(f.X), int(f.Y)
	}
	return mygo.NewWindow(mygo.WindowOptions{
		Title:          "SnowRemote",
		Width:          w,
		Height:         h,
		X:              x,
		Y:              y,
		MinWidth:       360,
		MinHeight:      360,
		TitleBarStyle:  mygo.TitleBarHidden,
		TitleBarHeight: barH,
		// Inset from the corner, within the sidebar, as macOS 26's apps with a sidebar place them.
		TrafficLightPosition: lights,
		// The sidebar shows the desktop through the system's frosted material.
		Vibrancy:        mygo.VibrancySidebar,
		BackgroundColor: "light-dark(#ffffff, #141416)",
		Content:         ui.View(a.View),
	})
}

// fitWindow shrinks a new window that is larger than the work area of the screen, such as a
// laptop's at 150%, and places it within that area: centered as usual, its title bar would be
// off the screen. x and y are 0, which centers the window, when it fits.
func fitWindow(w, h int, area mygo.Rectangle) (fw, fh, x, y int) {
	const margin = 16
	if area.Width <= 0 || area.Height <= 0 || (w+2*margin <= area.Width && h+2*margin <= area.Height) {
		return w, h, 0, 0
	}
	fw, fh = min(w, area.Width-2*margin), min(h, area.Height-2*margin)
	return fw, fh, area.X + (area.Width-fw)/2, area.Y + (area.Height-fh)/2
}
