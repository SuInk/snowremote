//go:build linux && !android

package platform

// The Linux host's screen: X11, spoken in pure Go (github.com/jezek/xgb), so the host still builds
// with CGO_ENABLED=0. Windows come from EWMH (_NET_CLIENT_LIST), pictures from MIT-SHM (else
// GetImage) as JPEG, input from XTEST, the clipboard from CLIPBOARD. Try native Wayland capture
// first on mixed desktops since XWayland cannot see native windows.

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/screensaver"
	"github.com/jezek/xgb/shm"
	"github.com/jezek/xgb/xfixes"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"

	"anyremote/internal/protocol"
)

// x11DisplayID is the whole X screen as a display (protocol.DisplayInfo.DisplayID).
const x11DisplayID = protocol.DisplayStreamFlag | 1

type linuxProvider struct {
	desktopMic
	display string
	reason  string // set when there is no X11 to use at all (Wayland, or no $DISPLAY)
	wl      *waylandSession

	mu       sync.Mutex
	x        *x11Session
	lastDial time.Time
	dialErr  error

	inputMu                    sync.Mutex
	scrollCarryX, scrollCarryY float64

	sleepMu  sync.Mutex
	sleepCmd *exec.Cmd

	pointer pointerCache

	lockMu     sync.Mutex
	lockCached ScreenLockStatus
	lockAt     time.Time

	privacy linuxPrivacy
	fit     linuxDisplayFit
}

// RunHelper returns at once: there are no helpers here.
func RunHelper(args []string) {}

// SettleDisplays restores any temporary X11 display mode before the process exits.
func SettleDisplays() {
	if p := activeLinuxProvider.Load(); p != nil {
		p.restoreDisplayFit()
	}
}

func NewProvider() (Provider, error) {
	// xgb tells stderr about every connection without a ~/.Xauthority (normal with Xvfb); the host
	// reports what matters itself.
	xgb.Logger = log.New(io.Discard, "", 0)
	p := &linuxProvider{display: os.Getenv("DISPLAY")}
	wayland := os.Getenv("WAYLAND_DISPLAY")
	p.reason = x11NoGUIReason(p.display, wayland)
	if wl := probeWaylandSession(wayland); wl != nil {
		p.wl = wl
		p.reason = ""
		log.Printf("Linux 图形: 已启用原生 Wayland 模式（%s，截图=%s，键鼠=%v）", wayland, wl.captureTool, wl.hasInput())
		return p, nil
	}
	if p.reason != "" {
		log.Printf("Linux 图形: %s", p.reason)
		return p, nil
	}
	if wayland != "" {
		log.Printf("Linux 图形: 这是 Wayland 会话里的 XWayland（DISPLAY=%s），只看得到、操作得了 X11 程序的窗口；Wayland 程序和整屏画面暂不支持", p.display)
	}
	if x, err := p.session(); err != nil {
		log.Printf("Linux 图形: %v（之后会自动重试）", err)
	} else {
		log.Printf("Linux 图形: 已连上 X11 显示 %s（%d×%d，XShm=%v，XTest=%v，XFixes=%v）",
			p.display, x.width, x.height, x.hasShm, x.hasXTest, x.hasXFixes)
		p.undoLeftDisplayFit()
	}
	activeLinuxProvider.Store(p)
	return p, nil
}

// session is the live X connection, made (again) when there is none: the host may start before
// the X server, and outlive one.
func (p *linuxProvider) session() (*x11Session, error) {
	if p.wl != nil {
		return nil, errors.New("Wayland 整屏模式不支持 X11 窗口操作")
	}
	if p.reason != "" {
		return nil, errors.New(p.reason)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.x != nil && !p.x.dead.Load() {
		return p.x, nil
	}
	if p.x != nil {
		p.x.close()
		p.x = nil
		log.Printf("Linux 图形: 和 X11 显示 %s 的连接断了，重新连接", p.display)
	}
	if p.dialErr != nil && time.Since(p.lastDial) < 3*time.Second {
		return nil, p.dialErr
	}
	p.lastDial = time.Now()
	x, err := openX11(p.display)
	for try := 0; err != nil && try < 4; try++ {
		// An X server whose last client just left resets itself (Xvfb without -noreset): it takes
		// connections again a moment later.
		time.Sleep(250 * time.Millisecond)
		x, err = openX11(p.display)
	}
	if err != nil {
		p.dialErr = fmt.Errorf("连不上 X11 显示 %s：%v（检查 DISPLAY 和 XAUTHORITY）", p.display, err)
		return nil, p.dialErr
	}
	p.dialErr = nil
	p.x = x
	return x, nil
}

func (p *linuxProvider) Permissions() PermissionStatus {
	if p.wl != nil {
		return PermissionStatus{HasGUI: true, ScreenRecording: true, Accessibility: p.wl.hasInput()}
	}
	x, err := p.session()
	if err != nil {
		return PermissionStatus{}
	}
	return PermissionStatus{HasGUI: true, ScreenRecording: true, Accessibility: x.hasXTest}
}

func (p *linuxProvider) RequestPermissions() {}

func (p *linuxProvider) LockStatus() ScreenLockStatus { return p.detectLockStatus() }

func (p *linuxProvider) UnlockScreen(password string, verifyOnly bool) (bool, error) {
	return false, errors.New("Linux 主机暂不支持远程解锁屏幕")
}

func (p *linuxProvider) SetPreventSleep(enable bool) error { return p.setInhibitSleep(enable) }

func (p *linuxProvider) Close() error {
	p.inputMu.Lock()
	if p.wl != nil {
		if active := p.wl.active.Load(); active != nil {
			active.cancel()
		}
	}
	if p.wl != nil && p.wl.pointer != nil {
		p.wl.pointer.Close()
	}
	p.inputMu.Unlock()
	p.SetPrivacyCurtain(false)
	p.restoreDisplayFit()
	activeLinuxProvider.CompareAndSwap(p, nil)
	p.CloseMicrophone()
	_ = p.setInhibitSleep(false)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.x != nil {
		p.x.close()
		p.x = nil
	}
	return nil
}

func (p *linuxProvider) ListWindows() ([]protocol.WindowInfo, error) {
	if p.wl != nil {
		return nil, nil
	}
	x, err := p.session()
	if err != nil {
		return nil, nil // a host with no screen has no windows; the terminal still works
	}
	return x.listWindows()
}

func (p *linuxProvider) ListDisplays() ([]protocol.DisplayInfo, error) {
	if p.wl != nil {
		return p.wl.listDisplays(), nil
	}
	x, err := p.session()
	if err != nil {
		return nil, nil
	}
	if x.xwayland {
		return nil, nil
	}
	return x.listDisplays(p.display), nil
}

func (p *linuxProvider) FocusWindow(windowID uint32) error {
	if p.wl != nil && windowID == waylandDisplayID {
		return nil
	}
	x, err := p.session()
	if err != nil {
		return err
	}
	if protocol.IsDisplayStream(windowID) {
		return nil
	}
	return x.focus(xproto.Window(windowID))
}

// CloseWindow: see WindowCloser. The window manager closes it, as from its title bar.
func (p *linuxProvider) CloseWindow(windowID uint32) error {
	x, err := p.session()
	if err != nil {
		return err
	}
	if !x.supported("_NET_CLOSE_WINDOW") {
		return errors.New("这台电脑的窗口管理器不支持关闭窗口")
	}
	return x.clientMessage(xproto.Window(windowID), "_NET_CLOSE_WINDOW", [5]uint32{0, 2})
}

func (p *linuxProvider) ResizeWindow(windowID uint32, width, height float64) error {
	x, err := p.session()
	if err != nil {
		return err
	}
	if protocol.IsDisplayStream(windowID) {
		return errors.New("整块屏幕不能改大小")
	}
	if width < 1 || height < 1 {
		return fmt.Errorf("窗口大小不对：%v×%v", width, height)
	}
	return x.resize(xproto.Window(windowID), int(width+0.5), int(height+0.5))
}

// MoveWindow puts an X11 window's top-left corner at (x, y) in root screen pixels.
func (p *linuxProvider) MoveWindow(windowID uint32, xPos, yPos float64) error {
	x, err := p.session()
	if err != nil {
		return err
	}
	if protocol.IsDisplayStream(windowID) {
		return errors.New("整块屏幕不能移动")
	}
	return x.move(xproto.Window(windowID), int(xPos+0.5), int(yPos+0.5))
}

// x11Session is one connection to the X server, with what the host learned about it.
type x11Session struct {
	c      *xgb.Conn
	root   xproto.Window
	width  int
	height int
	lay    pixelLayout

	hasShm, hasXTest, hasXFixes, hasRandR bool
	hasScreenSaver                        bool
	xwayland                              bool

	atomMu sync.Mutex
	atoms  map[string]xproto.Atom

	dead atomic.Bool

	keyMu       sync.Mutex
	keymapDirty atomic.Bool
	minKC       xproto.Keycode
	maxKC       xproto.Keycode
	perKC       int
	keysyms     []uint32

	clip *x11Clipboard
}

func openX11(display string) (*x11Session, error) {
	c, err := xgb.NewConnDisplay(display)
	if err != nil {
		return nil, err
	}
	setup := xproto.Setup(c)
	scr := setup.DefaultScreen(c)
	bpp := 0
	for _, f := range setup.PixmapFormats {
		if f.Depth == scr.RootDepth {
			bpp = int(f.BitsPerPixel)
		}
	}
	if bpp != 32 {
		c.Close()
		return nil, fmt.Errorf("只支持 24/32 位色深的屏幕（这台是 %d 位，每像素 %d 位）", scr.RootDepth, bpp)
	}
	lay := pixelLayout{2, 1, 0}
	for _, d := range scr.AllowedDepths {
		for _, v := range d.Visuals {
			if v.VisualId == scr.RootVisual {
				lay = pixelLayoutFromMasks(v.RedMask, v.GreenMask, v.BlueMask)
			}
		}
	}
	if setup.ImageByteOrder != xproto.ImageOrderLSBFirst {
		lay = pixelLayout{3 - lay.r, 3 - lay.g, 3 - lay.b}
	}
	s := &x11Session{
		c:      c,
		root:   scr.Root,
		width:  int(scr.WidthInPixels),
		height: int(scr.HeightInPixels),
		lay:    lay,
		atoms:  map[string]xproto.Atom{},
		minKC:  setup.MinKeycode,
		maxKC:  setup.MaxKeycode,
	}
	// A rootless XWayland root can have real monitor dimensions but blank pixels.
	if ext, err := xproto.QueryExtension(c, 8, "XWAYLAND").Reply(); err == nil && ext != nil {
		s.xwayland = ext.Present
	}
	if xtest.Init(c) == nil {
		s.hasXTest = true
	}
	if shm.Init(c) == nil {
		if _, err := shm.QueryVersion(c).Reply(); err == nil {
			s.hasShm = true
		}
	}
	if xfixes.Init(c) == nil {
		if _, err := xfixes.QueryVersion(c, 5, 0).Reply(); err == nil {
			s.hasXFixes = true
		}
	}
	s.hasScreenSaver = screensaver.Init(c) == nil
	s.initRandR()
	s.keymapDirty.Store(true)
	go s.drainEvents()
	if cl, err := openX11Clipboard(display, &s.dead); err != nil {
		log.Printf("Linux 图形: 剪贴板不可用：%v", err)
	} else {
		s.clip = cl
	}
	return s, nil
}

// drainEvents reads what the server sends unasked (xgb stops reading replies when no one takes its
// events): a changed keyboard map is noted, a closed connection marks the session dead.
func (s *x11Session) drainEvents() {
	for {
		ev, xerr := s.c.WaitForEvent()
		if ev == nil && xerr == nil {
			s.dead.Store(true)
			return
		}
		if _, ok := ev.(xproto.MappingNotifyEvent); ok {
			s.keymapDirty.Store(true)
		}
	}
}

func (s *x11Session) close() {
	if s.clip != nil {
		s.clip.close()
	}
	s.c.Close()
}

func (s *x11Session) atom(name string) xproto.Atom {
	s.atomMu.Lock()
	defer s.atomMu.Unlock()
	if a, ok := s.atoms[name]; ok {
		return a
	}
	r, err := xproto.InternAtom(s.c, false, uint16(len(name)), name).Reply()
	if err != nil {
		return 0
	}
	s.atoms[name] = r.Atom
	return r.Atom
}

func (s *x11Session) prop(w xproto.Window, name string) *xproto.GetPropertyReply {
	a := s.atom(name)
	if a == 0 {
		return nil
	}
	r, err := xproto.GetProperty(s.c, false, w, a, xproto.GetPropertyTypeAny, 0, 1<<16).Reply()
	if err != nil || r.Format == 0 {
		return nil
	}
	return r
}

func (s *x11Session) prop32(w xproto.Window, name string) []uint32 {
	r := s.prop(w, name)
	if r == nil || r.Format != 32 {
		return nil
	}
	out := make([]uint32, r.ValueLen)
	for i := range out {
		out[i] = xgb.Get32(r.Value[i*4:])
	}
	return out
}

func (s *x11Session) propString(w xproto.Window, name string) string {
	r := s.prop(w, name)
	if r == nil || r.Format != 8 {
		return ""
	}
	return strings.TrimRight(string(r.Value), "\x00")
}

// supported says whether the window manager handles an EWMH request (_NET_SUPPORTED).
func (s *x11Session) supported(name string) bool {
	a := s.atom(name)
	for _, v := range s.prop32(s.root, "_NET_SUPPORTED") {
		if xproto.Atom(v) == a {
			return true
		}
	}
	return false
}

func (s *x11Session) activeWindow() xproto.Window {
	if v := s.prop32(s.root, "_NET_ACTIVE_WINDOW"); len(v) > 0 {
		return xproto.Window(v[0])
	}
	return 0
}

// clientWindows are the app windows: EWMH's list, or, with no window manager that keeps one, the
// root's mapped children.
func (s *x11Session) clientWindows() []xproto.Window {
	if v := s.prop32(s.root, "_NET_CLIENT_LIST"); v != nil {
		out := make([]xproto.Window, len(v))
		for i, w := range v {
			out[i] = xproto.Window(w)
		}
		return out
	}
	tree, err := xproto.QueryTree(s.c, s.root).Reply()
	if err != nil {
		return nil
	}
	var out []xproto.Window
	for _, w := range tree.Children {
		a, err := xproto.GetWindowAttributes(s.c, w).Reply()
		if err != nil || a.OverrideRedirect || a.MapState != xproto.MapStateViewable || a.Class != xproto.WindowClassInputOutput {
			continue
		}
		out = append(out, w)
	}
	return out
}

// windowRect is a window's inside in root coordinates.
func (s *x11Session) windowRect(w xproto.Window) (x, y, width, height int, err error) {
	g, err := xproto.GetGeometry(s.c, xproto.Drawable(w)).Reply()
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("窗口 %d 不存在了", w)
	}
	t, err := xproto.TranslateCoordinates(s.c, w, s.root, 0, 0).Reply()
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("窗口 %d 不存在了", w)
	}
	return int(t.DstX), int(t.DstY), int(g.Width), int(g.Height), nil
}

// targetRect is what a window ID stands for on the screen: a window, or the chosen monitor/screen.
func (s *x11Session) targetRect(id uint32) (x, y, w, h int, err error) {
	if id == 0 || protocol.IsDisplayStream(id) {
		if s.xwayland {
			return 0, 0, 0, 0, errors.New("XWayland 只能控制单个 X11 窗口，当前合成器不支持整屏采集")
		}
		dx, dy, dw, dh := s.displayRect(id)
		return dx, dy, dw, dh, nil
	}
	return s.windowRect(xproto.Window(id))
}

func (s *x11Session) listWindows() ([]protocol.WindowInfo, error) {
	active := s.activeWindow()
	skipTypes := map[xproto.Atom]bool{
		s.atom("_NET_WM_WINDOW_TYPE_DOCK"):    true,
		s.atom("_NET_WM_WINDOW_TYPE_DESKTOP"): true,
	}
	popupTypes := map[xproto.Atom]bool{
		s.atom("_NET_WM_WINDOW_TYPE_DIALOG"):  true,
		s.atom("_NET_WM_WINDOW_TYPE_UTILITY"): true,
	}
	hidden := s.atom("_NET_WM_STATE_HIDDEN")
	var out []protocol.WindowInfo
	for _, w := range s.clientWindows() {
		skip, popup := false, false
		for _, t := range s.prop32(w, "_NET_WM_WINDOW_TYPE") {
			skip = skip || skipTypes[xproto.Atom(t)]
			popup = popup || popupTypes[xproto.Atom(t)]
		}
		if skip {
			continue
		}
		x, y, width, height, err := s.windowRect(w)
		if err != nil || width < 2 || height < 2 {
			continue
		}
		minimized := false
		for _, st := range s.prop32(w, "_NET_WM_STATE") {
			if xproto.Atom(st) == hidden {
				minimized = true
			}
		}
		if a, err := xproto.GetWindowAttributes(s.c, w).Reply(); err == nil && a.MapState != xproto.MapStateViewable {
			minimized = true
		}
		title := s.propString(w, "_NET_WM_NAME")
		if title == "" {
			title = s.propString(w, "WM_NAME")
		}
		pid := 0
		if v := s.prop32(w, "_NET_WM_PID"); len(v) > 0 {
			pid = int(v[0])
		}
		var appName string
		if r := s.prop(w, "WM_CLASS"); r != nil {
			appName = wmClassAppName(r.Value)
		}
		appPath := ""
		if pid > 0 {
			appPath, _ = os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
			if appName == "" {
				if b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm"); err == nil {
					appName = strings.TrimSpace(string(b))
				}
			}
		}
		if appName == "" {
			appName = title
		}
		if appName == "" {
			continue
		}
		out = append(out, protocol.WindowInfo{
			WindowID:  uint32(w),
			PID:       pid,
			AppName:   appName,
			AppPath:   appPath,
			Title:     title,
			Bounds:    protocol.Rect{X: float64(x), Y: float64(y), Width: float64(width), Height: float64(height)},
			Minimized: minimized,
			Focused:   w == active,
			IsPopup:   popup,
		})
	}
	return out, nil
}

// clientMessage sends an EWMH request about w to the window manager.
// Format 32 always carries five words. XGB reads all five, even for a one-word request.
func (s *x11Session) clientMessage(w xproto.Window, name string, data [5]uint32) error {
	ev := xproto.ClientMessageEvent{
		Format: 32,
		Window: w,
		Type:   s.atom(name),
		Data:   xproto.ClientMessageDataUnionData32New(data[:]),
	}
	return xproto.SendEventChecked(s.c, false, s.root,
		xproto.EventMaskSubstructureNotify|xproto.EventMaskSubstructureRedirect, string(ev.Bytes())).Check()
}

func (s *x11Session) focus(w xproto.Window) error {
	if _, _, _, _, err := s.windowRect(w); err != nil {
		return err
	}
	if s.activeWindow() == w {
		return nil
	}
	if s.supported("_NET_ACTIVE_WINDOW") {
		if err := s.clientMessage(w, "_NET_ACTIVE_WINDOW", ewmhActiveWindowData(uint32(s.activeWindow()))); err != nil {
			return err
		}
		s.waitActive(w)
		return nil
	}
	// No EWMH window manager: map, raise and focus it ourselves.
	xproto.MapWindow(s.c, w)
	xproto.ConfigureWindow(s.c, w, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
	return xproto.SetInputFocusChecked(s.c, xproto.InputFocusParent, w, xproto.TimeCurrentTime).Check()
}

// waitActive gives the window manager a moment to make w the active window, so a click or key that
// follows lands in it.
func (s *x11Session) waitActive(w xproto.Window) {
	for i := 0; i < 10; i++ {
		if s.activeWindow() == w {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (s *x11Session) resize(w xproto.Window, width, height int) error {
	if _, _, _, _, err := s.windowRect(w); err != nil {
		return err
	}
	if s.supported("_NET_MOVERESIZE_WINDOW") {
		return s.clientMessage(w, "_NET_MOVERESIZE_WINDOW", ewmhMoveResizeData(width, height))
	}
	return xproto.ConfigureWindowChecked(s.c, w, xproto.ConfigWindowWidth|xproto.ConfigWindowHeight,
		[]uint32{uint32(width), uint32(height)}).Check()
}

func (s *x11Session) move(w xproto.Window, x, y int) error {
	if _, _, _, _, err := s.windowRect(w); err != nil {
		return err
	}
	if s.supported("_NET_MOVERESIZE_WINDOW") {
		// NorthWest gravity (1) | X (1<<8) | Y (1<<9) | source indication = normal client (1<<12).
		const flags = 1 | (1 << 8) | (1 << 9) | (1 << 12)
		return s.clientMessage(w, "_NET_MOVERESIZE_WINDOW", [5]uint32{flags, uint32(x), uint32(y), 0, 0})
	}
	return xproto.ConfigureWindowChecked(s.c, w, xproto.ConfigWindowX|xproto.ConfigWindowY,
		[]uint32{uint32(x), uint32(y)}).Check()
}

// sync waits until the server has handled every request sent so far.
func (s *x11Session) sync() {
	_, _ = xproto.GetInputFocus(s.c).Reply()
}

func (p *linuxProvider) PowerActions() []string {
	return []string{protocol.PowerLock, protocol.PowerDisplaySleep, protocol.PowerSleep,
		protocol.PowerRestart, protocol.PowerShutdown, protocol.PowerLogout}
}

// Power uses logind (loginctl, systemctl), which lets the user at the seat do these without root.
func (p *linuxProvider) Power(action string) error {
	switch action {
	case protocol.PowerLock:
		return runPower("loginctl", "lock-sessions") // a user service has no session of its own
	case protocol.PowerDisplaySleep:
		return runPower("xset", "dpms", "force", "off")
	case protocol.PowerSleep:
		return runPower("systemctl", "suspend")
	case protocol.PowerRestart:
		return runPower("systemctl", "reboot")
	case protocol.PowerShutdown:
		return runPower("systemctl", "poweroff")
	case protocol.PowerLogout:
		sid := os.Getenv("XDG_SESSION_ID")
		if sid == "" {
			sid = "self"
		}
		return runPower("loginctl", "terminate-session", sid)
	}
	return errors.New("unknown power action " + action)
}

// CaptureName is X11, or the Wayland tool that takes the pictures.
func (p *linuxProvider) CaptureName() string {
	if p.wl != nil {
		return "Wayland (" + p.wl.captureTool + ")"
	}
	return "X11"
}

// WindowGone: see WindowChecker.
func (p *linuxProvider) WindowGone(windowID uint32) bool {
	if p.wl != nil {
		return false // Wayland doesn't say
	}
	x, err := p.session()
	if err != nil || x.dead.Load() {
		return false
	}
	_, _, _, _, err = x.targetRect(windowID)
	return err != nil
}
