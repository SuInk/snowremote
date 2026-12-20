package uiapp

import (
	"bytes"
	"image"
	"image/png"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"golang.org/x/image/draw"

	"anyremote/internal/protocol"
)

// MARK: - A remote window in a window of its own
//
// On the Mac a remote window or desktop opens in a window of its own, with its own icon in the
// Dock: the app's icon (Codex for Codex), so it sits among the Mac's own windows as the app does.
// macOS gives an app one Dock icon, so each one is a viewer: the same app started again (open -n)
// with -viewer, connected to that computer, showing that one picture and nothing else. Closing it
// ends the stream and the viewer with it.

// viewerSpawns says whether this app opens remote windows in viewers: the Mac's main window does;
// a viewer itself, the phone layout and other systems show them in place.
func (a *App) viewerSpawns() bool {
	return runtime.GOOS == "darwin" && !a.viewer && a.desktop && a.conn != nil && viewerBundle() != ""
}

// viewerBundle is the .app this process runs from, or "" when it isn't one (go run, tests).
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

// spawnViewer opens win (a window, or a display by its DisplayID) of the connected computer in a
// viewer.
func (a *App) spawnViewer(win protocol.WindowInfo) {
	ep := a.conn.Endpoint()
	if ep == "" {
		ep = a.desiredEndpoint
	}
	args := []string{"-n", "-a", viewerBundle(), "--args",
		"-viewer", "-no-local-host",
		"-connect", ep,
		"-auto-window", strconv.FormatUint(uint64(win.WindowID), 10),
	}
	if err := exec.Command("open", args...).Start(); err != nil {
		log.Printf("viewer: %v", err)
		a.errorBanner = err.Error()
	}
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
		return
	}
	if a.viewerShown && !a.viewerQuitting {
		a.viewerQuitting = true
		mygo.App.Quit()
	}
}

// viewerDressed titles the viewer's window after what it shows and gives it the app's Dock icon:
// the computer's copy of the icon, asked for, or this Mac's copy of the same app meanwhile.
func (a *App) viewerDressed(win protocol.WindowInfo) {
	title := win.AppName
	if win.Title != "" && win.Title != title {
		title += " — " + win.Title
	}
	title += " · " + a.hostDisplayName()
	if a.win != nil {
		a.win.SetTitle(title)
	}
	if protocol.IsDisplayStream(win.WindowID) {
		return // the whole desktop keeps AnyRemote's icon
	}
	if win.AppPath != "" {
		if raw, err := mygo.Shell.FileIcon(win.AppPath, 256); err == nil && len(raw) > 0 {
			_ = mygo.App.Dock.SetIcon(withAnyRemoteBadge(raw))
		}
	}
	a.viewerAppID = win.AppID
	if a.conn != nil && win.AppID != "" {
		_ = a.conn.GetAppIcons([]string{win.AppID}, 256)
	}
}

// onViewerIcon puts the computer's icon for the viewer's app in the Dock.
func (a *App) onViewerIcon(ic protocol.AppIcon) {
	if !a.viewer || ic.AppID == "" || ic.AppID != a.viewerAppID || len(ic.PNG) == 0 {
		return
	}
	_ = mygo.App.Dock.SetIcon(withAnyRemoteBadge(ic.PNG))
}

// withAnyRemoteBadge puts AnyRemote's icon small in the bottom right corner of an app's icon, as
// macOS marks an alias: the Dock shows Codex, and that it's Codex through AnyRemote.
func withAnyRemoteBadge(icon []byte) []byte {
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
				a.openWindowForLayout(w)
				return true
			}
		}
	}
	return false
}
