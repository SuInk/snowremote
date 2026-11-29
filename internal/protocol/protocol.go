package protocol

import (
	"encoding/binary"
	"encoding/json"
	"errors"
)

const (
	ProtocolVersion = "2.0.0"
	DefaultPort     = 7890
	BonjourType     = "_anyremote._tcp" // the Bonjour service hosts register, for iPhones to find
)

// MessageType enumerates control and signaling messages exchanged between Client and Host.
type MessageType string

const (
	MsgHello          MessageType = "hello"
	MsgHelloChallenge MessageType = "hello_challenge"
	MsgHelloAuth      MessageType = "hello_auth"
	MsgHelloAck       MessageType = "hello_ack"
	MsgError          MessageType = "error"
	MsgPing           MessageType = "ping"
	MsgPong           MessageType = "pong"

	// App & Window Discovery / Lifecycle
	MsgListState         MessageType = "list_state"
	MsgStateSnapshot     MessageType = "state_snapshot"
	MsgLaunchApp         MessageType = "launch_app"
	MsgFocusWindow       MessageType = "focus_window"
	MsgResizeWindow      MessageType = "resize_window"
	MsgRestoreWindows    MessageType = "restore_windows"
	MsgWindowPopupNotice MessageType = "window_popup_notice"
	MsgGetThumbnails     MessageType = "get_thumbnails"
	MsgWindowThumbnail   MessageType = "window_thumbnail"
	MsgGetAppIcons       MessageType = "get_app_icons"
	MsgAppIcon           MessageType = "app_icon"

	// Per-App Graphical Stream Control & Input
	MsgStartWindowStream  MessageType = "start_window_stream"
	MsgUpdateWindowStream MessageType = "update_window_stream"
	MsgStopWindowStream   MessageType = "stop_window_stream"
	MsgFrameAck           MessageType = "frame_ack"
	MsgStreamStats        MessageType = "stream_stats"
	MsgInputEvent         MessageType = "input_event"
	MsgTextFocus          MessageType = "text_focus"
	MsgKeyframeRequest    MessageType = "keyframe_request"
	MsgClipboardSync      MessageType = "clipboard_sync"
	MsgUnlockHost         MessageType = "unlock_host"
	MsgUnlockHostResult   MessageType = "unlock_host_result"

	// Headless CLI / Persistent PTY Sessions
	MsgTermCreate MessageType = "term_create"
	MsgTermAttach MessageType = "term_attach"
	MsgTermDetach MessageType = "term_detach"
	MsgTermInput  MessageType = "term_input"
	MsgTermOutput MessageType = "term_output"
	MsgTermResize MessageType = "term_resize"
	MsgTermKill   MessageType = "term_kill"
	MsgTermExit   MessageType = "term_exit"

	// WebRTC Signaling (SDP + Trickle ICE)
	MsgWebRTCOffer     MessageType = "webrtc_offer"
	MsgWebRTCAnswer    MessageType = "webrtc_answer"
	MsgWebRTCCandidate MessageType = "webrtc_candidate"
)

// Envelope wraps JSON control messages over WebSocket or WebRTC control DataChannel.
type Envelope struct {
	Type      MessageType     `json:"type"`
	RequestID string          `json:"request_id,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

func NewEnvelope(msgType MessageType, reqID string, payload any) (Envelope, error) {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return Envelope{}, err
		}
		raw = b
	}
	return Envelope{
		Type:      msgType,
		RequestID: reqID,
		Payload:   raw,
	}, nil
}

// HostInfo describes the remote machine's capabilities and OS permission state.
type HostInfo struct {
	HostID                 string   `json:"host_id"`
	Hostname               string   `json:"hostname"`
	OS                     string   `json:"os"`
	Arch                   string   `json:"arch"`
	Version                string   `json:"version"`
	HasGUI                 bool     `json:"has_gui"`
	ScreenRecordingGranted bool     `json:"screen_recording_granted"`
	AccessibilityGranted   bool     `json:"accessibility_granted"`
	ScreenLocked           bool     `json:"screen_locked"`
	CanUnlock              bool     `json:"can_unlock"`
	LoginUser              string   `json:"login_user,omitempty"`
	UnlockPublicKey        string   `json:"unlock_public_key,omitempty"`
	ResizedWindows         int      `json:"resized_windows,omitempty"`
	Addresses              []string `json:"addresses,omitempty"`
	Port                   int      `json:"port"`
}

type Rect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// WindowInfo represents a single desktop window belonging to an app.
type WindowInfo struct {
	WindowID       uint32 `json:"window_id"`
	PID            int    `json:"pid"`
	AppID          string `json:"app_id"`
	AppName        string `json:"app_name"`
	BundleID       string `json:"bundle_id,omitempty"`
	AppPath        string `json:"app_path,omitempty"`
	Title          string `json:"title"`
	Bounds         Rect   `json:"bounds"`
	OriginalBounds *Rect  `json:"original_bounds,omitempty"`
	Minimized      bool   `json:"minimized"`
	Focused        bool   `json:"focused"`
	IsPopup        bool   `json:"is_popup"`
	Layer          int    `json:"layer"`
	// AIStatus is what an AI coding app's window is doing, when the host can tell.
	AIStatus AIStatus `json:"ai_status,omitempty"`
}

// AIStatus is what an AI coding app is doing.
type AIStatus string

const (
	AIWorking  AIStatus = "working"  // generating or running tools
	AIApproval AIStatus = "approval" // waiting for the user to allow or deny something
	AIIdle     AIStatus = "idle"     // done, waiting for the next message
)

// AppCategory distinguishes first-class AI coding presets from generic desktop apps.
type AppCategory string

const (
	CategoryAICoding AppCategory = "ai_coding"
	CategoryTerminal AppCategory = "terminal"
	CategoryGeneral  AppCategory = "general"
)

// AppEntry describes an application (GUI and/or CLI) available on the Host.
type AppEntry struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Subtitle     string       `json:"subtitle,omitempty"`
	Category     AppCategory  `json:"category"`
	BundleID     string       `json:"bundle_id,omitempty"`
	AppPath      string       `json:"app_path,omitempty"`
	CLIPath      string       `json:"cli_path,omitempty"`
	InstalledGUI bool         `json:"installed_gui"`
	InstalledCLI bool         `json:"installed_cli"`
	RunningGUI   bool         `json:"running_gui"`
	Windows      []WindowInfo `json:"windows,omitempty"`
}

// TermSessionInfo describes a persistent headless PTY session managed by anyremoted.
type TermSessionInfo struct {
	SessionID string `json:"session_id"`
	PresetID  string `json:"preset_id,omitempty"`
	Title     string `json:"title"`
	Command   string `json:"command"`
	Cwd       string `json:"cwd"`
	Cols      uint16 `json:"cols"`
	Rows      uint16 `json:"rows"`
	Running   bool   `json:"running"`
	ExitCode  int    `json:"exit_code"`
	CreatedAt int64  `json:"created_at"`
	Clients   int    `json:"clients"`
	// AIStatus is what an AI agent running in the terminal is doing, read from its screen.
	AIStatus AIStatus `json:"ai_status,omitempty"`
}

// StateSnapshot returns the full inventory of GUI apps/windows and CLI sessions.
type StateSnapshot struct {
	Host     HostInfo          `json:"host"`
	Apps     []AppEntry        `json:"apps"`
	Sessions []TermSessionInfo `json:"sessions"`
}

// Authentication Handshake Payloads
type HelloRequest struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	PublicKey  string `json:"public_key"` // base64 Ed25519 public key
	Version    string `json:"version"`
	// KexPublicKey is the client's ephemeral X25519 key for the end-to-end channel (securechan).
	KexPublicKey string `json:"kex_public_key"`
}

type HelloChallenge struct {
	Nonce       string   `json:"nonce"` // base64 random challenge
	RequiresPIN bool     `json:"requires_pin"`
	Host        HostInfo `json:"host"`
	// HostPublicKey is the host's Ed25519 identity key; Host.HostID must be its fingerprint.
	HostPublicKey string `json:"host_public_key"`
	// KexPublicKey is the host's ephemeral X25519 key for the end-to-end channel.
	KexPublicKey string `json:"kex_public_key"`
	// HostSignature is the host's Ed25519 signature over the securechan transcript hash.
	HostSignature string `json:"host_signature"`
}

// Every message after HelloChallenge, HelloAuth included, travels sealed by securechan.

type HelloAuth struct {
	Signature string `json:"signature"` // base64 Ed25519 signature over the securechan transcript hash
	PIN       string `json:"pin,omitempty"`
}

type HelloAck struct {
	Trusted  bool          `json:"trusted"`
	Snapshot StateSnapshot `json:"snapshot"`
}

// ErrCodeSelfConnect is the error a host answers a client that has the host's own identity: a device
// cannot connect to and control itself.
const ErrCodeSelfConnect = "self_connect"

type ErrorPayload struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// App & Window Action Payloads
type LaunchAppRequest struct {
	AppID         string   `json:"app_id"`
	WorkspacePath string   `json:"workspace_path,omitempty"`
	Args          []string `json:"args,omitempty"`
}

// GetThumbnailsRequest asks for a small still of each listed window; each one comes back as its own
// MsgWindowThumbnail, in the order the host captures them.
type GetThumbnailsRequest struct {
	WindowIDs []uint32 `json:"window_ids"`
	MaxWidth  int      `json:"max_width"`
}

// GetAppIconsRequest asks for the icons of apps in the snapshot, by app ID, about size pixels square.
type GetAppIconsRequest struct {
	AppIDs []string `json:"app_ids"`
	Size   int      `json:"size"`
}

// AppIcon is one app's icon as PNG. Hosts that have no icons don't answer.
// StreamStats is how the picture is doing, sent about once a second while streaming.
type StreamStats struct {
	FPS        float64 `json:"fps"`          // frames sent per second
	KBPerFrame float64 `json:"kb_per_frame"` // average JPEG size
	DeliveryMs float64 `json:"delivery_ms"`  // from sending a frame to the phone saying it arrived
	Width      uint32  `json:"width"`        // pixels
	Height     uint32  `json:"height"`
	Direct     bool    `json:"direct"` // sent over the direct (WebRTC) channel
}

// TextFocus tells the phone, after a click, whether it landed in a text box, so the phone can
// bring up its keyboard.
type TextFocus struct {
	WindowID uint32 `json:"window_id"`
	Editable bool   `json:"editable"`
}

type AppIcon struct {
	AppID string `json:"app_id"`
	PNG   []byte `json:"png"`
}

// WindowThumbnail is one window's still image as JPEG.
type WindowThumbnail struct {
	WindowID uint32 `json:"window_id"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	JPEG     []byte `json:"jpeg"`
}

type FocusWindowRequest struct {
	WindowID uint32 `json:"window_id"`
}

type ResizeWindowRequest struct {
	WindowID uint32  `json:"window_id"`
	Width    float64 `json:"width"`
	Height   float64 `json:"height"`
}

// RestoreWindowsRequest restores one window (WindowID > 0) or all mobile-resized desktop windows (WindowID == 0).
type RestoreWindowsRequest struct {
	WindowID uint32 `json:"window_id,omitempty"`
}

type WindowPopupNotice struct {
	ParentWindowID uint32     `json:"parent_window_id"`
	PopupWindow    WindowInfo `json:"popup_window"`
}

type PingPayload struct {
	ClientTimeMs int64 `json:"client_time_ms"`
}

type ClipboardPayload struct {
	Text string `json:"text"`
}

// UnlockHostRequest carries an X25519+AES-256-GCM end-to-end encrypted macOS account password
// from the controlling client to wake and unlock the remote Mac lock screen.
type UnlockHostRequest struct {
	EphemeralPubKey string `json:"ephemeral_pub_key,omitempty"`
	Nonce           string `json:"nonce,omitempty"`
	Ciphertext      string `json:"ciphertext,omitempty"`
	VerifyOnly      bool   `json:"verify_only,omitempty"`
}

// UnlockHostResult reports the outcome of a remote Mac wake/unlock or password verification request.
type UnlockHostResult struct {
	Success      bool   `json:"success"`
	ScreenLocked bool   `json:"screen_locked"`
	Verified     bool   `json:"verified"`
	Message      string `json:"message,omitempty"`
}

// Stream Control Payloads
type StartWindowStreamRequest struct {
	WindowID    uint32 `json:"window_id"`
	MaxFPS      int    `json:"max_fps"`
	MaxWidth    int    `json:"max_width"`
	Quality     int    `json:"quality"` // 1..100
	ShowCursor  bool   `json:"show_cursor"`
	AdaptiveABR bool   `json:"adaptive_abr"`
	PreferRTC   bool   `json:"prefer_rtc"`
	Codec       string `json:"codec,omitempty"` // "hevc444", "hevc" or "h264" for video; empty: JPEG pictures
}

// KeyframeRequest asks for an H.264 keyframe: the phone lost a picture and can't decode the next
// until one comes.
type KeyframeRequest struct {
	WindowID uint32 `json:"window_id"`
}

// H264IsKeyframe says whether Annex-B data holds an IDR picture (NAL type 5).
func H264IsKeyframe(b []byte) bool {
	for i := 0; i+3 < len(b); i++ {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 {
			switch b[i+3] & 0x1f {
			case 5:
				return true
			case 1:
				return false
			}
			i += 2
		}
	}
	return false
}

// FrameAckPayload acknowledges receipt of a video frame so the Host can pace
// TCP/WebSocket in-flight frames (zero bufferbloat) and drive Adaptive Bitrate (ABR).
type FrameAckPayload struct {
	WindowID   uint32 `json:"window_id"`
	FrameSeq   uint32 `json:"frame_seq"`
	SentTsUs   uint64 `json:"sent_ts_us"`
	ByteLength int    `json:"byte_length"`
}

// InputEventKind represents mouse, keyboard, shortcut, or mobile IME text bridge events.
type InputEventKind string

const (
	InputMouseMove   InputEventKind = "mouse_move"
	InputMouseDrag   InputEventKind = "mouse_drag"
	InputMouseDown   InputEventKind = "mouse_down"
	InputMouseUp     InputEventKind = "mouse_up"
	InputMouseScroll InputEventKind = "mouse_scroll"
	InputKeyDown     InputEventKind = "key_down"
	InputKeyUp       InputEventKind = "key_up"
	InputKeyShortcut InputEventKind = "key_shortcut"
	InputIMEText     InputEventKind = "ime_text"
)

type SubmitAction string

const (
	SubmitNone     SubmitAction = ""
	SubmitEnter    SubmitAction = "enter"
	SubmitCmdEnter SubmitAction = "cmd_enter"
)

// InputEvent uses normalized window-relative coordinates (RX, RY in [0.0, 1.0])
// so mobile and resized viewports map cleanly onto the target desktop window.
type InputEvent struct {
	WindowID   uint32         `json:"window_id"`
	Kind       InputEventKind `json:"kind"`
	RX         float64        `json:"rx,omitempty"`
	RY         float64        `json:"ry,omitempty"`
	Button     int            `json:"button,omitempty"` // 0=left, 1=right, 2=middle
	ClickCount int            `json:"click_count,omitempty"`
	DeltaX     float64        `json:"delta_x,omitempty"`
	DeltaY     float64        `json:"delta_y,omitempty"`
	KeyCode    uint16         `json:"key_code,omitempty"`
	Key        string         `json:"key,omitempty"` // e.g. "enter", "escape", "tab", "k", "up"
	Repeat     bool           `json:"repeat,omitempty"`
	Modifiers  []string       `json:"modifiers,omitempty"` // "cmd", "ctrl", "alt", "shift"
	Text       string         `json:"text,omitempty"`      // UTF-8 text from mobile native keyboard / voice
	Submit     SubmitAction   `json:"submit,omitempty"`
}

// Terminal Session Payloads
type TermCreateRequest struct {
	PresetID string   `json:"preset_id,omitempty"` // "claude", "codex", "agy", "shell"
	Title    string   `json:"title,omitempty"`
	Command  string   `json:"command,omitempty"`
	Args     []string `json:"args,omitempty"`
	Cwd      string   `json:"cwd,omitempty"`
	Cols     uint16   `json:"cols"`
	Rows     uint16   `json:"rows"`
}

type TermAttachRequest struct {
	SessionID string `json:"session_id"`
	Cols      uint16 `json:"cols"`
	Rows      uint16 `json:"rows"`
}

type TermDetachRequest struct {
	SessionID string `json:"session_id"`
}

type TermDataPayload struct {
	SessionID string `json:"session_id"`
	Data      []byte `json:"data"`
}

type TermResizeRequest struct {
	SessionID string `json:"session_id"`
	Cols      uint16 `json:"cols"`
	Rows      uint16 `json:"rows"`
}

type TermKillRequest struct {
	SessionID string `json:"session_id"`
}

type TermExitNotice struct {
	SessionID string `json:"session_id"`
	ExitCode  int    `json:"exit_code"`
}

// WebRTC Signaling Payloads
type WebRTCSDPPayload struct {
	SDP  string `json:"sdp"`
	Type string `json:"type"`
}

type WebRTCCandidatePayload struct {
	Candidate     string  `json:"candidate"`
	SDPMid        *string `json:"sdpMid,omitempty"`
	SDPMLineIndex *uint16 `json:"sdpMLineIndex,omitempty"`
}

// BinaryVideoFrame encodes a low-latency video/window frame over binary WebRTC DataChannel or WS.
// Layout (29 bytes header + payload):
//
//	[0..3]   Magic "ARVF"
//	[4]      Codec (1 = JPEG, 2 = H264 Annex-B, 3 = RawBGRA)
//	[5..8]   WindowID (uint32 BE)
//	[9..12]  Width (uint32 BE, pixel width)
//	[13..16] Height (uint32 BE, pixel height)
//	[17..24] TimestampUs (uint64 BE)
//	[25..28] FrameSeq (uint32 BE)
//	[29..]   Encoded payload bytes
const (
	FrameMagic       = "ARVF"
	FrameHeaderBytes = 29

	CodecJPEG    uint8 = 1
	CodecH264    uint8 = 2
	CodecRawBGRA uint8 = 3
	CodecHEVC    uint8 = 4
	// CodecHEVC444 is only asked for (HEVC with full colour detail); frames come as CodecHEVC.
	CodecHEVC444 uint8 = 5
)

// IsVideo says whether codec is a video codec (each picture builds on the last), not still pictures.
func IsVideo(codec uint8) bool { return codec == CodecH264 || codec == CodecHEVC }

// VideoIsKeyframe says whether Annex-B data of codec holds a picture decodable on its own.
func VideoIsKeyframe(codec uint8, b []byte) bool {
	if codec == CodecHEVC {
		for i := 0; i+3 < len(b); i++ {
			if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 {
				t := (b[i+3] >> 1) & 0x3f
				if t >= 16 && t <= 21 { // IRAP: BLA, IDR, CRA
					return true
				}
				if t < 16 {
					return false
				}
				i += 2
			}
		}
		return false
	}
	return H264IsKeyframe(b)
}

type VideoFrame struct {
	Codec       uint8
	WindowID    uint32
	Width       uint32
	Height      uint32
	TimestampUs uint64
	FrameSeq    uint32
	Data        []byte
}

func EncodeVideoFrame(f VideoFrame) []byte {
	buf := make([]byte, FrameHeaderBytes+len(f.Data))
	copy(buf[0:4], FrameMagic)
	buf[4] = f.Codec
	binary.BigEndian.PutUint32(buf[5:9], f.WindowID)
	binary.BigEndian.PutUint32(buf[9:13], f.Width)
	binary.BigEndian.PutUint32(buf[13:17], f.Height)
	binary.BigEndian.PutUint64(buf[17:25], f.TimestampUs)
	binary.BigEndian.PutUint32(buf[25:29], f.FrameSeq)
	copy(buf[FrameHeaderBytes:], f.Data)
	return buf
}

func DecodeVideoFrame(buf []byte) (VideoFrame, error) {
	if len(buf) < FrameHeaderBytes || string(buf[0:4]) != FrameMagic {
		return VideoFrame{}, errors.New("invalid video frame header")
	}
	return VideoFrame{
		Codec:       buf[4],
		WindowID:    binary.BigEndian.Uint32(buf[5:9]),
		Width:       binary.BigEndian.Uint32(buf[9:13]),
		Height:      binary.BigEndian.Uint32(buf[13:17]),
		TimestampUs: binary.BigEndian.Uint64(buf[17:25]),
		FrameSeq:    binary.BigEndian.Uint32(buf[25:29]),
		Data:        buf[FrameHeaderBytes:],
	}, nil
}
