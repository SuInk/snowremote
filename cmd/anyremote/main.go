package main

import (
	"flag"
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/uiapp"
)

var (
	defaultMobileEndpoint string
	defaultMobilePIN      string
	defaultMobileHostID   string
)

func main() {
	var (
		noLocalHost = flag.Bool("no-local-host", false, "Do not auto-start the embedded local Host daemon")
		endpoint    = flag.String("connect", defaultMobileEndpoint, "Optional remote host:port to prefill")
		pin         = flag.String("pin", defaultMobilePIN, "Optional 6-digit pairing PIN")
		autoWin     = flag.Uint("auto-window", 0, "Optional window ID to auto-open on connect after permission restart")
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

	mygo.App.WhenReady(func() {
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
