package uiapp

import (
	"bytes"
	"image"
	"image/png"
	"log"
	"math"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"golang.org/x/image/draw"

	"anyremote/internal/protocol"
	"anyremote/internal/tailnet"
)

// MARK: - A remote window in a window of its own
//
// On the Mac a remote window opens in a window of its own, with its own icon in the Dock (a whole
// desktop has none of its own: it is another window of the main app, beside.go): the app's icon (Codex for
// Codex), so it sits among the Mac's own windows as the app does. macOS gives an app one Dock icon,
// so each remote app is a viewer: the same app started again (open -n) with -viewer, connected to
// that computer, showing its pictures and nothing else: the one it was opened for, and others of
// that computer in tabs (viewer_tabs.go). That app's other windows open in the same viewer
// (app_viewers.go). Closing it ends the stream and the viewer with it.

// viewerSpawns says whether this app opens remote windows in viewers: any desktop main window does,
// however narrow, when running as a real app window (not a viewer itself, or headless go test).
//
// On Windows and Linux not when only the app's own Tailscale node reaches the computer: a viewer
// would start that node a second time, the two would take the connection from each other, and it
// would load for good. The window opens in this one then, over the connection there is.
func (a *App) viewerSpawns() bool {
	if a.viewer || !a.isDesktopClient() || a.conn == nil || a.win == nil {
		return false
	}
	if runtime.GOOS == "darwin" {
		return viewerBundle() != ""
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "linux" {
		return viewerExecutable() != "" && !viewerNeedsTailnet(a.conn.Endpoint())
	}
	return false
}

// viewerBundle is the .app this process runs from on macOS, or "" when it isn't one (go run, tests).
func viewerBundle() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	i := strings.Index(exe, ".app/Contents/MacOS/")
	if i < 0 {
		return ""
	}
	return exe[:i+len(".app")]
}

// viewerExecutable is the binary path to spawn a viewer process on Windows and Linux (excluding go test binaries).
func viewerExecutable() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return ""
	}
	low := strings.ToLower(exe)
	if strings.HasSuffix(low, ".test") || strings.HasSuffix(low, ".test.exe") {
		return ""
	}
	return exe
}

// spawnViewer opens win (a window, or a display by its DisplayID) of the connected computer in a
// viewer window of its own.
func (a *App) spawnViewer(win protocol.WindowInfo) {
	ep := a.conn.Endpoint()
	if ep == "" {
		ep = a.desiredEndpoint
	}
	if runtime.GOOS == "darwin" && protocol.IsDisplayStream(win.WindowID) {
		a.openBeside(ep, win.WindowID)
		return
	}
	winArg := strconv.FormatUint(uint64(win.WindowID), 10)
	viewerArgs := []string{"-viewer", "-no-local-host", "-connect", ep, "-auto-window", winArg}
	if viewerNeedsTailnet(ep) {
		// Need the embedded tailnet node if the system Tailscale app isn't routing tailnet addresses.
		viewerArgs = []string{"-viewer", "-connect", ep, "-auto-window", winArg}
	}
	if runtime.GOOS == "darwin" {
		key := a.appViewerKey(win)
		if key != "" {
			viewerArgs = append(viewerArgs, "-viewer-of", key)
		}
		go openInAppViewer(appViewerSocket(a.configDir, key), viewerAsk{Endpoint: ep, Window: win.WindowID}, func() error {
			err := startViewer(viewerArgs)
			if err != nil {
				log.Printf("viewer: %v", err)
				a.runUI(func() { a.errorBanner = err.Error() })
			}
			return err
		})
		return
	}
	if err := exec.Command(viewerExecutable(), viewerArgs...).Start(); err != nil {
		log.Printf("viewer: %v", err)
		a.errorBanner = err.Error()
	}
}

// startViewer starts this app again with args.
var startViewer = func(args []string) error {
	return exec.Command("open", append([]string{"-n", "-a", viewerBundle(), "--args"}, args...)...).Run()
}

// systemTailnet reports whether the Tailscale app on this Mac is connected; tests replace it.
var systemTailnet = func() bool { ips, _ := tailnet.SystemOnlinePeerIPs(); return len(ips) > 0 }

// viewerNeedsTailnet reports whether a viewer of ep must run the Tailscale node itself: only for an
// address on the tailnet, without the Tailscale app to reach it. The main app runs the same node
// with the same keys, and two at once take the connection from each other.
func viewerNeedsTailnet(ep string) bool {
	if i := strings.Index(ep, "://"); i >= 0 {
		ep = ep[i+3:]
	}
	ep, _, _ = strings.Cut(ep, "/")
	host, _, err := net.SplitHostPort(ep)
	if err != nil {
		host = ep
	}
	return tailnet.IsTailnetHost(host) && !systemTailnet()
}

// viewerFrame runs each frame in a viewer: it quits once its picture has been shown and closed.
func (a *App) viewerFrame() {
	if !a.viewer {
		return
	}
	if a.mode == modeWindowStream && a.activeWindow != nil {
		if !a.viewerShown {
			a.viewerShown = true
			a.viewerDressed(*a.activeWindow)
		}
		a.syncViewerTabs()
		if !a.viewerFrameFitted && a.streamBitmap != nil && !a.zooming {
			fw, fh := a.streamBitmap.Size()
			if fw > 0 && fh > 0 {
				a.viewerFrameFitted = true
				// Preserve the initial 1:1 point width from win.Bounds and only snap height to frame aspect!
				a.fitViewerWindow(float64(fw), float64(fh), false)
			}
		}
		return
	}
	if a.viewerShown && !a.viewerQuitting {
		a.viewerQuitting = true
		if len(besides.list) > 0 {
			go a.win.Close() // not from within its own frame
			return
		}
		mygo.App.Quit()
	}
}

// viewerDressed titles the viewer's window after what it shows and gives it the app's Dock icon:
// the computer's copy of the icon, asked for, or this Mac's copy of the same app meanwhile.
func (a *App) viewerDressed(win protocol.WindowInfo) {
	a.viewerTitled(win)
	if a.win != nil && win.Bounds.Width > 0 && win.Bounds.Height > 0 {
		if a.zoomTo.Width > 0 {
			return // it has its size and place
		}
		a.fitViewerWindow(win.Bounds.Width, win.Bounds.Height, true)
		if n := (len(openViewers()) - 1) % 6; a.beside && n > 0 && !a.win.IsFullScreen() {
			x, y := a.win.Position()
			a.win.SetPosition(x+28*n, y+28*n) // not right over the one before
		}
	}
}

// viewerTitled is viewerDressed without the window's size, which stays from one tab to another.
func (a *App) viewerTitled(win protocol.WindowInfo) {
	title := win.AppName
	if win.Title != "" && win.Title != title {
		title += " — " + win.Title
	}
	title += " · " + a.hostDisplayName()
	if a.win == nil || !a.viewer {
		return // headless: no window, no Dock; the main window keeps its own name
	}
	a.win.SetTitle(title)
	if a.beside {
		return // the Dock's icon is the main app's
	}
	if protocol.IsDisplayStream(win.WindowID) {
		// A tab with the whole desktop. The Dock keeps the app's icon: SnowRemote's own there would be
		// a second one beside the main app's.
		return
	}
	if a.viewerAppID != "" {
		return // likewise another app's window in a tab: the icon stands for the app it was opened for
	}
	if win.AppPath != "" {
		if raw, err := mygo.Shell.FileIcon(win.AppPath, 256); err == nil && len(raw) > 0 {
			_ = mygo.App.Dock.SetIcon(withSnowRemoteBadge(raw))
		}
	}
	a.viewerAppID = win.AppID
	if a.conn != nil && win.AppID != "" {
		_ = a.conn.GetAppIcons([]string{win.AppID}, 256)
	}
}

// onViewerIcon puts the computer's icon for the viewer's app in the Dock.
func (a *App) onViewerIcon(ic protocol.AppIcon) {
	if !a.viewer || a.beside || a.win == nil || ic.AppID == "" || ic.AppID != a.viewerAppID || len(ic.PNG) == 0 {
		return
	}
	_ = mygo.App.Dock.SetIcon(withSnowRemoteBadge(ic.PNG))
}

// withSnowRemoteBadge puts SnowRemote's icon small in the bottom right corner of an app's icon, as
// macOS marks an alias: the Dock shows Codex, and that it's Codex through SnowRemote.
func withSnowRemoteBadge(icon []byte) []byte {
	base, _, err := image.Decode(bytes.NewReader(icon))
	if err != nil {
		return icon
	}
	badge, _, err := image.Decode(bytes.NewReader(appIconPNG))
	if err != nil {
		return icon
	}
	const size = 512
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(out, out.Bounds(), base, base.Bounds(), draw.Over, nil)
	b := size * 42 / 100
	r := image.Rect(size-b, size-b, size, size)
	draw.CatmullRom.Scale(out, r, badge, badge.Bounds(), draw.Over, nil)
	var buf bytes.Buffer
	if png.Encode(&buf, out) != nil {
		return icon
	}
	return buf.Bytes()
}

func (a *App) viewerBarInset() int {
	if a.settings.AutoHideStreamBar {
		return 0
	}
	return ViewerBarHeight
}

// fitViewerWindow sizes the standalone viewer window so its stage (window height minus any
// visible fixed top bar) matches the remote frame's exact aspect ratio (fw:fh), eliminating
// top/bottom black letterbox bands around the remote screen.
func (a *App) fitViewerWindow(fw, fh float64, center bool) {
	if a.win == nil || fw <= 0 || fh <= 0 || a.win.IsFullScreen() {
		return
	}
	aspect := fw / fh
	if aspect < 0.4 || aspect > 4.0 {
		return
	}
	barH := a.viewerBarInset()
	wa := mygo.Screen.DisplayMatching(a.win.Bounds()).WorkArea
	maxW, maxH := viewerRoomWithBar(wa, barH)
	var stageW, stageH float64
	if !center {
		// Snap current user-chosen width to exact frame aspect ratio.
		cw, _ := a.win.ContentSize()
		if cw > 360 {
			stageW = min(maxW, float64(cw))
			stageH = math.Round(stageW / aspect)
			if stageH > maxH {
				stageH = math.Floor(maxH)
				stageW = math.Round(stageH * aspect)
			}
			a.win.SetContentSize(int(stageW), int(stageH)+barH)
			return
		}
	}
	w, h, _ := viewerFitWithBar(fw, fh, wa, barH)
	a.win.SetContentSize(w, h)
	if center {
		a.win.Center()
	}
}

// viewerRoom is the largest picture a viewer's window has room for on a screen.
func viewerRoom(wa mygo.Rectangle) (maxW, maxH float64) {
	return viewerRoomWithBar(wa, ViewerBarHeight)
}

func viewerRoomWithBar(wa mygo.Rectangle, barH int) (maxW, maxH float64) {
	if wa.Width > 300 && wa.Height > 300 {
		return float64(wa.Width) - 40, float64(wa.Height) - float64(barH) - 28
	}
	return 1400, 860
}

// viewerFit is the size of a viewer's window opened for a picture of fw by fh points. It keeps exact
// 1:1 remote logical points wherever they fit on the local monitor, so 2x captured pixels downsample
// by an exact 2:1 integer ratio on 1x external monitors (e.g. 2560×1440) without fractional blur.
func viewerFit(fw, fh float64, wa mygo.Rectangle) (w, h int, ok bool) {
	return viewerFitWithBar(fw, fh, wa, ViewerBarHeight)
}

func viewerFitWithBar(fw, fh float64, wa mygo.Rectangle, barH int) (w, h int, ok bool) {
	aspect := fw / fh
	if fw <= 0 || fh <= 0 || aspect < 0.4 || aspect > 4 {
		return 0, 0, false
	}
	maxW, maxH := viewerRoomWithBar(wa, barH)
	stageW := max(360, math.Round(fw))
	stageH := math.Round(stageW / aspect)
	if stageW > maxW {
		stageW = math.Floor(maxW)
		stageH = math.Round(stageW / aspect)
	}
	if stageH > maxH {
		stageH = math.Floor(maxH)
		stageW = math.Round(stageH * aspect)
	}
	return int(stageW), int(stageH) + barH, true
}

// viewerOpenTarget opens what the viewer was started for once the computer is connected: a window
// by ID, or a display.
func (a *App) viewerOpenTarget(snap protocol.StateSnapshot, id uint32) bool {
	if protocol.IsDisplayStream(id) {
		for _, d := range snap.Displays {
			if d.DisplayID == id {
				a.openDisplay(d)
				return true
			}
		}
		return false
	}
	for _, app := range snap.Apps {
		for _, w := range app.Windows {
			if w.WindowID == id {
				if w.AppPath == "" {
					w.AppPath = app.AppPath
				}
				a.openWindowStream(w)
				return true
			}
		}
	}
	return false
}
