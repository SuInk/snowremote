package uiapp

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/discovery"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
	"anyremote/internal/securechan"
)

// Window thumbnails: while the windows page is open, the app asks the computer for a small still of
// every open window and shows it on the window's card. Stills are refreshed every thumbRefresh, and
// at once when a window shows up that has none yet.

const (
	thumbRefresh       = 8 * time.Second
	thumbMaxWidth      = 640  // pixels: sharp enough for a card on a Retina display, ~30 KB each
	peekMinWidth       = 960  // a computer's screen: at least this wide, for the small cards
	peekMaxWidth       = 2560 // and at most this, which is the host's own limit
	thumbAspect        = 1.6  // cards show the top of the window in a 16:10 frame
	maxScreenPeekFiles = 40   // cap cached screen stills so stale endpoints don't grow unbounded
)

const remotePeekInterval = 45 * time.Second

type remotePreview struct {
	host, loginUser   string
	started, lockedAt time.Time
}

// thumbState is the app's thumbnail cache; it lives on App.
type thumbState struct {
	// screenPeek is each computer's main display as last seen, by endpoint (previewOf).
	screenPeek     map[string]*ui.Bitmap
	screenPeekHash map[string][32]byte // sha256 of last saved JPEG per endpoint
	peekAt         time.Time
	peekWidth    int // pixels asked for at peekAt
	remotePeekAt map[string]remotePreview
	peekAspect   map[string]float32 // the main screen's width over height, by endpoint
	thumbs       map[uint32]*ui.Bitmap
	thumbAt      time.Time       // when the last batch was asked for
	thumbSeen    map[uint32]bool // windows the last batch covered
}

// Window IDs belong to one connection. Keep saved device previews separately.
func (a *App) clearSessionThumbnails() {
	a.thumbs, a.thumbSeen, a.stillJPEG = nil, nil, nil
	a.thumbAt, a.peekAt, a.peekWidth = time.Time{}, time.Time{}, 0
}

// Drop closed windows even when the windows page isn't being rendered.
// Removing their request markers also rejects late replies.
func (t *thumbState) pruneThumbnails(s protocol.StateSnapshot, stills map[uint32][]byte) {
	if len(t.thumbs)+len(t.thumbSeen)+len(stills) == 0 {
		return
	}
	// A minimized window only needs its compressed still. An unchanged
	// picture will not be sent twice by a host on the same connection.
	live := make(map[uint32]bool, len(t.thumbSeen))
	for _, app := range s.Apps {
		for _, w := range app.Windows {
			live[w.WindowID] = !w.Minimized || stills[w.WindowID] == nil
		}
	}
	for _, d := range s.Displays {
		live[d.DisplayID] = true
	}
	for id := range t.thumbs {
		if !live[id] {
			delete(t.thumbs, id)
		}
	}
	for id := range t.thumbSeen {
		if !live[id] {
			delete(t.thumbSeen, id)
		}
	}
	for id := range stills {
		if _, present := live[id]; !present {
			delete(stills, id)
		}
	}
}

// onThumbnail decodes a still off the UI thread and stores it.
func (a *App) onThumbnail(th protocol.WindowThumbnail, post func(func())) {
	img, err := jpeg.Decode(bytes.NewReader(th.JPEG))
	if err != nil {
		return
	}
	bmp := ui.NewBitmap(img)
	post(func() {
		// A reply can finish decoding after hideWindow. Save its compressed
		// still as usual without leaving the decoded bitmap in a hidden window.
		if windowHidden.Load() && !a.viewer {
			defer a.releaseHiddenBitmaps()
		}
		if th.WindowID == protocol.WallpaperStillID {
			if a.conn != nil {
				a.keepWallpaper(a.snapshot.Host.HostID, th.JPEG, bmp)
			}
			return
		}
		if !protocol.IsDisplayStream(th.WindowID) {
			if !a.thumbSeen[th.WindowID] {
				return
			}
			a.noteStill(th.WindowID, th.JPEG, bmp, false)
		} else if a.conn == nil {
			return
		}
		if a.thumbs == nil {
			a.thumbs = map[uint32]*ui.Bitmap{}
		}
		a.thumbs[th.WindowID] = bmp
		if protocol.IsDisplayStream(th.WindowID) {
			if a.screenPeek == nil {
				a.screenPeek = map[string]*ui.Bitmap{}
			}
			ep := a.conn.Endpoint()
			if !mostlyBlack(img) { // asleep or black: the last one says more
				a.screenPeek[ep] = bmp
				a.keepScreenPeek(ep, th.JPEG)
				a.noteStill(th.WindowID, th.JPEG, bmp, true)
			}
		}
	})
}

// screenPeekPath is where a computer's last screen still is kept, so the device page shows it
// while the computer is away or asleep, as UU 远程 does.
func screenPeekPath(dir, key string) string {
	if dir == "" {
		dir = auth.DefaultConfigDir()
	}
	h := sha1.Sum([]byte(key))
	return filepath.Join(dir, "screens", hex.EncodeToString(h[:8])+".jpg")
}

func saveScreenPeek(dir, key string, data []byte) {
	p := screenPeekPath(dir, key)
	screenDir := filepath.Dir(p)
	_ = os.MkdirAll(screenDir, 0o700)
	if os.WriteFile(p, data, 0o600) == nil {
		trimScreenPeeks(screenDir, maxScreenPeekFiles)
	}
}

func trimScreenPeeks(dir string, max int) {
	if max <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= max {
		return
	}
	type fileEntry struct {
		path string
		mod  time.Time
	}
	files := make([]fileEntry, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jpg") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, fileEntry{path: filepath.Join(dir, e.Name()), mod: info.ModTime()})
	}
	if len(files) <= max {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.After(files[j].mod) })
	for _, f := range files[max:] {
		_ = os.Remove(f.path)
	}
}

func (a *App) keepScreenPeek(key string, data []byte) {
	if len(data) == 0 {
		return
	}
	sum := sha256.Sum256(data)
	if prev, ok := a.screenPeekHash[key]; ok && prev == sum {
		return
	}
	if a.screenPeekHash == nil {
		a.screenPeekHash = map[string][32]byte{}
	}
	a.screenPeekHash[key] = sum
	go saveScreenPeek(a.configDir, key, data)
}

// screenPeekFor is the still to draw for a computer: the one in memory, else the one kept on disk
// (read once), else none.
func (a *App) screenPeekFor(key string) *ui.Bitmap {
	if bmp, ok := a.screenPeek[key]; ok {
		return bmp
	}
	if a.screenPeek == nil {
		a.screenPeek = map[string]*ui.Bitmap{}
	}
	var bmp *ui.Bitmap
	if data, err := os.ReadFile(screenPeekPath(a.configDir, key)); err == nil {
		if a.screenPeekHash == nil {
			a.screenPeekHash = map[string][32]byte{}
		}
		a.screenPeekHash[key] = sha256.Sum256(data)
		if img, err := jpeg.Decode(bytes.NewReader(data)); err == nil {
			bmp = ui.NewBitmap(img)
		}
	}
	a.screenPeek[key] = bmp // nil too: don't read again
	return bmp
}

// Drop the old route before it can reappear after a network switch or offline period.
func (a *App) setDiscovered(list []discovery.DiscoveredHost) {
	if len(a.remotePeekAt) != 0 {
		current := make(map[string]string)
		for _, d := range bestRoutes(list) {
			if d.Host.HasGUI {
				current[d.Endpoint] = d.Host.HostID
			}
		}
		for _, old := range bestRoutes(a.discovered) {
			if id, ok := current[old.Endpoint]; !ok || id != old.Host.HostID {
				delete(a.remotePeekAt, old.Endpoint)
			}
		}
	}
	a.discovered = list
}

// A live session supersedes pending and cached previews on every route to this host.
func (a *App) forgetLockPreview(pc sideComputer) {
	for ep, preview := range a.remotePeekAt {
		if ep == pc.ep || (pc.id != "" && preview.host == pc.id) {
			delete(a.remotePeekAt, ep)
		}
	}
}

// Ignore delayed results after a newer request or a live connection.
func (a *App) updatePreviewLock(key string, preview remotePreview, locked bool, user string) bool {
	if a.remotePeekAt[key] != preview {
		return false
	}
	preview.lockedAt = time.Time{}
	preview.loginUser = ""
	if locked {
		preview.lockedAt = time.Now()
		preview.loginUser = user
	}
	a.remotePeekAt[key] = preview
	return true
}

// maybeRemotePeek fetches an online computer's desktop picture for its device page without connecting
// to it: a short connection that asks for it (and for the main screen, while there is no such picture),
// keeps them, and closes. Every 45 s while the page shows, which also tells whether it is locked.
func (a *App) maybeRemotePeek(pc sideComputer, width int) {
	if pc.ep == "" || pc.server || a.authStore == nil {
		return
	}
	if a.remotePeekAt == nil {
		a.remotePeekAt = map[string]remotePreview{}
	}
	preview := a.remotePeekAt[pc.ep]
	if preview.host != pc.id {
		preview = remotePreview{host: pc.id}
	}
	if time.Since(preview.started) < remotePeekInterval {
		return
	}
	preview.started = time.Now()
	a.remotePeekAt[pc.ep] = preview
	key, store := pc.ep, a.authStore
	host, noWallpaper := pc.id, a.wallpaperOf(pc.id) == nil
	expect := ""
	if securechan.IsHostID(pc.id) {
		expect = pc.id
	}
	go func() {
		got := make(chan struct{}, 4)
		cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
			Endpoint: key, Store: store, ForceTCP: true, Peek: true, ExpectedHostID: expect,
			DialTimeout: 4 * time.Second,
			Callbacks: clientconn.Callbacks{OnThumbnail: func(th protocol.WindowThumbnail) {
				img, err := jpeg.Decode(bytes.NewReader(th.JPEG))
				if err != nil {
					return
				}
				bmp := ui.NewBitmap(img)
				// A screen that's asleep or black says nothing: the desktop picture shows instead.
				real := th.WindowID != protocol.WallpaperStillID && !mostlyBlack(img)
				if th.WindowID != protocol.WallpaperStillID && !real {
					got <- struct{}{}
					return
				}
				a.runUI(func() {
					if windowHidden.Load() && !a.viewer {
						defer a.releaseHiddenBitmaps()
					}
					if a.screenPeek == nil {
						a.screenPeek = map[string]*ui.Bitmap{}
					}
					if !real {
						a.keepWallpaper(host, th.JPEG, bmp)
						return
					}
					a.screenPeek[key] = bmp
					a.keepScreenPeek(key, th.JPEG)
				})
				got <- struct{}{}
			}},
		})
		if err != nil {
			a.runUI(func() {
				a.updatePreviewLock(key, preview, false, "")
			})
			return
		}
		defer cli.Close()
		locked := snap.Host.ScreenLocked
		aspect := float32(0)
		for i, d := range snap.Displays {
			if (i == 0 || d.Main) && d.Bounds.Height > 0 {
				aspect = float32(d.Bounds.Width / d.Bounds.Height)
			}
		}
		user := snap.Host.LoginUser
		a.runUI(func() {
			if a.sideConnected(pc) || !a.updatePreviewLock(key, preview, locked, user) {
				return
			}
			if aspect > 0 {
				if a.peekAspect == nil {
					a.peekAspect = map[string]float32{}
				}
				a.peekAspect[key] = aspect
			}
		})
		var ids []uint32
		for _, d := range snap.Displays {
			if d.Main {
				ids = append(ids, d.DisplayID)
			}
		}
		if len(ids) == 0 && len(snap.Displays) > 0 {
			ids = append(ids, snap.Displays[0].DisplayID)
		}
		if locked || !noWallpaper {
			ids = nil
		}
		ids = append(ids, protocol.WallpaperStillID)
		if cli.GetThumbnails(ids, width) != nil {
			return
		}
		for range ids {
			select {
			case <-got:
			case <-time.After(5 * time.Second):
				return
			}
		}
	}()
}

// maybeRequestScreenPeek asks the connected computer for a still of its main screen, every few
// seconds while its page shows; its desktop picture too now and then, for when it isn't connected.
// A preview that has grown well past the last still gets a new one sooner.
func (a *App) maybeRequestScreenPeek(width int) {
	wait := thumbRefresh
	if width > a.peekWidth+a.peekWidth/10 {
		wait = time.Second
	}
	if a.conn == nil || time.Since(a.peekAt) < wait {
		return
	}
	a.peekAt, a.peekWidth = time.Now(), width
	var ids []uint32
	if d, ok := a.chosenDisplay(); ok {
		ids = append(ids, d.DisplayID)
	}
	if a.snapshot.Host.ScreenLocked {
		if a.wallpaperDue(a.snapshot.Host.HostID) {
			ids = []uint32{protocol.WallpaperStillID}
		} else {
			ids = nil
		}
	} else if a.wallpaperDue(a.snapshot.Host.HostID) {
		ids = append(ids, protocol.WallpaperStillID)
	}
	if len(ids) > 0 {
		_ = a.conn.GetThumbnails(ids, width)
	}
	go func() {
		time.Sleep(thumbRefresh + 100*time.Millisecond)
		a.runUI(func() {})
	}()
}

// peekPixels is how many pixels wide a screen's still must be to fill a w×h point preview without
// being stretched.
func (a *App) peekPixels(w, h, aspect float32) int {
	px := int(math.Ceil(float64(max(w, h*aspect)) * a.localDisplayScale()))
	return min(max(px, peekMinWidth), peekMaxWidth)
}

// restoreThumbnail decodes a minimized or parked window off the UI thread.
// A fresh reply always wins, even if it arrives during the decode.
func (a *App) restoreThumbnail(id uint32, data []byte) {
	seq := a.reconnectSeq
	go func() {
		bmp, err := ui.DecodeBitmap(data)
		if err != nil {
			return
		}
		a.runUI(func() {
			if (windowHidden.Load() && !a.viewer) || a.reconnectSeq != seq || !a.thumbSeen[id] || a.thumbs[id] != nil {
				return
			}
			if a.thumbs == nil {
				a.thumbs = map[uint32]*ui.Bitmap{}
			}
			a.thumbs[id] = bmp
		})
	}()
}

// maybeRequestThumbnails asks for stills of the open windows when they are due. It is called while the
// windows page renders, so it costs nothing on other pages.
func (a *App) maybeRequestThumbnails() {
	if a.conn == nil {
		return
	}
	var ids []uint32
	missing := false
	for _, app := range a.snapshot.Apps {
		for _, w := range app.Windows {
			if w.Minimized {
				continue
			}
			ids = append(ids, w.WindowID)
			if !a.thumbSeen[w.WindowID] {
				missing = true
			}
		}
	}
	if len(ids) == 0 || (!missing && time.Since(a.thumbAt) < thumbRefresh) {
		return
	}
	a.thumbAt = time.Now()
	a.thumbSeen = make(map[uint32]bool, len(ids))
	for _, id := range ids {
		a.thumbSeen[id] = true
		if a.thumbs[id] == nil && a.stillJPEG[id] != nil {
			a.restoreThumbnail(id, a.stillJPEG[id])
		}
	}
	_ = a.conn.GetThumbnails(ids, thumbMaxWidth)
	// Come back when the next refresh is due, even if nothing else redraws the page.
	go func() {
		time.Sleep(thumbRefresh + 100*time.Millisecond)
		a.runUI(func() {})
	}()
}

// renderWindowThumb shows a window's still in a 16:10 frame, or its app icon until the still arrives.
func (a *App) renderWindowThumb(c *ui.Context, app protocol.AppEntry, win protocol.WindowInfo, radius float32) {
	t := c.Theme()
	if bmp := a.thumbs[win.WindowID]; bmp != nil {
		ui.Image(c, bmp).FillWidth().AspectRatio(thumbAspect).Fit(ui.Cover).ObjectPosition(0.5, 0).
			Radius(radius).Clip().Label(app.Name + tr(" 窗口预览"))
		return
	}
	ui.Box(c).FillWidth().AspectRatio(thumbAspect).Radius(radius).Background(secondaryFill(t)).Center().Children(func() {
		a.renderAppIcon(c, app, 36)
	})
}

// mostlyBlack says whether a still is a screen asleep or blank: its pixels, sampled, nearly all dark.
func mostlyBlack(img image.Image) bool {
	b := img.Bounds()
	if b.Empty() {
		return true
	}
	dark, n := 0, 0
	for y := b.Min.Y; y < b.Max.Y; y += max(1, b.Dy()/24) {
		for x := b.Min.X; x < b.Max.X; x += max(1, b.Dx()/32) {
			r, g, bl, _ := img.At(x, y).RGBA()
			if (r+g+bl)/3 < 0x0C00 {
				dark++
			}
			n++
		}
	}
	return dark*100 >= n*97
}
