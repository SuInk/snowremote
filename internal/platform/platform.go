package platform

import (
	"context"
	"errors"
	"runtime"
	"time"

	"anyremote/internal/protocol"
)

// ErrViewerStopped marks a deliberate end of capture, as opposed to a lost connection or restart.
var ErrViewerStopped = errors.New("viewer stopped capture")

// ErrViewerAway marks capture paused because the viewer app moved to the background.
var ErrViewerAway = errors.New("viewer went to background")

// SkydiveController targets the dedicated Skydive composer, independent of desktop focus.
type SkydiveController interface {
	HasSkydive() bool
	Skydive(action, text string) error
}

// PermissionStatus reports OS-level capture and input injection permissions.
type PermissionStatus struct {
	HasGUI          bool
	ScreenRecording bool
	Accessibility   bool
}

// ScreenLockStatus reports whether the host OS session is currently screen-locked and supports remote unlock.
type ScreenLockStatus struct {
	CanUnlock           bool
	ScreenLocked        bool
	SessionDisconnected bool   // Windows session has no attached desktop, even with the admin helper
	SessionGeneration   uint64 // changes when Windows switches between RDP and the console
	Secure              bool   // Windows' lock screen or prompt is up, also when it can be used (then not ScreenLocked)
	LoginUser           string
}

// StreamOptions configures per-window real-time frame capture.
// MaxStreamFPS is the most pictures a second any computer sends, however fast its screen is.
const MaxStreamFPS = 144

type StreamOptions struct {
	WindowID   uint32
	MaxFPS     int
	MaxWidth   int
	Quality    int // 1..100
	ShowCursor bool
	Codec      uint8 // protocol.CodecHEVC or CodecH264 for video; anything else is JPEG pictures
	// FitWidth and FitHeight, for a whole display, are the viewing device's screen in points: the
	// display is shown through a virtual screen of that shape (PhoneScreenSize). Zero: as it is.
	FitWidth  int
	FitHeight int
	FitExact  bool // FitWidth × FitHeight is that screen's own size (ExactScreenSize)
	// ScreenHz is how often that virtual screen should refresh; zero: 60 times a second.
	ScreenHz int
	// Boost: the network to the device has room for a much higher bitrate.
	Boost bool
}

// DisplayFitter is a StreamController of a whole display that can change the shape of the virtual
// screen it shows the display through (StreamOptions.FitWidth), as the device turns.
// PrivacyCurtain is a Provider that can cover the computer's own screens, leaving the covering
// out of whole-display streams (隐私屏保).
type PrivacyCurtain interface {
	SetPrivacyCurtain(on bool)
	// SetPrivacyLook changes what the covering shows, at once if it is up.
	SetPrivacyLook(look CurtainLook)
}

// InteractiveCurtain covers a desktop until the last viewer leaves or the local
// user dismisses it. On failure the host must notify viewers instead of claiming success.
type InteractiveCurtain interface {
	PrivacyAvailable() bool
	ShowPrivacyCurtain(onExit func()) error
	HidePrivacyCurtain()
}

// CurtainStyle is what a privacy curtain shows behind its words.
type CurtainStyle string

const (
	CurtainUpdating CurtainStyle = "" // a screen like a system update's, with its own words
	CurtainBlack    CurtainStyle = "black"
	CurtainPicture  CurtainStyle = "picture"
)

// CurtainLook is how a privacy curtain looks. SnowRemote's mark is on it whatever the look.
type CurtainLook struct {
	Style   CurtainStyle
	Text    string // words in the middle, for CurtainBlack and CurtainPicture; "": none
	Picture string // the file CurtainPicture shows; one that can't be read shows as black
}

// PhoneScreenReadier is a Provider that tells whether the phone-shaped screen of a display (a stream
// with FitWidth and FitHeight) is there already. When it isn't, starting such a stream takes seconds.
type PhoneScreenReadier interface {
	PhoneScreenReady(windowID uint32) bool
}

// Keep a fitted display briefly across transport loss or capture replacement,
// and longer while a mobile viewer is temporarily in the background.
const (
	displayReconnectGrace = 10 * time.Second
	displayAwayGrace      = 5 * time.Minute
)

func displayGraceFor(cause error) (time.Duration, bool) {
	switch cause {
	case ErrViewerStopped:
		return 0, true
	case ErrViewerAway:
		return displayAwayGrace, false
	default:
		return displayReconnectGrace, false
	}
}

type DisplayFitter interface {
	SetDisplayFit(width, height int, exact bool)
}

// Phone-shaped screens are this many points across their short side: narrow enough to have the
// phone's shape, wide enough for the Mac's menu bar and most apps' smallest windows.
const (
	phoneScreenShort = 600
	phoneScreenLong  = 1600 // at most, so a very tall shape stays within the virtual screen's pixels
)

// PhoneScreenSize is the virtual screen, in points, for a device whose screen is width × height
// points: the device's shape, its short side phoneScreenShort points, both sides even. Zero for a
// size that isn't one.
func PhoneScreenSize(width, height int) (int, int) {
	if width <= 0 || height <= 0 {
		return 0, 0
	}
	short, long := width, height
	if short > long {
		short, long = long, short
	}
	l := int(float64(phoneScreenShort)*float64(long)/float64(short) + 0.5)
	l = min(phoneScreenLong, max(phoneScreenShort, l)) &^ 1
	if width <= height {
		return phoneScreenShort, l
	}
	return l, phoneScreenShort
}

// Limits of a virtual screen of a size picked by the user, in points. The long one is half the
// pixels a virtual screen can have (PhoneScreen.maxPixels), for two pixels a point.
const (
	exactScreenMin = 560 // half the pixels a phone has across, for a picture that needn't be scaled there
	exactScreenMax = 1920
)

// ExactScreenSize is the virtual screen, in points, for a resolution picked by the user: that size,
// within what the screen can be, both sides even. Zero for a size that isn't one.
func ExactScreenSize(width, height int) (int, int) {
	if width <= 0 || height <= 0 {
		return 0, 0
	}
	side := func(v int) int { return min(exactScreenMax, max(exactScreenMin, v)) &^ 1 }
	return side(width), side(height)
}

// FitScreenSize is the virtual screen for a fit: exactly that size, or a phone's of that shape.
func FitScreenSize(width, height int, exact bool) (int, int) {
	if exact {
		return ExactScreenSize(width, height)
	}
	return PhoneScreenSize(width, height)
}

// CapturedFrame holds an encoded window frame captured from an individual app window.
type CapturedFrame struct {
	Seq         uint64
	WindowID    uint32
	Width       uint32
	Height      uint32
	TimestampUs uint64
	Codec       uint8 // protocol.CodecJPEG or protocol.CodecH264
	Keyframe    bool  // H.264: decodable on its own
	Data        []byte
	Made        PictureMaker
}

// PictureMaker is what made a picture, where that can change from one to the next (Windows).
type PictureMaker struct {
	Capture string // what took it; "" is the CaptureNamer's
	Encoder string // the video encoder's name, as people know it
	OnCard  bool   // it is the graphics card's
}

// CaptureNamer is a Provider that tells what it takes the pictures of the screen with.
type CaptureNamer interface {
	CaptureName() string
}

// StreamController allows live dynamic FPS/quality/cursor adjustments without restarting capture.
type StreamController interface {
	Update(opts StreamOptions)
}

// CaptureWaiter is a StreamController whose capture ends asynchronously. After cancellation,
// CaptureDone closes once the capture has released the display for the next stream.
type CaptureWaiter interface {
	CaptureDone() <-chan struct{}
}

// FileClipboard is a Provider that can put files on the clipboard, for pasting into a window.
type FileClipboard interface {
	WriteClipboardFiles(paths []string) error
}

// ImageClipboard is a Provider that can read and write PNG images on the system clipboard.
type ImageClipboard interface {
	ReadClipboardImage(lastChange int64) (pngData []byte, newChange int64, changed bool)
	WriteClipboardImage(pngData []byte) error
}

// KeyframeRequester is a StreamController of an H.264 stream that can send a keyframe on demand,
// after a picture was lost.
type KeyframeRequester interface {
	RequestKeyframe()
}

// H264Encoder turns BGRA pictures into H.264 or HEVC (Annex-B; codec asks, the result says which),
// for pictures that don't come from a window.
type H264Encoder interface {
	Encode(bgra []byte, width, height, stride, quality, fps int, forceKey bool, codec uint8) (data []byte, key bool, outCodec uint8, err error)
	Close()
}

// ServiceAdvertiser is a Provider that can register a Bonjour service, which iPhones find without
// the multicast entitlement UDP broadcast needs. stop takes the service away.
type ServiceAdvertiser interface {
	AdvertiseService(name, regtype string, port int, txt map[string]string) (stop func(), err error)
}

// AppIconProvider is a Provider that can draw an app's icon, as PNG about size pixels square.
type AppIconProvider interface {
	AppIcon(appPath string, size int) ([]byte, error)
}

// DisplayLister is a Provider that can stream whole displays (protocol.DisplayInfo).
type DisplayLister interface {
	ListDisplays() ([]protocol.DisplayInfo, error)
}

// InputBlocker is a Provider that can tell when the system keeps the input sent from reaching any
// window: the name of the window in front that is the reason, "" when there is none.
type InputBlocker interface {
	InputBlockedBy() string
}

// PointerShaper is a Provider that can tell what the mouse pointer looks like; ok is false when it
// can't now (hidden, or the screen is locked). It is asked many times a second.
type PointerShaper interface {
	PointerShape() (shape protocol.PointerShape, ok bool)
}

// FocusInspector is a Provider that can tell whether a point of a window (rx, ry: 0–1) is a text box.
type FocusInspector interface {
	TextInputAt(windowID uint32, rx, ry float64) (editable, known bool)
}

// TypingTarget is what typing into a window would go into.
type TypingTarget int

const (
	TypingUnknown  TypingTarget = iota // the app doesn't say
	TypingTextBox                      // a text box
	TypingPassword                     // a password box
	TypingNowhere                      // no text box has the focus: keys would be commands
)

// TypingInspector is a Provider that can tell where typing into a window (or a display: whatever
// is in front) goes.
type TypingInspector interface {
	TypingTarget(windowID uint32) TypingTarget
}

// AIStatusInspector is a Provider that can tell what an AI app's window is doing.
type AIStatusInspector interface {
	AIStatus(windowID uint32) protocol.AIStatus
}

// Provider abstracts OS-specific window enumeration, per-window capture, clipboard, and input injection.
// PowerController is a Provider that can lock, sleep, restart or shut down the computer
// (protocol.Power* actions).
type PowerController interface {
	PowerActions() []string
	Power(action string) error
}

type Provider interface {
	Permissions() PermissionStatus
	RequestPermissions()
	LockStatus() ScreenLockStatus
	UnlockScreen(password string, verifyOnly bool) (verified bool, err error)
	SetPreventSleep(enable bool) error
	ListWindows() ([]protocol.WindowInfo, error)
	FocusWindow(windowID uint32) error
	ResizeWindow(windowID uint32, width, height float64) error
	InjectInput(ev protocol.InputEvent) error
	// WindowThumbnail is one small still of a window as JPEG, at most maxWidth pixels wide.
	WindowThumbnail(windowID uint32, maxWidth int) (jpeg []byte, width, height int, err error)
	ReadClipboard(lastChange int64) (text string, newChange int64, changed bool)
	WriteClipboard(text string) error
	StartWindowStream(ctx context.Context, opts StreamOptions, onFrame func(CapturedFrame)) (StreamController, error)
	Close() error
}

// AudioPacket is one packet of the computer's sound: a raw AAC-LC access unit.
type AudioPacket struct {
	SampleRate  int
	Channels    int
	TimestampUs uint64
	Data        []byte
}

// AudioCapturer is a Provider that can send the computer's sound (what its speakers play, less
// SnowRemote's own). StartAudio calls onPacket until ctx ends.
type AudioCapturer interface {
	StartAudio(ctx context.Context, onPacket func(AudioPacket)) error
}

// SpaceSwitcher opens the overview (0, show desktop on X11) or steps left/right (-1/+1).
// SpaceCount counts virtual desktops independently of monitors. Return 1 if only
// the overview is known to work, or 0 if none of these actions are available.
type SpaceSwitcher interface {
	SpaceCount() int
	SwitchSpace(way int) error
}

// SpaceIndexer is an optional SpaceSwitcher extension that reports the 1-based index of the
// active virtual desktop and jumps directly to a 1-based desktop index.
type SpaceIndexer interface {
	CurrentSpace() int
	SwitchSpaceTo(index int) error
}

// SpaceNamer is an optional SpaceSwitcher extension returning a short human-readable note for each
// virtual desktop (e.g. frontmost apps on macOS, or user-configured desktop names on Windows/Linux).
type SpaceNamer interface {
	SpaceNames() []string
}

// InstalledApp is an app that can be opened, running or not.
type InstalledApp struct {
	BundleID string `json:"bundle_id"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	// Exe is the name its windows go by where apps have no bundle ID (Windows): the program's file
	// name without .exe. "" when that isn't known.
	Exe string `json:"-"`
}

// AppOpener is an AppLister whose apps are opened by it, rather than by bundle ID.
type AppOpener interface {
	OpenApp(a InstalledApp) error
}

// AppLister is a Provider that knows the computer's installed apps.
type AppLister interface {
	InstalledApps() ([]InstalledApp, error)
}

// Arranger is a Provider that tells while a display's phone-shaped screen is being made or its
// windows put in place: a tap then could land on something else than what the phone showed.
type Arranger interface {
	Arranging() bool
}

// Only Windows ships a live microphone sink. Tests can opt into a fake sink.
var OfferMicrophone = runtime.GOOS == "windows"

// WindowChecker is a Provider that can tell that a window was closed, or put away where it is on no
// screen and in no taskbar. One that is minimized or on another desktop isn't gone.
type WindowChecker interface {
	WindowGone(windowID uint32) bool
}

// WindowCloser is a Provider that closes a window as its own close button does: an app with something
// unsaved asks first, on the computer.
type WindowCloser interface {
	CloseWindow(windowID uint32) error
}

// WindowRestorer is an optional Provider extension that restores a window's native OS placement
// (such as maximized state on Windows) recorded before ResizeWindow shrunk it for mobile viewing.
type WindowRestorer interface {
	RestoreWindow(windowID uint32) bool
}

// MicrophoneOutput accepts live mono PCM only on the dedicated virtual device.
type MicrophoneOutput interface {
	OpenMicrophone(rate int) error
	WriteMicrophone(pcm []byte) error
	CloseMicrophone() // also with none open: the host does so as it starts
}
