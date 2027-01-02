package uiapp

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"

	"anyremote/internal/protocol"
)

// MARK: - 离线记录
//
// What was last seen of each computer stays on this one, sealed (record_store.go), so its 会话, 终端
// and 窗口 pages still show it while it is away: the conversation, the text of the terminals opened
// here, its windows with their stills, and its screen. Messages written meanwhile wait and go out
// once it is back. 清除记录 in the computer's ⋯ menu, or removing the computer, deletes all of it.

const (
	recChat    = "chat"
	recTerms   = "terms"
	recWindows = "windows"
	recScreen  = "screen"
	recConn    = "conn"

	recWallpaper = "wallpaper"
)

var recordKinds = []string{recChat, recTerms, recWindows, recScreen, recConn, recWallpaper}

const (
	chatKept      = 200              // of a computer's messages
	termTextKept  = 64 << 10         // of a terminal's text, its end
	windowsKept   = 24               // of a computer's windows
	recordEvery   = 15 * time.Second // terminals and windows are written at most this often
	chatThumbSide = 480
)

// savedChat is a message on disk.
type savedChat struct {
	Kind  chatKind  `json:"kind"`
	Text  string    `json:"text,omitempty"`
	Name  string    `json:"name,omitempty"`
	Size  int64     `json:"size,omitempty"`
	Saved string    `json:"saved,omitempty"`
	Path  string    `json:"path,omitempty"` // of a file still to send
	From  string    `json:"from,omitempty"` // of one sent
	Thumb []byte    `json:"thumb,omitempty"`
	State chatState `json:"state"`
	Err   string    `json:"err,omitempty"`
	At    time.Time `json:"at"`
}

// savedTermText is what a terminal last showed.
type savedTermText struct {
	Text string    `json:"text"`
	Cwd  string    `json:"cwd,omitempty"`
	At   time.Time `json:"at"`
}

// savedWindow is one of a computer's windows as last seen.
type savedWindow struct {
	ID    uint32 `json:"id"`
	AppID string `json:"appID,omitempty"`
	App   string `json:"app"`
	Title string `json:"title,omitempty"`
	Still []byte `json:"still,omitempty"`

	bmp *ui.Bitmap
}

type savedWindows struct {
	At      time.Time     `json:"at"`
	Windows []savedWindow `json:"windows"`
}

// savedConn is how a computer was last reached.
type savedConn struct {
	Route string    `json:"route"`
	At    time.Time `json:"at"`
}

// recordState is what is read of the records so far; it lives on App.
type recordState struct {
	records     *recordStore
	chatLoaded  map[string]bool
	termTexts   map[string]map[string]savedTermText // by computer, then terminal
	lastWindows    map[string]*savedWindows
	lastScreens    map[string]*lastScreen
	lastScreenHash map[string][32]byte
	lastConns      map[string]*savedConn
	stillJPEG      map[uint32][]byte // the connected computer's stills as they came
	stillHost      string            // whose they are
	termsAt        time.Time
	windowsAt      time.Time

	wallpapers     map[string]*ui.Bitmap // by computer
	wallpaperHash  map[string][32]byte
	wallpaperAsked map[string]time.Time
	ambients       map[string]*ambient // by computer, nil while it is made
}

type lastScreen struct {
	bmp *ui.Bitmap
	at  time.Time
}

func (a *App) readRecord(host, kind string, into any) bool {
	data := a.records.get(host, kind)
	return len(data) > 0 && json.Unmarshal(data, into) == nil
}

func (a *App) writeRecord(host, kind string, v any) {
	if a.records == nil {
		return
	}
	if data, err := json.Marshal(v); err == nil {
		a.records.put(host, kind, data)
	}
}

// MARK: 会话

// loadChat brings a computer's kept messages in, before the ones of this run.
func (a *App) loadChat(host string) {
	if host == "" || a.records == nil || a.chatLoaded[host] {
		return
	}
	if a.chatLoaded == nil {
		a.chatLoaded = map[string]bool{}
	}
	a.chatLoaded[host] = true
	var saved []savedChat
	if !a.readRecord(host, recChat, &saved) {
		return
	}
	items := make([]chatItem, 0, len(saved)+len(a.chatItems))
	for _, s := range saved {
		a.chatSeq++
		it := chatItem{
			id: a.chatSeq, hostID: host, kind: s.Kind, text: s.Text, name: s.Name, size: s.Size, saved: s.Saved,
			path: s.Path, from: s.From, thumb: s.Thumb, state: s.State, err: s.Err, at: s.At,
		}
		if it.state == chatSending { // the app quit while it went out
			it.state, it.err = chatFailed, tr("上次没发完")
		}
		if img, err := jpeg.Decode(bytes.NewReader(s.Thumb)); err == nil {
			it.image = ui.NewBitmap(img)
		}
		items = append(items, it)
	}
	a.chatItems = append(items, a.chatItems...)
}

func (a *App) chatOf(host string) []chatItem {
	a.loadChat(host)
	var items []chatItem
	for _, it := range a.chatItems {
		if it.hostID == host {
			items = append(items, it)
		}
	}
	return items
}

// saveChat keeps a computer's messages, the newest ones.
func (a *App) saveChat(host string) {
	if a.records == nil || host == "" {
		return
	}
	items := a.chatOf(host)
	saved := make([]savedChat, 0, len(items))
	for _, it := range items {
		saved = append(saved, savedChat{it.kind, it.text, it.name, it.size, it.saved, it.path, it.from, it.thumb, it.state, it.err, it.at})
	}
	a.writeRecord(host, recChat, saved)
}

// sendQueued sends what was written while the computer now connected was away.
func (a *App) sendQueued() {
	host := a.chatHost()
	if a.conn == nil {
		return
	}
	for _, it := range a.chatOf(host) {
		if it.state != chatQueued {
			continue
		}
		if it.kind == chatFile {
			a.sendChatFile(it.id, it.path)
		} else {
			a.sendChatItemText(it.id, it.text)
		}
	}
}

// dropQueued takes back a message that has not gone out.
func (a *App) dropQueued(id int) {
	a.deleteChat(func(it chatItem) bool { return it.id == id && it.state == chatQueued })
}

// deleteChat takes messages off the conversation; one on its way stays.
func (a *App) deleteChat(gone func(chatItem) bool) {
	hosts := map[string]bool{}
	a.chatItems = slices.DeleteFunc(a.chatItems, func(it chatItem) bool {
		if it.state == chatSending || !gone(it) {
			return false
		}
		if it.path != "" && filepath.Dir(it.path) == a.outboxDir() { // our own copy of the clipboard
			_ = os.Remove(it.path)
		}
		hosts[it.hostID] = true
		return true
	})
	for h := range hosts {
		a.saveChat(h)
	}
}

// chatThumb is a picture small enough to keep with its message.
func chatThumb(img image.Image) []byte {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	if m := max(w, h); m > chatThumbSide {
		w, h = max(1, w*chatThumbSide/m), max(1, h*chatThumbSide/m)
	}
	small := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(small, small.Bounds(), image.White, image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(small, small.Bounds(), img, b, draw.Over, nil)
	var out bytes.Buffer
	if jpeg.Encode(&out, small, &jpeg.Options{Quality: 80}) != nil {
		return nil
	}
	return out.Bytes()
}

// MARK: 终端

func (a *App) termTextsOf(host string) map[string]savedTermText {
	if m, ok := a.termTexts[host]; ok {
		return m
	}
	m := map[string]savedTermText{}
	a.readRecord(host, recTerms, &m)
	if a.termTexts == nil {
		a.termTexts = map[string]map[string]savedTermText{}
	}
	a.termTexts[host] = m
	return m
}

// keepTermText keeps what the open terminal shows; now, or at most every recordEvery.
func (a *App) keepTermText(now bool) {
	host := a.snapshot.Host.HostID
	if a.records == nil || host == "" || a.activeTermID == "" || !now && time.Since(a.termsAt) < recordEvery {
		return
	}
	text := a.termFallbackLog
	if a.termWidget != nil {
		text = a.termWidget.Text()
	}
	text = termTail(text)
	if text == "" {
		return
	}
	a.termsAt = time.Now()
	m := a.termTextsOf(host)
	prev, had := m[a.activeTermID]
	cwd := prev.Cwd
	if s, ok := a.activeTermSession(); ok {
		cwd = s.Cwd
	}
	if had && prev.Text == text && prev.Cwd == cwd {
		return
	}
	m[a.activeTermID] = savedTermText{Text: text, Cwd: cwd, At: time.Now()}
	a.writeRecord(host, recTerms, m)
}

// termTail is the end of a terminal's text, from the start of a line.
func termTail(s string) string {
	s = strings.TrimRight(s, " \r\n\t")
	if len(s) <= termTextKept {
		return s
	}
	s = s[len(s)-termTextKept:]
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}
	for len(s) > 0 && !utf8.RuneStart(s[0]) {
		s = s[1:]
	}
	return s
}

// forgetEndedTerms drops the text of terminals the computer no longer runs.
func (a *App) forgetEndedTerms(s protocol.StateSnapshot) {
	host := s.Host.HostID
	if a.records == nil || host == "" {
		return
	}
	m := a.termTextsOf(host)
	n := len(m)
	for id := range m {
		if !slices.ContainsFunc(s.Sessions, func(t protocol.TermSessionInfo) bool { return t.SessionID == id && t.Running }) {
			delete(m, id)
		}
	}
	switch {
	case len(m) == n:
	case len(m) == 0:
		a.records.put(host, recTerms, nil)
	default:
		a.writeRecord(host, recTerms, m)
	}
}

func (a *App) forgetTermText(host, id string) {
	m := a.termTextsOf(host)
	if _, ok := m[id]; ok {
		delete(m, id)
		a.writeRecord(host, recTerms, m)
	}
}

// MARK: 窗口、画面

// keepWindows keeps the connected computer's windows on the 窗口 page, with the stills that came.
func (a *App) keepWindows(now bool) {
	host := a.snapshot.Host.HostID
	if a.records == nil || host == "" || !now && time.Since(a.windowsAt) < recordEvery {
		return
	}
	a.windowsAt = time.Now()
	last := a.windowsOf(host)
	stills := map[uint32][]byte{}
	if last != nil {
		for _, w := range last.Windows {
			stills[w.ID] = w.Still
		}
	}
	kept := &savedWindows{At: time.Now()}
	for _, it := range homeWindows(homeComputer{main: true, snap: a.snapshot}, "", a.onHome) {
		if len(kept.Windows) == windowsKept {
			break
		}
		w := savedWindow{ID: it.win.WindowID, AppID: it.app.ID, App: it.app.Name, Title: cleanWindowTitle(it.win.Title), Still: stills[it.win.WindowID]}
		if a.stillHost == host && a.stillJPEG[w.ID] != nil {
			w.Still = a.stillJPEG[w.ID]
		}
		kept.Windows = append(kept.Windows, w)
	}
	if len(kept.Windows) == 0 && last == nil {
		return
	}
	if last != nil && sameSavedWindows(last.Windows, kept.Windows) {
		return
	}
	a.lastWindows[host] = kept
	a.writeRecord(host, recWindows, kept)
}

func sameSavedWindows(a, b []savedWindow) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].AppID != b[i].AppID || a[i].App != b[i].App ||
			a[i].Title != b[i].Title || !bytes.Equal(a[i].Still, b[i].Still) {
			return false
		}
	}
	return true
}

// windowsOf is a computer's windows as last seen, nil when none were.
func (a *App) windowsOf(host string) *savedWindows {
	if w, ok := a.lastWindows[host]; ok {
		return w
	}
	if a.lastWindows == nil {
		a.lastWindows = map[string]*savedWindows{}
	}
	w := &savedWindows{}
	if !a.readRecord(host, recWindows, w) {
		w = nil
	}
	a.lastWindows[host] = w
	return w
}

// still is the window's picture, decoded once.
func (w *savedWindow) still() *ui.Bitmap {
	if w.bmp == nil && len(w.Still) > 0 {
		img, err := jpeg.Decode(bytes.NewReader(w.Still))
		if err != nil {
			w.Still = nil
			return nil
		}
		w.bmp = ui.NewBitmap(img)
	}
	return w.bmp
}

// noteStill keeps a still that came from the connected computer: of a window, or of its screen.
func (a *App) noteStill(id uint32, data []byte, bmp *ui.Bitmap, screen bool) {
	host := a.snapshot.Host.HostID
	if a.records == nil || host == "" {
		return
	}
	if screen {
		if a.lastScreens == nil {
			a.lastScreens = map[string]*lastScreen{}
		}
		a.lastScreens[host] = &lastScreen{bmp, time.Now()}
		sum := sha256.Sum256(data)
		if prev, ok := a.lastScreenHash[host]; ok && prev == sum {
			return
		}
		if a.lastScreenHash == nil {
			a.lastScreenHash = map[string][32]byte{}
		}
		a.lastScreenHash[host] = sum
		a.writeRecord(host, recScreen, savedScreen{time.Now(), data})
		return
	}
	if a.stillHost != host || a.stillJPEG == nil {
		a.stillHost, a.stillJPEG = host, map[uint32][]byte{}
	}
	a.stillJPEG[id] = data
}

type savedScreen struct {
	At   time.Time `json:"at"`
	JPEG []byte    `json:"jpeg"`
}

// screenOf is a computer's screen as last seen, nil when it wasn't.
func (a *App) screenOf(host string) *lastScreen {
	if s, ok := a.lastScreens[host]; ok {
		return s
	}
	if a.lastScreens == nil {
		a.lastScreens = map[string]*lastScreen{}
	}
	var out *lastScreen
	var saved savedScreen
	if a.readRecord(host, recScreen, &saved) {
		if len(saved.JPEG) > 0 {
			if a.lastScreenHash == nil {
				a.lastScreenHash = map[string][32]byte{}
			}
			a.lastScreenHash[host] = sha256.Sum256(saved.JPEG)
		}
		if img, err := jpeg.Decode(bytes.NewReader(saved.JPEG)); err == nil {
			out = &lastScreen{ui.NewBitmap(img), saved.At}
		}
	}
	a.lastScreens[host] = out
	return out
}

// MARK: 连接

func (a *App) connOf(host string) *savedConn {
	if s, ok := a.lastConns[host]; ok {
		return s
	}
	if a.lastConns == nil {
		a.lastConns = map[string]*savedConn{}
	}
	s := &savedConn{}
	if !a.readRecord(host, recConn, s) {
		s = nil
	}
	a.lastConns[host] = s
	return s
}

// keepRecords is called with each snapshot of the connected computer.
func (a *App) keepRecords() {
	a.keepTermText(false)
	a.keepWindows(false)
}

// keepRecordsNow is called before the connection goes: what is on screen is the last there is.
func (a *App) keepRecordsNow() {
	host := a.snapshot.Host.HostID
	if a.records == nil || a.conn == nil || host == "" {
		return
	}
	a.keepTermText(true)
	a.keepWindows(true)
	conn := &savedConn{Route: a.connectedRoute(), At: time.Now()}
	a.connOf(host)
	a.lastConns[host] = conn
	a.writeRecord(host, recConn, conn)
}

// hasRecords is whether anything is kept of a computer.
func (a *App) hasRecords(host string) bool {
	return a.records != nil && (len(a.chatOf(host)) > 0 || len(a.termTextsOf(host)) > 0 || len(a.settings.LastTerminals[host]) > 0 ||
		a.windowsOf(host) != nil || a.screenOf(host) != nil)
}

// clearRecords deletes everything kept of a computer.
func (a *App) clearRecords(host string) {
	if host == "" {
		return
	}
	a.chatItems = slices.DeleteFunc(a.chatItems, func(it chatItem) bool { return it.hostID == host })
	if host == a.chatHost() {
		a.chatUnread = 0
	}
	delete(a.chatPasted, host)
	delete(a.phoneNews, host)
	delete(a.termTexts, host)
	delete(a.lastWindows, host)
	delete(a.lastScreens, host)
	delete(a.lastScreenHash, host)
	delete(a.wallpapers, host)
	delete(a.wallpaperHash, host)
	delete(a.ambients, host)
	delete(a.wallpaperAsked, host)
	delete(a.lastConns, host)
	if a.stillHost == host {
		a.stillJPEG = nil
	}
	if a.records != nil {
		for _, kind := range recordKinds {
			a.records.put(host, kind, nil)
		}
	}
	if _, ok := a.settings.LastTerminals[host]; ok {
		delete(a.settings.LastTerminals, host)
		a.saveSettings()
	}
}

func fileThere(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
