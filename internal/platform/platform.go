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
