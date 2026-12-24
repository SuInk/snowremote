package uiapp

import (
	"image"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/catalog"
	"anyremote/internal/clientconn"
	"anyremote/internal/discovery"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

func TestVisualSnapshotPreview(t *testing.T) {
	outLight := os.Getenv("ANYREMOTE_PREVIEW_LIGHT")
	outDark := os.Getenv("ANYREMOTE_PREVIEW_DARK")
	outStream := os.Getenv("ANYREMOTE_PREVIEW_STREAM")
	outPrefs := os.Getenv("ANYREMOTE_PREVIEW_PREFS")
	outDesktop := os.Getenv("ANYREMOTE_PREVIEW_DESKTOP") // a prefix: <prefix>-<page>.png at desktop width
	if outLight == "" && outDark == "" && outStream == "" && outPrefs == "" && outDesktop == "" {
		return
	}

	app, err := New(Options{
		AutoStartLocalHost: false,
		InitialEndpoint:    "127.0.0.1:7890",
		ConfigDir:          t.TempDir(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() {
		app.conn = nil
		app.localHost = nil
		app.cleanup()
	}()

	if srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "582910"}); err == nil {
		app.localHost = srv
		app.localHostOn = true
	}

	plat, err := platform.NewProvider()
	if err == nil {
		defer plat.Close()
		wins, _ := plat.ListWindows()
		reg := catalog.NewRegistry()
		app.snapshot = protocol.StateSnapshot{
			Host: protocol.HostInfo{
				HostID:    "f73613e6",
				Hostname:  "miku.local",
				OS:        "darwin",
				Arch:      "arm64",
				HasGUI:    true,
				CanUnlock: true,
				Power:     []string{protocol.PowerLock, protocol.PowerDisplaySleep, protocol.PowerSleep, protocol.PowerRestart, protocol.PowerShutdown},
				Addresses: []string{"192.168.8.27", "100.71.61.107"},
			},
			Displays: []protocol.DisplayInfo{
				{DisplayID: protocol.DisplayStreamFlag | 1, Name: "Built-in Retina Display", Main: true, Bounds: protocol.Rect{Width: 1728, Height: 1080}},
				{DisplayID: protocol.DisplayStreamFlag | 2, Name: "Studio Display", Bounds: protocol.Rect{Width: 2560, Height: 1440}},
			},
			Apps: reg.Snapshot(wins),
			Sessions: []protocol.TermSessionInfo{
				{SessionID: "s1", Title: "zsh", Cwd: "/Users/plan/anyremote"},
			},
		}
	}
	app.discovered = []discovery.DiscoveredHost{
		{
			Host:     protocol.HostInfo{HostID: "99a1cc02", Hostname: "Mac mini", HasGUI: true},
			Endpoint: "100.71.61.108:7890",
			Source:   "tailscale",
		},
		{
			Host:     protocol.HostInfo{HostID: "88b2dd01", Hostname: "ubuntu-dev", HasGUI: false},
			Endpoint: "100.71.88.12:7890",
			Source:   "tailscale",
		},
	}
	// Sample AI statuses: the first AI window working, the second finished while away, the
	// terminal asking for a yes/no.
	n := 0
	for i := range app.snapshot.Apps {
		if app.snapshot.Apps[i].Category != protocol.CategoryAICoding {
			continue
		}
		for j := range app.snapshot.Apps[i].Windows {
			w := &app.snapshot.Apps[i].Windows[j]
			switch n {
			case 0:
				w.AIStatus = protocol.AIWorking
			case 1:
				w.AIStatus = protocol.AIIdle
				app.aiUnseen = map[string]bool{windowKey(w.WindowID): true}
			default:
				w.AIStatus = protocol.AIIdle
			}
			n++
		}
	}
	if len(app.snapshot.Sessions) > 0 {
		app.snapshot.Sessions[0].Running = true
		app.snapshot.Sessions[0].AIStatus = protocol.AIApproval
	}
	app.discovered = append(app.discovered, discovery.DiscoveredHost{Host: protocol.HostInfo{HostID: "77c3aa10", Hostname: "Studio iMac", HasGUI: true},
		Endpoint: "100.71.61.108:7890", Source: "tailscale"})
	app.conn = &clientconn.Client{}
	app.rtcConnected = true
	app.rttMs = 3
	app.lastFPS = 60
	app.bitrateKBps = 420
	app.permScreenOK = true
	app.permAccessOK = true
	app.settings.BrowserLayout = "grid"

	save := func(path string, th *ui.Theme) {
		if path == "" {
			return
		}
		viewFn := func(c *ui.Context) {
			c.SetTheme(th)
			app.View(c)
		}
		_ = ui.Render(viewFn, 420, 868, 2.0)
		img := ui.Render(viewFn, 420, 868, 2.0)
		f, err := os.Create(path)
		if err != nil {
			t.Fatalf("create %s: %v", path, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("encode %s: %v", path, err)
		}
	}

	save(outLight, ui.LightTheme())
	save(outDark, ui.DarkTheme())

	if outDesktop != "" {
		saveAt := func(path string, th *ui.Theme, w, h int) {
			viewFn := func(c *ui.Context) {
				c.SetTheme(th)
				app.View(c)
			}
			_ = ui.Render(viewFn, w, h, 2.0)
			img := ui.Render(viewFn, w, h, 2.0)
			f, err := os.Create(path)
			if err != nil {
				t.Fatalf("create %s: %v", path, err)
			}
			defer f.Close()
			_ = png.Encode(f, img)
		}
		// Mock night-sky desktop wallpaper preview for visual inspection of the device dashboard.
		wallImg := ui.Render(func(c *ui.Context) {
			ui.Box(c).Fill().Gradient(ui.Hex("#162352"), ui.Hex("#0B112B"), 180).Children(func() {
				ui.Box(c).Absolute().Right(180).Top(32).Size(44, 44).Radius(22).Background(ui.Hex("#FFF6D1"))
				ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(140).Gradient(ui.RGBA(20, 38, 84, 0), ui.Hex("#090E22"), 180)
			})
		}, 960, 600, 1.0)
		app.screenPeek = map[string]*ui.Bitmap{"": ui.NewBitmap(wallImg), "100.71.61.108:7890": ui.NewBitmap(wallImg)}
		app.settings.TailnetLogin = "SuInk@github"
		app.chatUnread = 1

		for _, pg := range []struct {
			name string
			page navPage
		}{{"windows", navWindows}, {"devices", navDevices}, {"dev-live", navDevices}, {"dev-locked", navDevices}, {"dev-mini", navDevices}, {"sharing", navHostSharing}, {"prefs", navPreferences}} {
			app.page = pg.page
			app.snapshot.Host.ScreenLocked = pg.name == "dev-locked"
			app.deviceSel = map[string]string{
				"dev-live":   "pc:f73613e6",
				"dev-locked": "pc:f73613e6",
				"dev-mini":   "pc:99a1cc02",
				"devices":    "self",
			}[pg.name]
			saveAt(outDesktop+"-"+pg.name+".png", ui.LightTheme(), 1200, 780)
			if pg.name == "dev-mini" || pg.name == "dev-live" || pg.name == "dev-locked" {
				saveAt(outDesktop+"-"+pg.name+"-dark.png", ui.DarkTheme(), 1200, 780)
			}
		}
		app.snapshot.Host.ScreenLocked = false
		app.page = navWindows
	}

	if outPrefs != "" {
		app.page = navPreferences
		save(outPrefs, ui.DarkTheme())
		app.page = navWindows
	}

	if outStream != "" {
		mockCanvas := ui.Render(func(c *ui.Context) {
			c.SetTheme(ui.DarkTheme())
			th := c.Theme()
			ui.Row(c).Fill().Background(ui.Hex("#1E1F22")).Children(func() {
				ui.Column(c).Width(210).FillHeight().Padding(14).Gap(8).Background(ui.Hex("#25262A")).Children(func() {
					ui.Text(c, "EXPLORER").FontSize(11).Bold().TextColor(th.TextMuted)
					ui.Text(c, "internal/uiapp/app.go").FontSize(12.5).TextColor(ui.RGB(88, 166, 255))
					ui.Text(c, "internal/uiapp/menus_and_prefs.go").FontSize(12.5)
					ui.Text(c, "internal/host/abr.go").FontSize(12.5)
					ui.Text(c, "internal/transport/webrtc.go").FontSize(12.5)
				})
				ui.Column(c).Grow(1).FillHeight().Padding(18, 22).Gap(8).Children(func() {
					ui.Text(c, "package uiapp // Live Remote Window Stream (Antigravity)").FontSize(13).TextColor(th.TextMuted)
					ui.Divider(c)
					ui.Text(c, "func (a *App) buildDisplayMenu(m *ui.Menu, winID uint32) {").FontSize(13)
					ui.Text(c, "    // Full Display, Control, Shortcut, and Network menus with live HUD").FontSize(13).TextColor(ui.RGB(120, 200, 140))
					ui.Text(c, "}").FontSize(13)
				})
			})
		}, 1000, 620, 2.0)

		var rgbaImg image.Image = mockCanvas
		app.mode = modeWindowStream
		app.activeWindow = &protocol.WindowInfo{
			WindowID: 101,
			AppName:  "Antigravity",
			Title:    "anyremote — internal/uiapp/menus_and_prefs.go",
		}
		app.streamBitmap = ui.NewBitmap(rgbaImg)
		app.lastFrameW = 2000
		app.lastFrameH = 1240
		app.settings.AutoFitRemoteWin = false
		app.settings.ShowStatsHUD = true
		loss := 1.2
		app.rttMs, app.lastFPS, app.bitrateKBps, app.fpsTick = 23, 58, 420, time.Now().Add(time.Hour)
		app.streamStats = protocol.StreamStats{FPS: 58, FrameMs: 26, Via: "tailnet-udp", LossPct: &loss, Codec: "hevc", Encoder: "hardware",
			Capture: "ScreenCaptureKit", AppVersion: "0.2.5", System: "macOS 15.1 (arm64)", ClientIP: "100.64.0.8", HostIP: "100.64.0.9", Route: "tailnet-relay", Sealed: true}
		save(outStream, ui.DarkTheme())
	}
}
