package main

import (
	"context"
	"flag"
	"log"
	"os"
	"runtime"
	"time"

	"github.com/egoist/mygo"

	"anyremote/internal/platform"
	"anyremote/internal/terminalmcp"
	"anyremote/internal/uiapp"
)

var (
	defaultMobileEndpoint string
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		if err := terminalmcp.Run(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	// Started again by itself for a small job (switching a phone-shaped screen to its Retina mode)?
	platform.RunHelper(os.Args)
	uiapp.RunHelper(os.Args)
	var (
		noLocalHost = flag.Bool("no-local-host", false, "Do not auto-start the embedded local Host daemon")
		endpoint    = flag.String("connect", defaultMobileEndpoint, "Optional remote host:port to prefill")
		autoWin     = flag.Uint("auto-window", 0, "Optional window ID to auto-open on connect after permission restart")
		installUp   = flag.Bool("install-update", false, "Install a newer version, if there is one, and relaunch into it")
		updatedFrom = flag.String("updated-from", "", "The version an update relaunched from (set by the updater)")
		hidden      = flag.Bool("hidden", false, "Start without showing the window (an update installed while the app was only in the menu bar)")
		viewer      = flag.Bool("viewer", false, "Show one remote window (-auto-window) of -connect in a window of its own, with its own Dock icon")
		viewerOf    = flag.String("viewer-of", "", "The remote app a -viewer is for: its other windows open in this one too")
	)
	flag.Parse()
	// Put away or started at login, the app may be out of sight: opening it again brings it up, not a
	// second one. macOS sees to that itself; viewers and runs without the host go alongside.
	if runtime.GOOS != "darwin" && !*viewer && !*noLocalHost && !mygo.App.RequestSingleInstanceLock() {
		return
	}
	uiapp.UseAppLanguage()
	if !*viewer && uiapp.DesktopUpdatesAllowed() {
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
		state.Suspend()
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		platform.SettleDisplays() // quitting and updating alike; the windows are closed by now
	})
	mygo.Power.OnSuspend(func() {
		state.Suspend()
	})

	if *updatedFrom != "" {
		log.Printf("updates: updated from %s", *updatedFrom)
	}

	mygo.App.WhenReady(func() {
		if *installUp && !*viewer && uiapp.DesktopUpdatesAllowed() {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
				defer cancel()
				if err := uiapp.InstallUpdateNow(ctx); err != nil {
					log.Printf("updates: %v", err)
				}
			}()
		}
		state.InstallAppMenuBar()
		win := state.NewWindow()
		state.AttachWindow(win)
		if *viewer && *viewerOf != "" {
			state.ServeAppViewer(*viewerOf)
		}
		if *hidden && !*viewer {
			state.StartHidden()
		} else if !*viewer {
			state.FinishLoginLaunch()
		}
		if !*viewer && !*noLocalHost {
			state.OpenAtLoginByDefault()
			state.AskAdminControl()
			state.AskLANAccess()
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
