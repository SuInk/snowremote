package uiapp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// MARK: - What is being looked at in a viewer
//
// A viewer is another process, or at least another App, so the main window can't see what is read in it and would go on
// marking 待回复 what was. A viewer whose window is in front keeps a file of its own saying which
// window it shows, touched every second and gone once it isn't in front. One left by a viewer that
// crashed goes stale.

const (
	viewerSeenStale  = 15 * time.Second
	viewerTouchEvery = 5 * time.Second
)

type viewerSeen struct {
	Host   string `json:"host"`
	Window uint32 `json:"window"`
}

func (a *App) viewerSeenDir() string {
	return filepath.Join(filepath.Dir(settingsFilePath(a.configDir)), "viewing")
}

// noteViewerSeen keeps this viewer's file; front: its window is the one in front.
func (a *App) noteViewerSeen(front bool) {
	var now viewerSeen
	if front && a.mode == modeWindowStream && a.activeWindow != nil && a.streamBitmap != nil {
		now = viewerSeen{Host: a.snapshot.Host.HostID, Window: a.activeWindow.WindowID}
	}
	path := filepath.Join(a.viewerSeenDir(), fmt.Sprintf("%d-%p.json", os.Getpid(), a)) // desktops share a process (beside.go)
	switch {
	case now == viewerSeen{}:
		if a.viewerSaid != now {
			_ = os.Remove(path)
		}
	case now == a.viewerSaid:
		if info, err := os.Stat(path); err == nil {
			if time.Since(info.ModTime()) < viewerTouchEvery {
				return
			}
			t := time.Now()
			if os.Chtimes(path, t, t) == nil {
				return
			}
		}
		fallthrough
	default:
		b, _ := json.Marshal(now)
		_ = os.MkdirAll(filepath.Dir(path), 0o700)
		if os.WriteFile(path, b, 0o600) != nil {
			now = viewerSeen{}
		}
	}
	a.viewerSaid = now
}

// readViewerSeen is what viewers have in front now, and removes files left behind.
func readViewerSeen(dir string) []viewerSeen {
	entries, _ := os.ReadDir(dir)
	var out []viewerSeen
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		info, err := e.Info()
		if err != nil {
			continue
		}
		if age := time.Since(info.ModTime()); age > viewerSeenStale {
			if age > time.Minute {
				_ = os.Remove(path)
			}
			continue
		}
		var v viewerSeen
		if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &v) == nil && v.Window != 0 {
			out = append(out, v)
		}
	}
	return out
}

// clearViewerSeen takes 待回复 off the windows a viewer has in front.
func (a *App) clearViewerSeen(seen []viewerSeen) {
	for _, v := range seen {
		if v.Host == a.aiHost {
			delete(a.aiUnseen, windowKey(v.Window))
		}
	}
}

// watchViewerSeen runs every second: a viewer says what it shows, the main window reads it.
func (a *App) watchViewerSeen() {
	if a.viewer {
		a.runUI(func() { a.noteViewerSeen(a.win != nil && a.win.IsFocused()) })
		return
	}
	if !a.desktop {
		return
	}
	if seen := readViewerSeen(a.viewerSeenDir()); len(seen) > 0 {
		a.runUI(func() { a.clearViewerSeen(seen) })
	}
}
