package platform

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 跟随手机 turns the whole display: a wide one stands upright for an upright phone, with everything on
// it large enough to read there. Windows can do that to any display it drives itself, without a
// driver or an administrator. The turn isn't written down (a restart alone undoes it), the scale is:
// a note on disk has the next start put it back when this one never got to.

var (
	pChangeDisplaySettingsExW    = user32.NewProc("ChangeDisplaySettingsExW")
	pGetDisplayConfigBufferSizes = user32.NewProc("GetDisplayConfigBufferSizes")
	pQueryDisplayConfig          = user32.NewProc("QueryDisplayConfig")
	pDisplayConfigGetDeviceInfo  = user32.NewProc("DisplayConfigGetDeviceInfo")
	pDisplayConfigSetDeviceInfo  = user32.NewProc("DisplayConfigSetDeviceInfo")
	pGetLastInputInfo            = user32.NewProc("GetLastInputInfo")
	pSendMessageTimeoutW         = user32.NewProc("SendMessageTimeoutW")
)

// Places in a DEVMODEW, in 32-bit words.
const (
	modeSize   = 17
	modeFields = 18
	modeTurn   = 21
	modeWidth  = 43
	modeHeight = 44

	fieldTurn   = 0x80
	fieldWidth  = 0x80000
	fieldHeight = 0x100000
	fieldRate   = 0x400000
)

func currentMode(dev string) (m winDevMode, ok bool) {
	name, err := windows.UTF16PtrFromString(`\\.\` + dev)
	if err != nil {
		return m, false
	}
	m[modeSize] = uint32(unsafe.Sizeof(m))
	r, _, _ := pEnumDisplaySettingsW.Call(uintptr(unsafe.Pointer(name)), uintptr(uint32(0xffffffff)), uintptr(unsafe.Pointer(&m)))
	return m, r != 0
}

// turnDisplay stands a display on its side, or back up.
func turnDisplay(dev string) error {
	m, ok := currentMode(dev)
	if !ok {
		return fmt.Errorf("no mode of %s", dev)
	}
	name, err := windows.UTF16PtrFromString(`\\.\` + dev)
	if err != nil {
		return err
	}
	// A display standing by its owner's own choice lies down the other way round.
	if m[modeTurn]&1 == 0 {
		m[modeTurn]++
	} else {
		m[modeTurn]--
	}
	m[modeWidth], m[modeHeight] = m[modeHeight], m[modeWidth]
	const test = 2
	for _, fields := range []uint32{fieldTurn | fieldWidth | fieldHeight | fieldRate, fieldTurn | fieldWidth | fieldHeight} {
		m[modeFields] = fields
		r := uintptr(0)
		for _, flags := range []uintptr{test, 0} {
			if r, _, _ = pChangeDisplaySettingsExW.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&m)), 0, flags, 0); r != 0 {
				break
			}
		}
		if r == 0 {
			return nil
		}
		err = fmt.Errorf("Windows doesn't turn %s: %d", dev, int32(r))
	}
	return err
}

// displaysAsSet gives all displays the modes and places written down for them.
func displaysAsSet() { pChangeDisplaySettingsExW.Call(0, 0, 0, 0, 0) }

// The scales Windows offers, in percent. A display's is told as steps from the one Windows recommends.
var winScales = [...]int{100, 125, 150, 175, 200, 225, 250, 300, 350, 400, 450, 500}

type configHeader struct {
	kind    int32
	size    uint32
	adapter [2]uint32
	id      uint32
}

type scaleInfo struct {
	configHeader
	min, now, max int32
}

// scaleOf is how a display is scaled. Windows has no documented call for it; its own settings use this.
func scaleOf(dev string) (s scaleInfo, ok bool) {
	if pGetDisplayConfigBufferSizes.Find() != nil {
		return s, false
	}
	const active, sourceName, getScale = 2, 1, -3
	var paths, modes uint32
	if r, _, _ := pGetDisplayConfigBufferSizes.Call(active, uintptr(unsafe.Pointer(&paths)), uintptr(unsafe.Pointer(&modes))); r != 0 || paths == 0 {
		return s, false
	}
	path, mode := make([][18]uint32, paths), make([][8]uint64, modes+1)
	if r, _, _ := pQueryDisplayConfig.Call(active, uintptr(unsafe.Pointer(&paths)), uintptr(unsafe.Pointer(&path[0])),
		uintptr(unsafe.Pointer(&modes)), uintptr(unsafe.Pointer(&mode[0])), 0); r != 0 {
		return s, false
	}
	for _, p := range path[:paths] {
		var n struct {
			configHeader
			name [32]uint16
		}
		n.configHeader = configHeader{sourceName, uint32(unsafe.Sizeof(n)), [2]uint32{p[0], p[1]}, p[2]}
		if r, _, _ := pDisplayConfigGetDeviceInfo.Call(uintptr(unsafe.Pointer(&n))); r != 0 || windows.UTF16ToString(n.name[:]) != `\\.\`+dev {
			continue
		}
		s.configHeader = configHeader{getScale, uint32(unsafe.Sizeof(s)), n.adapter, n.id}
		r, _, _ := pDisplayConfigGetDeviceInfo.Call(uintptr(unsafe.Pointer(&s)))
		return s, r == 0 && s.min <= 0 && s.max >= 0
	}
	return s, false
}

// set scales the display by steps from what Windows recommends.
func (s scaleInfo) set(steps int32) bool {
	const setScale = -4
	to := struct {
		configHeader
		steps int32
	}{s.configHeader, max(s.min, min(steps, s.max))}
	to.kind, to.size = setScale, uint32(unsafe.Sizeof(to))
	r, _, _ := pDisplayConfigSetDeviceInfo.Call(uintptr(unsafe.Pointer(&to)))
	return r == 0
}

// readableScale is the scale that makes a display short pixels across about as many points across as a
// phone's screen on a Mac is.
func readableScale(short, points int) (at int) {
	want := short * 100 / max(1, points)
	for i, v := range winScales {
		if v <= want {
			at = i
		}
	}
	return at
}

type savedWinPlacement struct {
	HWND    uint64 `json:"hwnd"`
	PID     uint32 `json:"pid"`
	Flags   uint32 `json:"flags"`
	ShowCmd uint32 `json:"showCmd"`
	MinX    int32  `json:"minX"`
	MinY    int32  `json:"minY"`
	MaxX    int32  `json:"maxX"`
	MaxY    int32  `json:"maxY"`
	Left    int32  `json:"left"`
	Top     int32  `json:"top"`
	Right   int32  `json:"right"`
	Bottom  int32  `json:"bottom"`
}

func (s savedWinPlacement) placement() winPlacement {
	return winPlacement{
		Length:  uint32(unsafe.Sizeof(winPlacement{})),
		Flags:   s.Flags,
		ShowCmd: s.ShowCmd,
		Min:     [2]int32{s.MinX, s.MinY},
		Max:     [2]int32{s.MaxX, s.MaxY},
		Normal:  winRect{Left: s.Left, Top: s.Top, Right: s.Right, Bottom: s.Bottom},
	}
}

func encodeWinPlacement(hwnd uintptr, pid uint32, wp winPlacement) savedWinPlacement {
	return savedWinPlacement{
		HWND:    uint64(hwnd),
		PID:     pid,
		Flags:   wp.Flags,
		ShowCmd: wp.ShowCmd,
		MinX:    wp.Min[0],
		MinY:    wp.Min[1],
		MaxX:    wp.Max[0],
		MaxY:    wp.Max[1],
		Left:    wp.Normal.Left,
		Top:     wp.Normal.Top,
		Right:   wp.Normal.Right,
		Bottom:  wp.Normal.Bottom,
	}
}

// turnedScreen is a display shown to a phone as a whole, and what it was before.
type turnedScreen struct {
	Dev         string              `json:"display"`
	Turned      bool                `json:"turned"`
	HasOrigTurn bool                `json:"hasOrigTurn,omitempty"`
	OrigTurn    uint32              `json:"origTurn,omitempty"`
	Scaled      bool                `json:"scaled"`
	Steps       int32               `json:"steps"` // its scale before
	Virtual     bool                `json:"virtual,omitempty"`
	Windows     []savedWinPlacement `json:"windows,omitempty"`
	PID         int                 `json:"pid"`
}

func turnedNote() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "anyremote", "phone_screen.json")
}

func (t *turnedScreen) note() {
	if p := turnedNote(); p != "" {
		t.PID = os.Getpid()
		b, _ := json.Marshal(t)
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		tmp := p + ".tmp"
		if err := os.WriteFile(tmp, b, 0o600); err != nil {
			log.Printf("Windows 图形: 记不下屏幕原来的样子：%v", err)
			return
		}
		if err := os.Rename(tmp, p); err != nil {
			_ = os.Remove(tmp)
			log.Printf("Windows 图形: 记不下屏幕原来的样子：%v", err)
		}
	}
}

// shape has the display upright or lying, about so many points across its short side.
func (t *turnedScreen) shape(display fitRect, upright bool, points int) error {
	if !t.HasOrigTurn {
		if m, ok := currentMode(t.Dev); ok {
			t.HasOrigTurn, t.OrigTurn = true, m[modeTurn]
		}
	}
	if s, ok := scaleOf(t.Dev); ok && !t.Scaled {
		t.Scaled, t.Steps = true, s.now
	}
	t.note() // before: it may be the last thing done
	turnedNow := false
	if (display.h > display.w) != upright {
		was := t.Turned
		t.Turned = !was
		t.note()
		if err := turnDisplay(t.Dev); err != nil {
			t.Turned = was
			return err
		}
		turnedNow = true
	}
	if turnedNow {
		time.Sleep(250 * time.Millisecond)
	}
	s, ok := scaleOf(t.Dev)
	if !ok {
		return nil
	}
	if to := int32(readableScale(min(display.w, display.h), points)) + s.min; to != s.now && !s.set(to) {
		log.Printf("Windows 图形: %s 的缩放改不了", t.Dev)
	}
	return nil
}

// waitTurnSettled waits for a display orientation change to take effect before querying or setting
// DPI scaling, avoiding races where Windows drops or overwrites DisplayConfig scale updates mid-modeset.
func waitTurnSettled(dev string, wantTurn uint32, hasWant bool, timeout time.Duration) {
	if !hasWant {
		time.Sleep(350 * time.Millisecond)
		return
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if m, ok := currentMode(dev); ok && m[modeTurn] == wantTurn {
			time.Sleep(150 * time.Millisecond)
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// restoreScale retries setting the display's DPI scale until DisplayConfig confirms it stuck.
func restoreScale(dev string, wantSteps int32) (changed, ok bool) {
	const (
		attempts = 8
		interval = 250 * time.Millisecond
	)
	for i := range attempts {
		s, got := scaleOf(dev)
		if got {
			if s.now == wantSteps {
				return changed, true
			}
			if s.set(wantSteps) {
				changed = true
			}
		}
		if i+1 < attempts {
			time.Sleep(interval)
		}
	}
	if s, got := scaleOf(dev); got && s.now == wantSteps {
		return changed, true
	}
	log.Printf("Windows 图形: %s 的缩放未能确认还原到 %d", dev, wantSteps)
	return changed, false
}

// notifyDisplaySettingsChanged broadcasts WM_SETTINGCHANGE so Explorer desktop icons and
// wallpaper utilities refresh their metrics after DPI scaling is restored.
func notifyDisplaySettingsChanged() {
	if pSendMessageTimeoutW.Find() != nil {
		return
	}
	const (
		hwndBroadcast   = 0xffff
		wmSettingChange = 0x001A
		smtoAbortIfHung = 0x0002
	)
	var res uintptr
	pSendMessageTimeoutW.Call(hwndBroadcast, wmSettingChange, 0, 0, smtoAbortIfHung, 500, uintptr(unsafe.Pointer(&res)))
}

// undo has the display as it was and reports whether all settings were confirmed restored.
func (t *turnedScreen) undo() bool {
	if t.Virtual {
		_ = DisableVirtualDisplay()
	}
	if t.Turned {
		displaysAsSet()
		waitTurnSettled(t.Dev, t.OrigTurn, t.HasOrigTurn, 1500*time.Millisecond)
	}
	scaleOK := true
	if t.Scaled {
		var changed bool
		changed, scaleOK = restoreScale(t.Dev, t.Steps)
		if changed {
			notifyDisplaySettingsChanged()
		}
	}
	if len(t.Windows) > 0 {
		if t.Turned || t.Virtual {
			time.Sleep(settleTurn)
		}
		n := restoreSavedPlacements(t.Windows)
		if n > 0 {
			log.Printf("Windows 图形: 已把上次未还原的 %d 个窗口放回原处", n)
		}
	}
	if scaleOK {
		if p := turnedNote(); p != "" {
			_ = os.Remove(p)
		}
	}
	return scaleOK
}

func restoreSavedPlacements(entries []savedWinPlacement) int {
	n := 0
	for _, e := range entries {
		h := uintptr(e.HWND)
		if h == 0 {
			continue
		}
		if ok, _, _ := pIsWindow.Call(h); ok == 0 {
			continue
		}
		if e.PID > 0 {
			var pid uint32
			pGetWindowThreadProcessId.Call(h, uintptr(unsafe.Pointer(&pid)))
			if pid != e.PID {
				continue
			}
		}
		const async, restoreToMax, hide, normal, maximized, noActivate, minNoActive = 4, 2, 0, 1, 3, 4, 7
		to := e.placement()
		to.Flags |= async
		if v, _, _ := pIsWindowVisible.Call(h); v == 0 {
			to.ShowCmd = hide
		} else if v, _, _ := pIsIconic.Call(h); v != 0 {
			if to.ShowCmd == maximized {
				to.Flags |= restoreToMax
			}
			to.ShowCmd = minNoActive
		} else if to.ShowCmd == normal {
			to.ShowCmd = noActivate
		}
		if setPlacement(h, &to) {
			n++
		}
	}
	return n
}

// undoLeftTurn puts back a display that an SnowRemote which ended all at once left turned.
func undoLeftTurn() {
	b, err := os.ReadFile(turnedNote())
	if err != nil {
		return
	}
	var t turnedScreen
	if json.Unmarshal(b, &t) != nil || winFit.holds() || appNameOf(processPath(uint32(t.PID))) == appNameOf(processPath(windows.GetCurrentProcessId())) && t.PID != os.Getpid() {
		return // that one still runs
	}
	log.Printf("Windows 图形: 上次没来得及还原屏幕，现在还原")
	t.undo()
}

// lastInput is when the mouse or the keyboard were last used, in Windows' milliseconds.
func lastInput() uint32 {
	i := [2]uint32{8, 0}
	pGetLastInputInfo.Call(uintptr(unsafe.Pointer(&i)))
	return i[1]
}

// settleTurn is how long windows take to follow a display that changed.
const settleTurn = 700 * time.Millisecond
