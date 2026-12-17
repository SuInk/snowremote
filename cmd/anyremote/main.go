package main

import (
	"context"
	"flag"
	"log"
	"os"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/agentmcp"
	"anyremote/internal/platform"
	"anyremote/internal/uiapp"
)

var (
	defaultMobileEndpoint string
	defaultMobilePIN      string
	defaultMobileHostID   string
)

func main() {
	// Started again by itself for a small job (switching a phone-shaped screen to its Retina mode)?
	platform.RunHelper(os.Args)
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		// The agent screen's MCP server: `claude mcp add anyremote -- /Applications/AnyRemote.app/Contents/MacOS/AnyRemote mcp`.
		log.SetOutput(os.Stderr)
		if err := agentmcp.Serve(context.Background(), os.Stdin, os.Stdout, &agentmcp.SocketCaller{Path: agentmcp.SocketPath()}, "app"); err != nil {
			log.Fatal(err)
		}
		return
	}
	var (
		noLocalHost = flag.Bool("no-local-host", false, "Do not auto-start the embedded local Host daemon")
		endpoint    = flag.String("connect", defaultMobileEndpoint, "Optional remote host:port to prefill")
		pin         = flag.String("pin", defaultMobilePIN, "Optional 6-digit pairing PIN")
		autoWin     = flag.Uint("auto-window", 0, "Optional window ID to auto-open on connect after permission restart")
		installUp   = flag.Bool("install-update", false, "Install a newer version, if there is one, and relaunch into it")
		updatedFrom = flag.String("updated-from", "", "The version an update relaunched from (set by the updater)")
	)
	flag.Parse()
	uiapp.UseAppLanguage()
	uiapp.UseUpdater()

	state, err := uiapp.New(uiapp.Options{
		AutoStartLocalHost: !*noLocalHost,
		InitialEndpoint:    *endpoint,
		InitialPIN:         *pin,
		InitialHostID:      defaultMobileHostID,
		AutoOpenWindowID:   uint32(*autoWin),
	})
	if err != nil {
		log.Fatalf("anyremote init failed: %v", err)
	}

	mygo.App.OnOpenURL(func(rawURL string) {
		state.HandleOpenURL(rawURL)
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		state.OnAppSuspendOrExit()
	})
	mygo.Power.OnSuspend(func() {
		state.OnAppSuspendOrExit()
	})

	if *updatedFrom != "" {
		log.Printf("updates: updated from %s", *updatedFrom)
	}

	mygo.App.WhenReady(func() {
		if *installUp {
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
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:          "AnyRemote",
			Width:          1120,
			Height:         760,
			MinWidth:       360,
			MinHeight:      360,
			TitleBarStyle:  mygo.TitleBarHidden,
			TitleBarHeight: uiapp.TitleBarHeight,
			// Inset from the corner, within the sidebar, as macOS 26's apps with a sidebar place them.
			TrafficLightPosition: &mygo.Point{X: 20, Y: 20},
			// The sidebar shows the desktop through the system's frosted material.
			Vibrancy:        mygo.VibrancySidebar,
			BackgroundColor: "light-dark(#ffffff, #141416)",
			Content:         ui.View(state.View),
		})
		state.AttachWindow(win)
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
