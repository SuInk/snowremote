package uiapp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"anyremote/internal/protocol"
)

// MARK: - One Dock icon for each remote app
//
// The windows of one app of a computer share a viewer process on the Mac, and with it one icon in the
// Dock, as the app's own do there. The process listens on a socket in the settings folder; the main
// app, about to open another window of that app, asks there first and starts a viewer only when
// nobody answers.

// viewerAsk asks a viewer to show a window: Window of the computer it shows, reached at Endpoint.
// Window 0 only asks whether it is there.
type viewerAsk struct {
	Endpoint string `json:"endpoint"`
	Window   uint32 `json:"window"`
}

// appViewerKey names the app win belongs to, on its computer. "": not known, so it gets a viewer to itself.
func (a *App) appViewerKey(win protocol.WindowInfo) string {
	id := win.AppID
	if app, ok := a.appOf(win); ok {
		id = app.ID
	}
	if id == "" || a.snapshot.Host.HostID == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(a.snapshot.Host.HostID + "\n" + id))
	return hex.EncodeToString(sum[:8])
}

// appViewerSocket is where the viewer of key listens, or "" when it can't.
func appViewerSocket(configDir, key string) string {
	path := filepath.Join(filepath.Dir(settingsFilePath(configDir)), "viewers", key+".sock")
	if key == "" || len(path) > 100 { // macOS takes 103 bytes
		return ""
	}
	return path
}

// appViewerStarting holds a lock for each socket while a window is handed over: two opened quickly,
// one after the other, must not both find nobody there.
var appViewerStarting sync.Map // socket path → *sync.Mutex

// appViewerStartWait is how long a started viewer has to answer before the next window stops waiting for it.
var appViewerStartWait = 15 * time.Second

// openInAppViewer has the viewer listening at socket show what ask names, or starts one that does.
func openInAppViewer(socket string, ask viewerAsk, start func() error) {
	if socket == "" {
		_ = start()
		return
	}
	mu, _ := appViewerStarting.LoadOrStore(socket, new(sync.Mutex))
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()
	if askViewer(socket, ask) || start() != nil {
		return
	}
	for end := time.Now().Add(appViewerStartWait); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if askViewer(socket, viewerAsk{}) {
			return
		}
	}
}

// askViewer reports whether the viewer at socket took ask.
func askViewer(socket string, ask viewerAsk) bool {
	c, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return false
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	var took bool
	return json.NewEncoder(c).Encode(ask) == nil && json.NewDecoder(c).Decode(&took) == nil && took
}

// ServeAppViewer has this viewer show the other windows of the app key names too. Call it on the main
// thread, after AttachWindow.
func (a *App) ServeAppViewer(key string) {
	socket := appViewerSocket(a.configDir, key)
	if socket == "" {
		return
	}
	if err := serveViewerAsks(socket, func(ask viewerAsk) (open bool) {
		mygo.RunOnMain(func() {
			open = len(openViewers()) > 0 // else the last window just closed: the process is on its way out
			if open {
				a.openBeside(ask.Endpoint, ask.Window)
			}
		})
		return open
	}); err != nil {
		log.Printf("viewer: %v", err)
	}
}

// serveViewerAsks answers at socket with what show says of each ask.
func serveViewerAsks(socket string, show func(viewerAsk) bool) error {
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return err
	}
	_ = os.Remove(socket) // left by one that crashed: whoever started this one found nobody there
	l, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(10 * time.Second))
				var ask viewerAsk
				if json.NewDecoder(c).Decode(&ask) != nil {
					return
				}
				_ = json.NewEncoder(c).Encode(ask.Window == 0 || show(ask))
			}()
		}
	}()
	return nil
}
