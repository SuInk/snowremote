package protocol

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"anyremote/internal/devicechain"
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
	MsgFileChunk          MessageType = "file_chunk"
	MsgFileResult         MessageType = "file_result"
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

	// Port forwarding: a TCP connection on the phone carried to a port on the computer's loopback.
	MsgPortOpen   MessageType = "port_open"   // PortOpen, client to host
	MsgPortOpened MessageType = "port_opened" // PortOpened, host to client
	MsgPortData   MessageType = "port_data"   // PortData, both ways
	MsgPortAck    MessageType = "port_ack"    // PortAck, both ways: bytes the other side may send again
	MsgPortClose  MessageType = "port_close"  // PortClose, both ways

	// The agent screen (AgentState): a client turns it on or off and pauses or resumes the agent.
	MsgAgentControl MessageType = "agent_control" // AgentControlRequest, client to host
	MsgAgentState   MessageType = "agent_state"   // AgentState, host to client, whenever it changes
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
	HostID                 string `json:"host_id"`
	Hostname               string `json:"hostname"`
	OS                     string `json:"os"`
	Arch                   string `json:"arch"`
	Version                string `json:"version"`
	HasGUI                 bool   `json:"has_gui"`
	ScreenRecordingGranted bool   `json:"screen_recording_granted"`
	AccessibilityGranted   bool   `json:"accessibility_granted"`
	ScreenLocked           bool   `json:"screen_locked"`
	CanUnlock              bool   `json:"can_unlock"`
	LoginUser              string `json:"login_user,omitempty"`
	UnlockPublicKey        string `json:"unlock_public_key,omitempty"`
	// UnlockPQPublicKey is the computer's ML-KEM-768 key, mixed in next to UnlockPublicKey when a client
	// seals an unlock password (auth.EncryptUnlockPassword). Absent from older computers.
	UnlockPQPublicKey string   `json:"unlock_pq_public_key,omitempty"`
	UnlockEscrow      bool     `json:"unlock_escrow,omitempty"` // keeps unlock passwords itself (Keep / EscrowKey)
	ResizedWindows    int      `json:"resized_windows,omitempty"`
	Addresses         []string `json:"addresses,omitempty"`
	Port              int      `json:"port"`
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
	// Displays are the computer's screens, each streamable whole: start a window stream (and send
	// input) with DisplayID as the window ID.
	Displays []DisplayInfo `json:"displays,omitempty"`
	// Agent is the agent screen, on computers that have one.
	Agent *AgentState `json:"agent,omitempty"`
}

// AgentState is the agent screen: a screen of its own on the computer, where an AI agent (Claude
// Code, Codex) works through the computer's MCP tools while the person keeps theirs.
type AgentState struct {
	Available bool `json:"available"` // the computer can make one
	On        bool `json:"on"`
	// DisplayID is the screen to stream (a DisplayInfo.DisplayID, DisplayStreamFlag set) while On.
	DisplayID uint32 `json:"display_id,omitempty"`
	// Paused holds every agent tool call until resumed.
	Paused bool `json:"paused"`
	// Status is AIWorking while the agent is using the screen, AIIdle a while after its last call.
	Status AIStatus `json:"status,omitempty"`
	// LastAction says, in a few words, what the agent did last ("点击 (120, 300)").
	LastAction string `json:"last_action,omitempty"`
	// LastAt is when, Unix milliseconds.
	LastAt int64 `json:"last_at,omitempty"`
	// Waiting is how many tool calls are held by the pause.
	Waiting int `json:"waiting,omitempty"`
}

// AgentControlRequest asks the computer to do something to its agent screen. The host answers
// with MsgAgentState (or an error).
type AgentControlRequest struct {
	Action string `json:"action"` // AgentStart, AgentStop, AgentPause or AgentResume
}

const (
	AgentStart  = "start"
	AgentStop   = "stop"
	AgentPause  = "pause"
	AgentResume = "resume"
)

// DisplayStreamFlag marks a window ID that stands for a whole display (DisplayInfo.DisplayID).
const DisplayStreamFlag uint32 = 0x80000000

// IsDisplayStream reports whether a window ID is a whole display.
func IsDisplayStream(windowID uint32) bool { return windowID&DisplayStreamFlag != 0 }

// DisplayInfo is one of the computer's screens.
type DisplayInfo struct {
	DisplayID uint32 `json:"display_id"` // the ID to stream and send input to, DisplayStreamFlag set
	Name      string `json:"name"`
	Main      bool   `json:"main"`
	Bounds    Rect   `json:"bounds"` // global points
	// Agent marks the agent screen (AgentState).
	Agent bool `json:"agent,omitempty"`
}

// Authentication Handshake Payloads
type HelloRequest struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	PublicKey  string `json:"public_key"` // base64 Ed25519 public key
	Version    string `json:"version"`
	// KexPublicKey is the client's ephemeral X25519 key for the end-to-end channel (securechan).
	KexPublicKey string `json:"kex_public_key"`
	// PQKexPublicKey is the client's ML-KEM-768 encapsulation key; the channel is post-quantum when
	// the host answers with PQCiphertext.
	PQKexPublicKey string `json:"pq_kex_public_key,omitempty"`

	// The client's account device chain, if it holds one: the seq and hash of its last record. A
	// computer on the same account lets the client in without a pairing code when the client is active
	// on the chain the computer holds (auth/account_chain.go).
	ChainSeq  uint64 `json:"chain_seq,omitempty"`
	ChainHead string `json:"chain_head,omitempty"`
	// ChainTail is the records after the computer's last one, sent on a second try when the computer
	// asked for them (HelloChallenge.ChainWanted) and wanted a code. At most MaxChainTail.
	ChainTail []devicechain.Record `json:"chain_tail,omitempty"`
	// AskApproval asks a computer that doesn't trust this device yet to ask the person at it instead of
	// wanting a pairing code. HelloChallenge.Approval says whether it will.
	AskApproval bool `json:"ask_approval,omitempty"`
}

// MaxChainTail is the most chain records a hello may bring.
const MaxChainTail = 64

type HelloChallenge struct {
	Nonce       string   `json:"nonce"` // base64 random challenge
	RequiresPIN bool     `json:"requires_pin"`
	Host        HostInfo `json:"host"`
	// HostPublicKey is the host's Ed25519 identity key; Host.HostID must be its fingerprint.
	HostPublicKey string `json:"host_public_key"`
	// KexPublicKey is the host's ephemeral X25519 key for the end-to-end channel.
	KexPublicKey string `json:"kex_public_key"`
	// PQCiphertext is ML-KEM-768 encapsulated to the client's PQKexPublicKey.
	PQCiphertext string `json:"pq_ciphertext,omitempty"`
	// HostSignature is the host's Ed25519 signature over the securechan transcript hash.
	HostSignature string `json:"host_signature"`
	// ChainWanted means the client's chain is further along than the computer's: the client sends the
	// records after ChainSeq, in HelloAuth when no code is asked for, else by connecting again with them
	// in HelloRequest.ChainTail (the computer may be asking for a code only because it is behind).
	ChainWanted bool   `json:"chain_wanted,omitempty"`
	ChainSeq    uint64 `json:"chain_seq,omitempty"`
	// Approval answers HelloRequest.AskApproval: the computer will ask the person at it (who sees the
	// same auth.ApprovalCode the device shows) after HelloAuth, so no code goes into the channel key.
	// The HelloAck can take as long as that person does, up to PairingApprovalTimeout.
	Approval bool `json:"approval,omitempty"`
}

// PairingApprovalTimeout is how long a computer waits for its person to allow a device.
const PairingApprovalTimeout = 2 * time.Minute

// ErrCodePairingDenied is the error a computer answers when its person refused the device (or didn't
// answer in time).
const ErrCodePairingDenied = "pairing_denied"

// Every message after HelloChallenge, HelloAuth included, travels sealed by securechan.

type HelloAuth struct {
	Signature string `json:"signature"` // base64 Ed25519 signature over the securechan transcript hash
	PIN       string `json:"pin,omitempty"`
	// ChainTail answers HelloChallenge.ChainWanted when no code was asked for. At most MaxChainTail.
	ChainTail []devicechain.Record `json:"chain_tail,omitempty"`
}

type HelloAck struct {
	Trusted  bool          `json:"trusted"`
	Snapshot StateSnapshot `json:"snapshot"`
	// ICEServers are STUN/TURN servers the host's gateway lent it, credentials included, for this
	// client's WebRTC offer. They travel sealed, so only the two ends see the credentials.
	ICEServers []ICEServer `json:"ice_servers,omitempty"`
}

// ICEServer is one STUN or TURN server for WebRTC, as RTCIceServer.
type ICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// DefaultSTUN lists the public STUN servers both ends try after their gateway's own, so WebRTC can
// find each side's public address and connect directly. Several, because none is reachable
// everywhere: Google's is often blocked in mainland China, where Xiaomi's answers quickly.
func DefaultSTUN() []string {
	return []string{"stun:stun.miwifi.com:3478", "stun:stun.cloudflare.com:3478", "stun:stun.l.google.com:19302"}
}

// SafeICEServers keeps what a client may take from the computer it connects to: stun:, turn: and
// turns: URLs only (no other schemes), a few servers with a few URLs each, nothing oversized.
// A computer is trusted with the session, but its list still shouldn't make the phone send
// requests to arbitrary places or carry unbounded data.
func SafeICEServers(in []ICEServer) []ICEServer {
	const maxServers, maxURLs, maxLen = 4, 4, 256
	var out []ICEServer
	for _, s := range in {
		if len(out) == maxServers {
			break
		}
		if len(s.Username) > maxLen || len(s.Credential) > maxLen {
			continue
		}
		var urls []string
		for _, u := range s.URLs {
			low := strings.ToLower(u)
			if len(u) <= maxLen && len(urls) < maxURLs &&
				(strings.HasPrefix(low, "stun:") || strings.HasPrefix(low, "turn:") || strings.HasPrefix(low, "turns:")) {
				urls = append(urls, u)
			}
		}
		if len(urls) > 0 {
			out = append(out, ICEServer{URLs: urls, Username: s.Username, Credential: s.Credential})
		}
	}
	return out
}

// ICEServersFromURLs makes credential-less servers (STUN, or TURN with credentials in the URL's
// place) from plain URLs, skipping blanks.
func ICEServersFromURLs(urls []string) []ICEServer {
	var keep []string
	for _, u := range urls {
		if u = strings.TrimSpace(u); u != "" {
			keep = append(keep, u)
		}
	}
	if len(keep) == 0 {
		return nil
	}
	return []ICEServer{{URLs: keep}}
}

// PortOpen asks the host to connect to a TCP port on its own loopback for the client.
type PortOpen struct {
	StreamID string `json:"stream_id"`
	Port     int    `json:"port"`
}

// PortOpened answers PortOpen: Error is empty when the connection is up.
type PortOpened struct {
	StreamID string `json:"stream_id"`
	Error    string `json:"error,omitempty"`
}

// PortData is bytes of a forwarded connection.
type PortData struct {
	StreamID string `json:"stream_id"`
	Data     []byte `json:"data"`
}

// PortAck tells the sender that Bytes of its data reached the other end's socket, so it may send
// that much more (flow control: a busy port can't fill the connection the picture shares).
type PortAck struct {
	StreamID string `json:"stream_id"`
	Bytes    int    `json:"bytes"`
}

// PortClose ends a forwarded connection; Error says why, when it wasn't a plain close.
type PortClose struct {
	StreamID string `json:"stream_id"`
	Error    string `json:"error,omitempty"`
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

// UnlockHostRequest carries a macOS account password sealed end to end for the computer (X25519, plus
// ML-KEM-768 when the computer offers it, then AES-256-GCM) from the controlling client to wake and
// unlock the remote Mac lock screen.
type UnlockHostRequest struct {
	EphemeralPubKey string `json:"ephemeral_pub_key,omitempty"`
	// PQCiphertext is the ML-KEM-768 ciphertext when the password was sealed with the hybrid; empty for X25519 alone.
	PQCiphertext string `json:"pq_ciphertext,omitempty"`
	Nonce        string `json:"nonce,omitempty"`
	Ciphertext   string `json:"ciphertext,omitempty"`
	VerifyOnly   bool   `json:"verify_only,omitempty"`
	// Keep asks the computer to keep the password (sealed) for this device and answer with the key
	// that opens it (UnlockHostResult.EscrowKey); see auth/unlock_escrow.go.
	Keep bool `json:"keep,omitempty"`
	// EscrowKey unlocks with the password the computer keeps for this device, instead of sending it.
	EscrowKey string `json:"escrow_key,omitempty"`
}

// UnlockHostResult reports the outcome of a remote Mac wake/unlock or password verification request.
type UnlockHostResult struct {
	Success      bool   `json:"success"`
	ScreenLocked bool   `json:"screen_locked"`
	Verified     bool   `json:"verified"`
	Message      string `json:"message,omitempty"`
	// EscrowKey opens the password the computer now keeps for this device (after Keep).
	EscrowKey string `json:"escrow_key,omitempty"`
	// EscrowGone means the computer no longer keeps a password for this device (or the one it kept
	// is wrong now): the device forgets its key and asks for the password again.
	EscrowGone bool `json:"escrow_gone,omitempty"`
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
	// Add keeps the device's other window streams going (split screen); otherwise this one
	// replaces them.
	Add bool `json:"add,omitempty"`
	// FitWidth and FitHeight, for a whole display (IsDisplayStream), are the device's screen in
	// points: the computer shows the display through a virtual screen of that shape, as sharp as
	// a Retina one, for as long as the stream runs. Zero keeps the display as it is. A computer
	// that can't make one streams the display as it is.
	FitWidth  int `json:"fit_width,omitempty"`
	FitHeight int `json:"fit_height,omitempty"`
	// Privacy, for a whole display, covers the computer's own screens while the stream runs (隐私
	// 屏保): people by the computer don't see what is done from the device, which still does.
	Privacy bool `json:"privacy,omitempty"`
}

// WithFit is the request with FitWidth and FitHeight set when it is for a whole display; a
// window's stream has none.
func (r StartWindowStreamRequest) WithFit(width, height int) StartWindowStreamRequest {
	if IsDisplayStream(r.WindowID) && width > 0 && height > 0 {
		r.FitWidth, r.FitHeight = width, height
	} else {
		r.FitWidth, r.FitHeight = 0, 0
	}
	return r
}

// WithPrivacy is the request asking for the privacy curtain when it is for a whole display.
func (r StartWindowStreamRequest) WithPrivacy(on bool) StartWindowStreamRequest {
	r.Privacy = on && IsDisplayStream(r.WindowID)
	return r
}

// StopWindowStreamRequest stops one window's stream (a pane closed); no window ID stops all.
type StopWindowStreamRequest struct {
	WindowID uint32 `json:"window_id,omitempty"`
}

// FileChunk is part of a file the phone sends the computer, in order. The computer saves it in
// ~/Downloads/AnyRemote; with Paste set, it then puts it on the clipboard and pastes it into
// WindowID (an image lands in a chat box as a picture).
type FileChunk struct {
	UploadID string `json:"upload_id"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Offset   int64  `json:"offset"`
	Data     []byte `json:"data"`
	Final    bool   `json:"final"`
	Paste    bool   `json:"paste,omitempty"`
	WindowID uint32 `json:"window_id,omitempty"`
}

// FileResult answers a file's last chunk: where it was saved, and whether it was pasted.
type FileResult struct {
	UploadID string `json:"upload_id"`
	OK       bool   `json:"ok"`
	Path     string `json:"path,omitempty"`
	Pasted   bool   `json:"pasted,omitempty"`
	Error    string `json:"error,omitempty"`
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
	// Sealed: data channel messages are also sealed with the end-to-end channel's keys (post-quantum
	// when the handshake was), not only DTLS. The offer asks, the answer agrees; both travel inside
	// the end-to-end channel, so nothing in between can take it out.
	Sealed bool `json:"sealed,omitempty"`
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
