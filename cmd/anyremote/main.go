package main

import (
	"context"
	"flag"
	"log"
	"os"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/platform"
	"anyremote/internal/uiapp"
)

var (
	defaultMobileEndpoint string
)

func main() {
	// Started again by itself for a small job (switching a phone-shaped screen to its Retina mode)?
	platform.RunHelper(os.Args)
	var (
		noLocalHost = flag.Bool("no-local-host", false, "Do not auto-start the embedded local Host daemon")
		endpoint    = flag.String("connect", defaultMobileEndpoint, "Optional remote host:port to prefill")
		autoWin     = flag.Uint("auto-window", 0, "Optional window ID to auto-open on connect after permission restart")
		installUp   = flag.Bool("install-update", false, "Install a newer version, if there is one, and relaunch into it")
		updatedFrom = flag.String("updated-from", "", "The version an update relaunched from (set by the updater)")
		hidden      = flag.Bool("hidden", false, "Start without showing the window (an update installed while the app was only in the menu bar)")
		viewer      = flag.Bool("viewer", false, "Show one remote window (-auto-window) of -connect in a window of its own, with its own Dock icon")
	)
	flag.Parse()
	// Put away or started at login, the app may be out of sight: opening it again brings it up, not a
	// second one. macOS sees to that itself; viewers and runs without the host go alongside.
	if runtime.GOOS != "darwin" && !*viewer && !*noLocalHost && !mygo.App.RequestSingleInstanceLock() {
		return
	}
	uiapp.UseAppLanguage()
	if !*viewer {
		uiapp.UseUpdater()
	}

	state, err := uiapp.New(uiapp.Options{
		AutoStartLocalHost: !*noLocalHost && !*viewer,
		Viewer:             *viewer,
		InitialEndpoint:    *endpoint,
		AutoOpenWindowID:   uint32(*autoWin),
	})
	if err != nil {
		log.Fatalf("anyremote init failed: %v", err)
	}

	mygo.App.OnOpenURL(func(rawURL string) {
		state.HandleOpenURL(rawURL) // sign-in callbacks: anyremote://auth/...
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		state.OnAppSuspendOrExit()
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		platform.SettleDisplays() // quitting and updating alike; the windows are closed by now
	})
	mygo.Power.OnSuspend(func() {
		state.OnAppSuspendOrExit()
	})

	if *updatedFrom != "" {
		log.Printf("updates: updated from %s", *updatedFrom)
	}

	mygo.App.WhenReady(func() {
		if *installUp && !*viewer {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
				defer cancel()
				if err := uiapp.InstallUpdateNow(ctx); err != nil {
					log.Printf("updates: %v", err)
				}
			}()
		}
		state.InstallAppMenuBar()
		// A desktop window with a sidebar; narrowed below 720 points it turns into the phone layout.
		w, h := 1120, 760
		barH, lights := uiapp.TitleBarHeight, &mygo.Point{X: 20, Y: 20}
		if *viewer {
			w, h = 1280, 820 // a remote window: the picture, no sidebar
			// A slim bar, the traffic lights centered in it.
			barH, lights = uiapp.ViewerBarHeight, &mygo.Point{X: 12, Y: 10}
		}
		if runtime.GOOS != "darwin" {
			lights = nil
		}
		w, h, x, y := fitWindow(w, h, mygo.Screen.PrimaryDisplay().WorkArea)
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:          "AnyRemote",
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
			Content:         ui.View(state.View),
		})
		state.AttachWindow(win)
		if *hidden && !*viewer {
			state.StartHidden()
		}
		if !*viewer && !*noLocalHost {
			state.OpenAtLoginByDefault()
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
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
