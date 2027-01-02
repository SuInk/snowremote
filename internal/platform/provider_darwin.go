//go:build darwin && !ios

package platform

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"anyremote/internal/protocol"
)

//go:embed darwin/anyremote_darwin.swift
var swiftBridgeSource []byte

type darwinProvider struct {
	captures capturePool
	lib      uintptr

	checkPermissions    func() int32
	requestPermissions  func()
	isScreenLocked      func() int32
	loginUsername       func() uintptr
	unlockScreen        func(password string, verifyOnly int32) int32
	setPreventSleep     func(enable int32) int32
	lastError           func() uintptr
	freeBuffer          func(ptr uintptr)
	readClipboard       func(lastChange int64, outChange *int64) uintptr
	writeClipboard      func(text string) int64
	readClipboardImage  func(lastChange int64, outChange *int64, outLen *int64) uintptr
	writeClipboardImage func(data uintptr, length int64) int64
	writeClipboardFiles func(paths string) int64
	listWindowsJSON     func() uintptr
	listDisplaysJSON    func() uintptr
	focusWindow         func(windowID uint32) int32
	closeWindow         func(windowID uint32) int32
	spaceCount          func() int32
	currentSpace        func() int32
	spaceNamesJSON      func() uintptr
	switchSpace         func(way int32) int32 // nil, like listAppsJSON: an older library
	switchSpaceTo       func(index int32) int32
	listAppsJSON        func() uintptr
	resizeWindow        func(windowID uint32, width, height float64) int32
	moveWindow          func(windowID uint32, x, y float64) int32
	injectInputJSON     func(jsonStr string) int32
	streamStart         func(windowID uint32, maxFPS, maxWidth, quality, showCursor int32) uint64
	streamUpdate        func(handle uint64, maxFPS, maxWidth, quality, showCursor int32)
	streamStop          func(handle uint64)
	streamStopNow       func(handle uint64)
	streamStopAway      func(handle uint64)
	streamPollFrame     func(handle uint64, afterSeq uint64, outSeq *uint64, outW *uint32, outH *uint32, outTs *uint64, outLen *int32) uintptr
	streamSetBoost      func(handle uint64, on int32)
	phoneScreenHz       func(hz int32)
	streamStart2        func(windowID uint32, maxFPS, maxWidth, quality, showCursor, codec int32) uint64
	setPrivacyCurtain   func(on int32)
	setPrivacyLook      func(style, text, picture string) // nil: an older library
	streamStart3        func(windowID uint32, maxFPS, maxWidth, quality, showCursor, codec, fitW, fitH int32) uint64
	streamPhoneScreen   func(handle uint64) int32
	phoneScreenReady    func(windowID uint32) int32
	phoneArranging      func() int32                // nil: an older library
	windowGone          func(windowID uint32) int32 // nil: an older library
	streamFit           func(handle uint64, w, h int32) int32
	streamPollH264      func(handle uint64, outSeq *uint64, outW *uint32, outH *uint32, outTs *uint64, outKey *int32, outCodec *int32, outLen *int32) uintptr
	streamKeyframe      func(handle uint64)
	h264New             func() uint64
	h264Free            func(handle uint64)
	h264Encode          func(handle uint64, bgra unsafe.Pointer, w, h, stride, quality, fps, forceKey, codec int32, outKey *int32, outCodec *int32, outLen *int32) uintptr
	windowThumbnail     func(windowID uint32, maxWidth int32, outW *uint32, outH *uint32, outLen *int32) uintptr
	appIcon             func(path string, size int32, outLen *int32) uintptr
	focusedTextInput    func(windowID uint32, rx, ry float64) int32
	micOpen             func(int32) uintptr // nil: an older library
	micWrite            func(unsafe.Pointer, int32) int32
	micClose            func()
	skyAvailable        func() int32
	skyAction           func(action, text string) uintptr
	typingTarget        func(windowID uint32) int32                                                              // nil: an older library
	pointerShape        func(last int32, outSeed *int32, outW, outH, outX, outY *float64, outLen *int32) uintptr // nil: an older library
	aiStatus            func(windowID uint32) int32
	bonjourRegister     func(name, regtype string, port int32, txt string) int64
	bonjourUnregister   func(handle int64)

	lastLocalClipWrite atomic.Int64

	pointerMu   sync.Mutex
	pointerSeed int32 // the system's count of pointer changes at pointerLast; 0: none read yet
	pointerLast protocol.PointerShape
}

var (
	initOnce   sync.Once
	cachedLib  uintptr
	cachedInit error
	loadedLib  atomic.Uintptr // cachedLib once it is there, for those outside initOnce
)

func NewProvider() (Provider, error) {
	initOnce.Do(func() {
		var dylibPath string
		dylibPath, cachedInit = ensureDarwinDylib()
		if cachedInit != nil {
			return
		}
		cachedLib, cachedInit = purego.Dlopen(dylibPath, purego.RTLD_NOW|purego.RTLD_LOCAL)
		loadedLib.Store(cachedLib)
	})
	if cachedInit != nil {
		return nil, cachedInit
	}

	p := &darwinProvider{lib: cachedLib}
	purego.RegisterLibFunc(&p.checkPermissions, cachedLib, "ar_check_permissions")
	purego.RegisterLibFunc(&p.requestPermissions, cachedLib, "ar_request_permissions")
	purego.RegisterLibFunc(&p.isScreenLocked, cachedLib, "ar_is_screen_locked")
	purego.RegisterLibFunc(&p.loginUsername, cachedLib, "ar_login_username")
	purego.RegisterLibFunc(&p.unlockScreen, cachedLib, "ar_unlock_screen")
	purego.RegisterLibFunc(&p.setPreventSleep, cachedLib, "ar_set_prevent_sleep")
	purego.RegisterLibFunc(&p.lastError, cachedLib, "ar_last_error")
	purego.RegisterLibFunc(&p.freeBuffer, cachedLib, "ar_free_buffer")
	purego.RegisterLibFunc(&p.readClipboard, cachedLib, "ar_read_clipboard")
	purego.RegisterLibFunc(&p.writeClipboard, cachedLib, "ar_write_clipboard")
	purego.RegisterLibFunc(&p.listWindowsJSON, cachedLib, "ar_list_windows_json")
	purego.RegisterLibFunc(&p.listDisplaysJSON, cachedLib, "ar_list_displays_json")
	purego.RegisterLibFunc(&p.focusWindow, cachedLib, "ar_focus_window")
	purego.RegisterLibFunc(&p.closeWindow, cachedLib, "ar_close_window")
	purego.RegisterLibFunc(&p.resizeWindow, cachedLib, "ar_resize_window")
	purego.RegisterLibFunc(&p.moveWindow, cachedLib, "ar_move_window")
	purego.RegisterLibFunc(&p.injectInputJSON, cachedLib, "ar_inject_input_json")
	purego.RegisterLibFunc(&p.streamStart, cachedLib, "ar_stream_start")
	purego.RegisterLibFunc(&p.streamUpdate, cachedLib, "ar_stream_update")
	purego.RegisterLibFunc(&p.streamSetBoost, cachedLib, "ar_stream_set_boost")
	purego.RegisterLibFunc(&p.phoneScreenHz, cachedLib, "ar_phone_screen_hz")
	purego.RegisterLibFunc(&p.streamStop, cachedLib, "ar_stream_stop")
	if _, err := purego.Dlsym(cachedLib, "ar_stream_stop_now"); err == nil {
		purego.RegisterLibFunc(&p.streamStopNow, cachedLib, "ar_stream_stop_now")
	}
	if _, err := purego.Dlsym(cachedLib, "ar_stream_stop_away"); err == nil {
		purego.RegisterLibFunc(&p.streamStopAway, cachedLib, "ar_stream_stop_away")
	}
	purego.RegisterLibFunc(&p.streamPollFrame, cachedLib, "ar_stream_poll_frame")
	purego.RegisterLibFunc(&p.streamStart2, cachedLib, "ar_stream_start2")
	purego.RegisterLibFunc(&p.streamStart3, cachedLib, "ar_stream_start3")
	purego.RegisterLibFunc(&p.setPrivacyCurtain, cachedLib, "ar_set_privacy_curtain")
	purego.RegisterLibFunc(&p.streamPhoneScreen, cachedLib, "ar_stream_phone_screen")
	purego.RegisterLibFunc(&p.phoneScreenReady, cachedLib, "ar_phone_screen_ready")
	purego.RegisterLibFunc(&p.streamFit, cachedLib, "ar_stream_fit")
	purego.RegisterLibFunc(&p.writeClipboardFiles, cachedLib, "ar_write_clipboard_files")
	purego.RegisterLibFunc(&p.streamPollH264, cachedLib, "ar_stream_poll_h264")
	purego.RegisterLibFunc(&p.streamKeyframe, cachedLib, "ar_stream_keyframe")
	purego.RegisterLibFunc(&p.h264New, cachedLib, "ar_h264_new")
	purego.RegisterLibFunc(&p.h264Free, cachedLib, "ar_h264_free")
	purego.RegisterLibFunc(&p.h264Encode, cachedLib, "ar_h264_encode")
	purego.RegisterLibFunc(&p.windowThumbnail, cachedLib, "ar_window_thumbnail")
	purego.RegisterLibFunc(&p.appIcon, cachedLib, "ar_app_icon")
	purego.RegisterLibFunc(&p.focusedTextInput, cachedLib, "ar_focused_text_input")
	if _, err := purego.Dlsym(cachedLib, "ar_phone_screen_arranging"); err == nil {
		purego.RegisterLibFunc(&p.phoneArranging, cachedLib, "ar_phone_screen_arranging")
	}
	if _, err := purego.Dlsym(cachedLib, "ar_set_privacy_look"); err == nil {
		purego.RegisterLibFunc(&p.setPrivacyLook, cachedLib, "ar_set_privacy_look")
	}
	if _, err := purego.Dlsym(cachedLib, "ar_window_gone"); err == nil {
		purego.RegisterLibFunc(&p.windowGone, cachedLib, "ar_window_gone")
	}
	if _, err := purego.Dlsym(cachedLib, "ar_space_count"); err == nil {
		purego.RegisterLibFunc(&p.spaceCount, cachedLib, "ar_space_count")
	}
	if _, err := purego.Dlsym(cachedLib, "ar_current_space"); err == nil {
		purego.RegisterLibFunc(&p.currentSpace, cachedLib, "ar_current_space")
	}
	if _, err := purego.Dlsym(cachedLib, "ar_space_names_json"); err == nil {
		purego.RegisterLibFunc(&p.spaceNamesJSON, cachedLib, "ar_space_names_json")
	}
	if _, err := purego.Dlsym(cachedLib, "ar_switch_space_to"); err == nil {
		purego.RegisterLibFunc(&p.switchSpaceTo, cachedLib, "ar_switch_space_to")
	}
	if _, err := purego.Dlsym(cachedLib, "ar_switch_space"); err == nil {
		purego.RegisterLibFunc(&p.switchSpace, cachedLib, "ar_switch_space")
		purego.RegisterLibFunc(&p.listAppsJSON, cachedLib, "ar_list_apps_json")
	}
	if _, err := purego.Dlsym(cachedLib, "ar_skydive"); err == nil {
		purego.RegisterLibFunc(&p.skyAvailable, cachedLib, "ar_skydive_available")
		purego.RegisterLibFunc(&p.skyAction, cachedLib, "ar_skydive")
	}
	if _, err := purego.Dlsym(cachedLib, "ar_phone_mic_open"); err == nil {
		purego.RegisterLibFunc(&p.micOpen, cachedLib, "ar_phone_mic_open")
		purego.RegisterLibFunc(&p.micWrite, cachedLib, "ar_phone_mic_write")
		purego.RegisterLibFunc(&p.micClose, cachedLib, "ar_phone_mic_close")
	}
	if _, err := purego.Dlsym(cachedLib, "ar_typing_target"); err == nil {
		purego.RegisterLibFunc(&p.typingTarget, cachedLib, "ar_typing_target")
	}
	if _, err := purego.Dlsym(cachedLib, "ar_pointer_shape"); err == nil {
		purego.RegisterLibFunc(&p.pointerShape, cachedLib, "ar_pointer_shape")
	}
	if _, err := purego.Dlsym(cachedLib, "ar_read_clipboard_image"); err == nil {
		purego.RegisterLibFunc(&p.readClipboardImage, cachedLib, "ar_read_clipboard_image")
	}
	if _, err := purego.Dlsym(cachedLib, "ar_write_clipboard_image"); err == nil {
		purego.RegisterLibFunc(&p.writeClipboardImage, cachedLib, "ar_write_clipboard_image")
	}
	purego.RegisterLibFunc(&p.aiStatus, cachedLib, "ar_ai_status")
	purego.RegisterLibFunc(&p.bonjourRegister, cachedLib, "ar_bonjour_register")
	purego.RegisterLibFunc(&p.bonjourUnregister, cachedLib, "ar_bonjour_unregister")
	return p, nil
}

func ensureDarwinDylib() (string, error) {
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates := []string{
			filepath.Join(exeDir, "libanyremote_darwin.dylib"),
			filepath.Join(exeDir, "..", "Resources", "libanyremote_darwin.dylib"),
			filepath.Join(exeDir, "..", "Resources", "darwin", "libanyremote_darwin.dylib"),
		}
		for _, c := range candidates {
			if _, err := os.Stat(c); err == nil {
				if h, err := purego.Dlopen(c, purego.RTLD_LAZY|purego.RTLD_LOCAL); err == nil {
					if _, symErr := purego.Dlsym(h, "ar_unlock_screen"); symErr == nil {
						return c, nil
					}
				}
			}
		}
	}

	cacheBase, err := os.UserCacheDir()
	if err != nil || cacheBase == "" {
		cacheBase = os.TempDir()
	}
	dir := filepath.Join(cacheBase, "anyremote", "native-v4")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	srcPath := filepath.Join(dir, "anyremote_darwin.swift")
	dylibPath := filepath.Join(dir, "libanyremote_darwin.dylib")

	if existingSrc, err := os.ReadFile(srcPath); err == nil && string(existingSrc) == string(swiftBridgeSource) {
		if _, err := os.Stat(dylibPath); err == nil {
			return dylibPath, nil
		}
	}

	if err := os.WriteFile(srcPath, swiftBridgeSource, 0o644); err != nil {
		return "", err
	}

	modCache := filepath.Join(os.TempDir(), "anyremote-swift-modcache")
	_ = os.MkdirAll(modCache, 0o755)
	tmpDylib := dylibPath + ".tmp"
	cmd := exec.Command(
		"swiftc",
		"-module-cache-path", modCache,
		"-emit-library",
		"-swift-version", "5",
		"-O",
		"-o", tmpDylib,
		srcPath,
		"-framework", "Foundation",
		"-framework", "AppKit",
		"-framework", "CoreGraphics",
		"-framework", "ApplicationServices",
		"-framework", "ScreenCaptureKit",
		"-framework", "CoreMedia",
		"-framework", "CoreImage",
		"-framework", "ImageIO",
		"-framework", "Metal",
		"-framework", "IOKit",
		"-framework", "OpenDirectory",
		"-framework", "VideoToolbox",
		"-framework", "CoreVideo",
		"-framework", "AVFoundation",
		"-framework", "Accelerate",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("compile macOS Swift ScreenCaptureKit bridge failed: %w\n%s", err, string(out))
	}
	if err := os.Rename(tmpDylib, dylibPath); err != nil {
		return "", err
	}
	return dylibPath, nil
}

func (p *darwinProvider) Permissions() PermissionStatus {
	mask := p.checkPermissions()
	return PermissionStatus{
		HasGUI:          (mask & 1) != 0,
		ScreenRecording: (mask & 2) != 0,
		Accessibility:   (mask & 4) != 0,
	}
}

func (p *darwinProvider) RequestPermissions() {
	p.requestPermissions()
}

func (p *darwinProvider) LockStatus() ScreenLockStatus {
	var user string
	if ptr := p.loginUsername(); ptr != 0 {
		user = string(cStringBytes(ptr))
		p.freeBuffer(ptr)
	}
	return ScreenLockStatus{
		CanUnlock:    true,
		ScreenLocked: p.isScreenLocked() != 0,
		LoginUser:    user,
	}
}

func (p *darwinProvider) UnlockScreen(password string, verifyOnly bool) (bool, error) {
	if password == "" {
		return false, errors.New("Mac 登录密码不能为空")
	}
	var vo int32
	if verifyOnly {
		vo = 1
	}
	rc := p.unlockScreen(password, vo)
	if rc == 0 {
		return true, nil
	}
	if rc == 1 {
		return false, nil
	}
	detail := fmt.Sprintf("解锁 Mac 失败 (code %d)", rc)
	if errPtr := p.lastError(); errPtr != 0 {
		if msg := string(cStringBytes(errPtr)); msg != "" {
			detail = msg
		}
		p.freeBuffer(errPtr)
	}
	return false, errors.New(detail)
}

func (p *darwinProvider) SetPreventSleep(enable bool) error {
	var flag int32
	if enable {
		flag = 1
	}
	if rc := p.setPreventSleep(flag); rc != 0 {
		return fmt.Errorf("set prevent sleep failed (code %d)", rc)
	}
	return nil
}

func (p *darwinProvider) Close() error {
	_ = p.setPreventSleep(0)
	return nil
}

func (p *darwinProvider) ReadClipboard(lastChange int64) (string, int64, bool) {
	var cur int64
	ptr := p.readClipboard(lastChange, &cur)
	if ptr == 0 {
		return "", cur, false
	}
	defer p.freeBuffer(ptr)
	// Ignore changes caused by our own WriteClipboard from the client
	if cur == p.lastLocalClipWrite.Load() {
		return "", cur, false
	}
	return string(cStringBytes(ptr)), cur, true
}

// WriteClipboardFiles puts files on the clipboard as Finder's copy does (an image also as a picture).
func (p *darwinProvider) WriteClipboardFiles(paths []string) error {
	chg := p.writeClipboardFiles(strings.Join(paths, "\n"))
	if chg == 0 {
		return errors.New("could not put the files on the clipboard")
	}
	p.lastLocalClipWrite.Store(chg)
	return nil
}

func (p *darwinProvider) WriteClipboard(text string) error {
	chg := p.writeClipboard(text)
	p.lastLocalClipWrite.Store(chg)
	return nil
}

func (p *darwinProvider) ReadClipboardImage(lastChange int64) ([]byte, int64, bool) {
	if p.readClipboardImage == nil {
		return nil, lastChange, false
	}
	var cur, n int64
	ptr := p.readClipboardImage(lastChange, &cur, &n)
	if ptr == 0 || n <= 0 {
		if ptr != 0 {
			p.freeBuffer(ptr)
		}
		return nil, cur, false
	}
	defer p.freeBuffer(ptr)
	if cur == p.lastLocalClipWrite.Load() {
		return nil, cur, false
	}
	out := make([]byte, n)
	copy(out, unsafe.Slice((*byte)(unsafe.Pointer(ptr)), n))
	return out, cur, true
}

func (p *darwinProvider) WriteClipboardImage(pngData []byte) error {
	if p.writeClipboardImage == nil || len(pngData) == 0 {
		return errors.New("clipboard image write unavailable")
	}
	chg := p.writeClipboardImage(uintptr(unsafe.Pointer(&pngData[0])), int64(len(pngData)))
	if chg == 0 {
		return errors.New("could not put the image on the clipboard")
	}
	p.lastLocalClipWrite.Store(chg)
	return nil
}

// AdvertiseService registers a Bonjour service with the system's mDNSResponder.
func (p *darwinProvider) AdvertiseService(name, regtype string, port int, txt map[string]string) (func(), error) {
	keys := make([]string, 0, len(txt))
	for k := range txt {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		v := strings.ReplaceAll(txt[k], "\n", " ")
		fmt.Fprintf(&b, "%s=%s\n", k, v)
	}
	h := p.bonjourRegister(name, regtype, int32(port), b.String())
	if h == 0 {
		msg := "register failed"
		if errPtr := p.lastError(); errPtr != 0 {
			msg = string(cStringBytes(errPtr))
			p.freeBuffer(errPtr)
		}
		return nil, fmt.Errorf("bonjour: %s", msg)
	}
	var once sync.Once
	return func() { once.Do(func() { p.bonjourUnregister(h) }) }, nil
}

// AppIcon draws the icon of the app at appPath as PNG, size pixels square.
func (p *darwinProvider) AppIcon(appPath string, size int) ([]byte, error) {
	var n int32
	ptr := p.appIcon(appPath, int32(size), &n)
	if ptr == 0 || n <= 0 {
		return nil, fmt.Errorf("%s: no icon", appPath)
	}
	defer p.freeBuffer(ptr)
	data := make([]byte, n)
	copy(data, unsafe.Slice((*byte)(unsafe.Pointer(ptr)), n))
	return data, nil
}

// TextInputAt says whether the point (rx, ry) of windowID is a text box.
func (p *darwinProvider) TextInputAt(windowID uint32, rx, ry float64) (editable, known bool) {
	switch p.focusedTextInput(windowID, rx, ry) {
	case 1:
		return true, true
	case 0:
		return false, true
	}
	return false, false
}

// PointerShape is what the mouse pointer looks like. The picture is drawn anew only when the pointer
// changed.
func (p *darwinProvider) PointerShape() (protocol.PointerShape, bool) {
	if p.pointerShape == nil {
		return protocol.PointerShape{}, false
	}
	p.pointerMu.Lock()
	defer p.pointerMu.Unlock()
	var seed, n int32
	var s protocol.PointerShape
	ptr := p.pointerShape(p.pointerSeed, &seed, &s.Width, &s.Height, &s.HotX, &s.HotY, &n)
	if ptr == 0 {
		return p.pointerLast, seed != 0 && seed == p.pointerSeed
	}
	defer p.freeBuffer(ptr)
	s.PNG = append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(ptr)), n)...)
	p.pointerSeed, p.pointerLast = seed, shrinkPointer(s)
	return p.pointerLast, true
}

func (p *darwinProvider) HasSkydive() bool {
	return p.skyAvailable != nil && p.skyAvailable() != 0
}

func (p *darwinProvider) Skydive(action, text string) error {
	if p.skyAction == nil {
		return errors.New("请更新 Mac 上的 SnowRemote")
	}
	if ptr := p.skyAction(action, text); ptr != 0 {
		defer p.freeBuffer(ptr)
		return errors.New(string(cStringBytes(ptr)))
	}
	return nil
}

// TypingTarget says what typing into windowID would go into now.
func (p *darwinProvider) TypingTarget(windowID uint32) TypingTarget {
	if p.typingTarget == nil {
		return TypingUnknown
	}
	switch p.typingTarget(windowID) {
	case 1:
		return TypingTextBox
	case 0:
		return TypingNowhere
	case 2:
		return TypingPassword
	}
	return TypingUnknown
}

// AIStatus reads what the AI app in windowID is doing from its buttons.
func (p *darwinProvider) AIStatus(windowID uint32) protocol.AIStatus {
	switch p.aiStatus(windowID) {
	case 1:
		return protocol.AIIdle
	case 2:
		return protocol.AIWorking
	case 3:
		return protocol.AIApproval
	}
	return ""
}

func (p *darwinProvider) WindowThumbnail(windowID uint32, maxWidth int) ([]byte, int, int, error) {
	var w, h uint32
	var n int32
	ptr := p.windowThumbnail(windowID, int32(maxWidth), &w, &h, &n)
	if ptr == 0 || n <= 0 {
		return nil, 0, 0, fmt.Errorf("window %d: no thumbnail", windowID)
	}
	defer p.freeBuffer(ptr)
	data := make([]byte, n)
	copy(data, unsafe.Slice((*byte)(unsafe.Pointer(ptr)), n))
	return data, int(w), int(h), nil
}

func (p *darwinProvider) ListWindows() ([]protocol.WindowInfo, error) {
	ptr := p.listWindowsJSON()
	if ptr == 0 {
		return nil, nil
	}
	defer p.freeBuffer(ptr)
	raw := cStringBytes(ptr)
	var list []protocol.WindowInfo
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func (p *darwinProvider) ListDisplays() ([]protocol.DisplayInfo, error) {
	ptr := p.listDisplaysJSON()
	if ptr == 0 {
		return nil, nil
	}
	defer p.freeBuffer(ptr)
	var list []protocol.DisplayInfo
	if err := json.Unmarshal(cStringBytes(ptr), &list); err != nil {
		return nil, err
	}
	return list, nil
}

func (p *darwinProvider) SpaceCount() int {
	if p.switchSpace == nil {
		return 0
	}
	if p.spaceCount == nil {
		return 1
	}
	return max(1, int(p.spaceCount()))
}

func (p *darwinProvider) CurrentSpace() int {
	if p.currentSpace == nil {
		return 0
	}
	return max(1, int(p.currentSpace()))
}

func (p *darwinProvider) SpaceNames() []string {
	if p.spaceNamesJSON == nil {
		return nil
	}
	ptr := p.spaceNamesJSON()
	if ptr == 0 {
		return nil
	}
	defer p.freeBuffer(ptr)
	var names []string
	if err := json.Unmarshal(cStringBytes(ptr), &names); err != nil {
		return nil
	}
	return names
}

func (p *darwinProvider) SwitchSpaceTo(index int) error {
	if p.switchSpaceTo == nil {
		return errors.New("这台电脑不支持切换桌面")
	}
	switch p.switchSpaceTo(int32(index)) {
	case 0:
		return nil
	case 1:
		return errors.New("目标桌面不存在")
	}
	return errors.New("没切换成功：电脑的「系统设置 → 键盘 → 键盘快捷键 → 调度中心」里要打开左右切换空间")
}

// SwitchSpace: see SpaceSwitcher.
func (p *darwinProvider) SwitchSpace(way int) error {
	if p.switchSpace == nil {
		return errors.New("这台电脑不支持切换桌面")
	}
	switch p.switchSpace(int32(way)) {
	case 0:
		return nil
	case 1:
		return errors.New("那边没有别的桌面了")
	}
	return errors.New("没切换成功：电脑的「系统设置 → 键盘 → 键盘快捷键 → 调度中心」里要打开左右切换空间")
}

// InstalledApps: see AppLister.
func (p *darwinProvider) InstalledApps() ([]InstalledApp, error) {
	if p.listAppsJSON == nil {
		return nil, nil
	}
	ptr := p.listAppsJSON()
	if ptr == 0 {
		return nil, nil
	}
	defer p.freeBuffer(ptr)
	var list []InstalledApp
	err := json.Unmarshal(cStringBytes(ptr), &list)
	return list, err
}

func (p *darwinProvider) FocusWindow(windowID uint32) error {
	if rc := p.focusWindow(windowID); rc != 0 {
		return fmt.Errorf("focus window %d failed (code %d)", windowID, rc)
	}
	return nil
}

// CloseWindow: see WindowCloser.
func (p *darwinProvider) CloseWindow(windowID uint32) error {
	if rc := p.closeWindow(windowID); rc != 0 {
		return fmt.Errorf("close window %d failed (code %d)", windowID, rc)
	}
	return nil
}

func (p *darwinProvider) ResizeWindow(windowID uint32, width, height float64) error {
	if rc := p.resizeWindow(windowID, width, height); rc != 0 {
		return fmt.Errorf("resize window %d failed (code %d; check Accessibility permission)", windowID, rc)
	}
	return nil
}

// MoveWindow puts a window's top-left corner at (x, y), in global screen points.
func (p *darwinProvider) MoveWindow(windowID uint32, x, y float64) error {
	if rc := p.moveWindow(windowID, x, y); rc != 0 {
		return fmt.Errorf("move window %d failed (code %d)", windowID, rc)
	}
	return nil
}

func (p *darwinProvider) InjectInput(ev protocol.InputEvent) error {
	raw, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	if rc := p.injectInputJSON(string(raw)); rc != 0 {
		return fmt.Errorf("inject input (%s) failed (code %d)", ev.Kind, rc)
	}
	return nil
}

type darwinStreamCtrl struct {
	prov   *darwinProvider
	handle uint64
	fps    *atomic.Int32
	done   chan struct{}

	fitMu sync.Mutex // one reshape at a time: each takes the Mac a moment
	phone bool       // the display shows through a phone-shaped screen
}

func (c *darwinStreamCtrl) CaptureDone() <-chan struct{} { return c.done }

func (c *darwinStreamCtrl) stop(ctx context.Context) {
	c.fitMu.Lock()
	defer c.fitMu.Unlock()
	stop := c.prov.streamStop
	if c.phone {
		switch context.Cause(ctx) {
		case ErrViewerStopped:
			if c.prov.streamStopNow != nil {
				stop = c.prov.streamStopNow
			}
		case ErrViewerAway:
			if c.prov.streamStopAway != nil {
				stop = c.prov.streamStopAway
			}
		}
	}
	c.phone = false // ignore any late reshape of this screen
	stop(c.handle)
	close(c.done)
}

// SetDisplayFit gives the phone-shaped screen the shape of a device screen of width × height points
// (the phone turned), or with exact that very size. A stream that shows its display as it is stays so.
func (c *darwinStreamCtrl) SetDisplayFit(width, height int, exact bool) {
	w, h := FitScreenSize(width, height, exact)
	if w == 0 {
		return
	}
	c.fitMu.Lock()
	defer c.fitMu.Unlock()
	if !c.phone {
		return
	}
	if c.prov.streamFit(c.handle, int32(w), int32(h)) != 1 {
		log.Printf("phone screen: could not turn to %d×%d: %s", w, h, c.prov.takeLastError())
	}
}

// Arranging: see Arranger.
func (p *darwinProvider) Arranging() bool { return p.phoneArranging != nil && p.phoneArranging() == 1 }

// WindowGone: see WindowChecker.
func (p *darwinProvider) WindowGone(windowID uint32) bool {
	return p.windowGone != nil && p.windowGone(windowID) == 1
}

// PhoneScreenReady reports whether a display's phone-shaped screen is there already.
func (p *darwinProvider) PhoneScreenReady(windowID uint32) bool {
	return p.phoneScreenReady(windowID) == 1
}

// SetPrivacyCurtain covers this Mac's screens, or uncovers them (隐私屏保).
func (p *darwinProvider) SetPrivacyCurtain(on bool) {
	var v int32
	if on {
		v = 1
	}
	p.setPrivacyCurtain(v)
}

// SetPrivacyLook: see PrivacyCurtain.
func (p *darwinProvider) SetPrivacyLook(look CurtainLook) {
	if p.setPrivacyLook != nil {
		p.setPrivacyLook(string(look.Style), look.Text, look.Picture)
	}
}

func (c *darwinStreamCtrl) RequestKeyframe() {
	c.prov.streamKeyframe(c.handle)
}

func boolInt32(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

func (c *darwinStreamCtrl) Update(opts StreamOptions) {
	fps := opts.MaxFPS
	if fps <= 0 {
		fps = 60
	}
	maxW := opts.MaxWidth
	if maxW <= 0 {
		maxW = 2200
	}
	qual := opts.Quality
	if qual <= 0 {
		qual = 80
	}
	var sc int32
	if opts.ShowCursor {
		sc = 1
	}
	c.fps.Store(int32(fps))
	c.prov.streamSetBoost(c.handle, boolInt32(opts.Boost))
	c.prov.streamUpdate(c.handle, int32(fps), int32(maxW), int32(qual), sc)
}

func (p *darwinProvider) StartWindowStream(ctx context.Context, opts StreamOptions, onFrame func(CapturedFrame)) (StreamController, error) {
	return p.captures.join(ctx, opts, onFrame, p.startNativeCapture)
}

func (p *darwinProvider) startNativeCapture(ctx context.Context, opts StreamOptions, onFrame func(CapturedFrame)) (nativeCapture, error) {
	fps := opts.MaxFPS
	if fps <= 0 {
		fps = 60
	}
	maxW := opts.MaxWidth
	if maxW <= 0 {
		maxW = 2200
	}
	qual := opts.Quality
	if qual <= 0 {
		qual = 80
	}
	var sc int32
	if opts.ShowCursor {
		sc = 1
	}

	h264 := protocol.IsVideo(opts.Codec) || opts.Codec == protocol.CodecHEVC444
	var handle uint64
	fitW, fitH := 0, 0
	if protocol.IsDisplayStream(opts.WindowID) {
		fitW, fitH = FitScreenSize(opts.FitWidth, opts.FitHeight, opts.FitExact)
	}
	switch {
	case fitW > 0:
		// The display through a phone-shaped screen; the display as it is when there can't be one.
		codec := int32(opts.Codec)
		if !h264 {
			codec = 0
		}
		p.phoneScreenHz(int32(max(60, opts.ScreenHz)))
		handle = p.streamStart3(opts.WindowID, int32(fps), int32(maxW), int32(qual), sc, codec, int32(fitW), int32(fitH))
	case h264:
		handle = p.streamStart2(opts.WindowID, int32(fps), int32(maxW), int32(qual), sc, int32(opts.Codec))
	default:
		handle = p.streamStart(opts.WindowID, int32(fps), int32(maxW), int32(qual), sc)
	}
	if handle != 0 && opts.Boost {
		p.streamSetBoost(handle, 1)
	}
	phone := false
	if handle != 0 && fitW > 0 {
		phone = p.streamPhoneScreen(handle) == 1
		if phone {
			log.Printf("phone screen: display %x shown at %d×%d points", opts.WindowID, fitW, fitH)
		} else {
			log.Printf("phone screen: none for display %x, showing it as it is: %s", opts.WindowID, p.takeLastError())
		}
	}
	if handle == 0 {
		detail := "ScreenCaptureKit failed to start window stream"
		if errPtr := p.lastError(); errPtr != 0 {
			if msg := string(cStringBytes(errPtr)); msg != "" {
				detail = msg
			}
			p.freeBuffer(errPtr)
		}
		return nil, errors.New(detail)
	}

	liveFPS := &atomic.Int32{}
	liveFPS.Store(int32(fps))

	ctrl := &darwinStreamCtrl{
		prov: p, handle: handle, fps: liveFPS, phone: phone, done: make(chan struct{}),
	}
	go func() {
		defer ctrl.stop(ctx)
		var lastSeq uint64
		// Poll at 2ms (~500Hz) so new 60/120fps SCStream frames are picked up within ~1ms of arrival.
		ticker := time.NewTicker(2 * time.Millisecond)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if h264 {
					// Every H.264 picture matters (each builds on the last): take them all, in order.
					for ctx.Err() == nil {
						var seq, tsUs uint64
						var w, h uint32
						var key, codec, length int32
						bufPtr := p.streamPollH264(handle, &seq, &w, &h, &tsUs, &key, &codec, &length)
						if bufPtr == 0 || length <= 0 {
							break
						}
						data := make([]byte, int(length))
						copy(data, unsafe.Slice((*byte)(unsafe.Pointer(bufPtr)), int(length)))
						p.freeBuffer(bufPtr)
						onFrame(CapturedFrame{Seq: seq, WindowID: opts.WindowID, Width: w, Height: h, TimestampUs: tsUs,
							Codec: uint8(codec), Keyframe: key == 1, Data: data})
					}
					continue
				}
				var seq, tsUs uint64
				var w, h uint32
				var length int32
				bufPtr := p.streamPollFrame(handle, lastSeq, &seq, &w, &h, &tsUs, &length)
				if bufPtr == 0 || length <= 0 {
					continue
				}
				data := make([]byte, int(length))
				src := unsafe.Slice((*byte)(unsafe.Pointer(bufPtr)), int(length))
				copy(data, src)
				p.freeBuffer(bufPtr)
				lastSeq = seq

				onFrame(CapturedFrame{
					Seq:         seq,
					WindowID:    opts.WindowID,
					Width:       w,
					Height:      h,
					TimestampUs: tsUs,
					Codec:       protocol.CodecJPEG,
					Data:        data,
				})
			}
		}
	}()

	return ctrl, nil
}

// takeLastError is the native side's last error message, "" if none.
func (p *darwinProvider) takeLastError() string {
	ptr := p.lastError()
	if ptr == 0 {
		return ""
	}
	defer p.freeBuffer(ptr)
	return string(cStringBytes(ptr))
}

// SettleDisplays gives the Mac's display back from showing a phone's screen and has its picture
// sharp again, which otherwise happens some seconds later. Mains call it last, before the process
// ends; it takes no time when no phone's screen was shown just now.
func SettleDisplays() {
	lib := loadedLib.Load()
	if lib == 0 {
		return // no provider was ever made
	}
	if _, err := purego.Dlsym(lib, "ar_settle_displays"); err != nil {
		return // an older library
	}
	var settle func()
	purego.RegisterLibFunc(&settle, lib, "ar_settle_displays")
	settle()
}

// RunHelper does what the app was started again to do, and quits, when its arguments ask for a
// helper: switching a phone-shaped screen to its Retina mode, which the process that made the
// screen can't do (internal/platform/darwin, PhoneScreen). Otherwise it returns at once. Mains
// call it first thing.
func RunHelper(args []string) {
	if len(args) != 7 || args[1] != displayModeHelperFlag {
		return
	}
	var id, mirrorPhysical uint32
	var w, pw, h int32
	if _, err := fmt.Sscan(strings.Join(args[2:], " "), &id, &w, &pw, &mirrorPhysical, &h); err != nil {
		os.Exit(5)
	}
	dylibPath, err := ensureDarwinDylib()
	if err != nil {
		os.Exit(4)
	}
	lib, err := purego.Dlopen(dylibPath, purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		os.Exit(4)
	}
	var helper func(id uint32, w, pw int32, mirrorPhysical uint32, h int32) int32
	purego.RegisterLibFunc(&helper, lib, "ar_display_mode_helper")
	os.Exit(int(helper(id, w, pw, mirrorPhysical, h)))
}

// displayModeHelperFlag starts the app as RunHelper's display mode switcher (the Swift side's
// displayModeHelperFlag).
const displayModeHelperFlag = "--anyremote-display-mode"

func cStringBytes(ptr uintptr) []byte {
	if ptr == 0 {
		return nil
	}
	p := (*byte)(unsafe.Pointer(ptr))
	var n int
	for {
		b := *(*byte)(unsafe.Add(unsafe.Pointer(p), n))
		if b == 0 {
			break
		}
		n++
	}
	out := make([]byte, n)
	copy(out, unsafe.Slice(p, n))
	return out
}

type darwinH264Encoder struct {
	p      *darwinProvider
	handle uint64
}

// NewH264Encoder makes a hardware H.264 encoder for pictures that don't come from a window.
func (p *darwinProvider) NewH264Encoder() H264Encoder {
	return &darwinH264Encoder{p: p, handle: p.h264New()}
}

func (e *darwinH264Encoder) Encode(bgra []byte, width, height, stride, quality, fps int, forceKey bool, codec uint8) ([]byte, bool, uint8, error) {
	var fk, key, outCodec, n int32
	if forceKey {
		fk = 1
	}
	ptr := e.p.h264Encode(e.handle, unsafe.Pointer(&bgra[0]), int32(width), int32(height), int32(stride), int32(quality), int32(fps), fk, int32(codec), &key, &outCodec, &n)
	if ptr == 0 || n <= 0 {
		return nil, false, 0, errors.New("video encode failed")
	}
	defer e.p.freeBuffer(ptr)
	data := make([]byte, n)
	copy(data, unsafe.Slice((*byte)(unsafe.Pointer(ptr)), n))
	return data, key == 1, uint8(outCodec), nil
}

func (e *darwinH264Encoder) Close() { e.p.h264Free(e.handle) }

// CaptureName: every stream is an SCStream.
func (p *darwinProvider) CaptureName() string { return "ScreenCaptureKit" }

func (p *darwinProvider) OpenMicrophone(rate int) error {
	if p.micOpen == nil {
		return errors.New("请更新 Mac 上的 SnowRemote 音频组件")
	}
	if msg := p.micOpen(int32(rate)); msg != 0 {
		defer p.freeBuffer(msg)
		return errors.New(string(cStringBytes(msg)))
	}
	return nil
}

func (p *darwinProvider) WriteMicrophone(data []byte) error {
	if len(data) == 0 || p.micWrite == nil || p.micWrite(unsafe.Pointer(&data[0]), int32(len(data))) != 0 {
		return errors.New("AnyRemote Mic 不可用，请检查 Mac 音频设备")
	}
	return nil
}
func (p *darwinProvider) CloseMicrophone() {
	if p.micClose != nil {
		p.micClose()
	}
}
