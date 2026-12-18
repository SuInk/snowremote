package platform

import (
	"context"

	"anyremote/internal/protocol"
)

// PermissionStatus reports OS-level capture and input injection permissions.
type PermissionStatus struct {
	HasGUI          bool
	ScreenRecording bool
	Accessibility   bool
}

// ScreenLockStatus reports whether the host OS session is currently screen-locked and supports remote unlock.
type ScreenLockStatus struct {
	CanUnlock    bool
	ScreenLocked bool
	LoginUser    string
}

// StreamOptions configures per-window real-time frame capture.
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
}

// DisplayFitter is a StreamController of a whole display that can change the shape of the virtual
// screen it shows the display through (StreamOptions.FitWidth), as the device turns.
// PrivacyCurtain is a Provider that can cover the computer's own screens, leaving the covering
// out of whole-display streams (隐私屏保).
type PrivacyCurtain interface {
	SetPrivacyCurtain(on bool)
}

type DisplayFitter interface {
	SetDisplayFit(width, height int)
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
}

// StreamController allows live dynamic FPS/quality/cursor adjustments without restarting capture.
type StreamController interface {
	Update(opts StreamOptions)
}

// FileClipboard is a Provider that can put files on the clipboard, for pasting into a window.
type FileClipboard interface {
	WriteClipboardFiles(paths []string) error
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

// FocusInspector is a Provider that can tell whether a point of a window (rx, ry: 0–1) is a text box.
type FocusInspector interface {
	TextInputAt(windowID uint32, rx, ry float64) (editable, known bool)
}

// AIStatusInspector is a Provider that can tell what an AI app's window is doing.
type AIStatusInspector interface {
	AIStatus(windowID uint32) protocol.AIStatus
}

// Provider abstracts OS-specific window enumeration, per-window capture, clipboard, and input injection.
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
// AnyRemote's own). StartAudio calls onPacket until ctx ends.
type AudioCapturer interface {
	StartAudio(ctx context.Context, onPacket func(AudioPacket)) error
}

// AgentScreenSize is the agent screen's size in points unless asked otherwise.
const (
	AgentScreenWidth  = 1440
	AgentScreenHeight = 900
)

// AgentHit is what one of the agent's actions reached, and how.
type AgentHit struct {
	WindowID uint32 `json:"window_id,omitempty"`
	PID      int    `json:"pid,omitempty"`
	App      string `json:"app,omitempty"`
	// Via is how it was done: AXPress, AXOpen, AXSelected, AXShowMenu, AXFocused, AXSelectedText
	// (Accessibility, which works with the app in the background); postToPid (events for the app's
	// process only, which many apps ignore while in the background); borrowCursor (the real cursor
	// went there for the click and straight back); borrowFocus (the app was made active for a key
	// and the person's app got the focus straight back). "+" joins two.
	Via string `json:"via,omitempty"`
	// Element names what Accessibility found under the point, e.g. 「AXLink “Learn more”」.
	Element string `json:"element,omitempty"`
	// Done is false when an Accessibility action was refused.
	Done *bool `json:"done,omitempty"`
	// Confirmed is whether typed text was read back in the text box (AXSelectedText only).
	Confirmed *bool `json:"confirmed,omitempty"`
	// OpenApp: windows moved onto the agent screen; whether the new window ended up in front there,
	// and whether that took making the app active for a moment.
	Moved         int  `json:"moved,omitempty"`
	OnTop         bool `json:"on_top,omitempty"`
	BorrowedFocus bool `json:"borrowed_focus,omitempty"`
	// CloseWindow and QuitApp.
	Title  string `json:"title,omitempty"`
	Closed bool   `json:"closed,omitempty"`
	Quit   bool   `json:"quit,omitempty"`
	// Reused: open_app found the app's window already on the agent screen and only raised it.
	Reused bool `json:"reused,omitempty"`
}

// AgentWindow is a window on the agent screen, in points from its top-left corner.
type AgentWindow struct {
	WindowID uint32 `json:"window_id"`
	PID      int    `json:"pid"`
	App      string `json:"app"`
	Title    string `json:"title"`
	X        int    `json:"x"`
	Y        int    `json:"y"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

// AgentScreen is a Provider that can give an AI agent a screen of its own: a virtual display
// extending the desktop, whose mouse and keyboard events go to the app under the point only, so the
// person's own cursor and focus don't move. Coordinates are points from the screen's top-left.
type AgentScreen interface {
	// StartAgentScreen makes the screen (if it isn't there) and returns its display stream ID
	// (protocol.DisplayStreamFlag set).
	StartAgentScreen(width, height int) (uint32, error)
	StopAgentScreen()
	// AgentScreenID is the screen's display stream ID, 0 when it is off.
	AgentScreenID() uint32
	AgentScreenshot(maxWidth int) (jpeg []byte, width, height int, err error)
	// AgentClick clicks through Accessibility when there is a control at the point, else with
	// events for the window's process; borrow borrows the real cursor for the click instead.
	AgentClick(x, y float64, button, clicks int, borrow bool) (AgentHit, error)
	AgentScroll(x, y float64, dx, dy int) (AgentHit, error)
	// AgentKey sends a key to the agent's app; borrow makes the app active for the key.
	AgentKey(key string, mods []string, borrow bool) (AgentHit, error)
	AgentType(text string) (AgentHit, error)
	AgentOpenApp(name string) (AgentHit, error)
	AgentWindows() ([]AgentWindow, error)
	AgentCloseWindow(windowID uint32) (AgentHit, error)
	AgentQuitApp(name string) (AgentHit, error)
}
