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
	ProtocolVersion   = "3.0.0"
	DefaultPort       = 24946              // 0x6172, ASCII "ar"
	BonjourType       = "_snowremote._tcp" // the Bonjour service hosts register, for iPhones/iPads to find
	LegacyBonjourType = "_anyremote._tcp"  // kept alongside BonjourType so older controllers and hosts still meet
)

// MessageType enumerates control and signaling messages exchanged between Client and Host.
type MessageType string

const (
	MsgHello          MessageType = "hello"
	MsgHelloChallenge MessageType = "hello_challenge"
	MsgHelloAuth      MessageType = "hello_auth"
	MsgHelloCode       MessageType = "hello_code"       // the computer's part of the approval code
	MsgApprovalGranted MessageType = "approval_granted" // host allowed; waits for client ACK before trusting
	MsgApprovalAck     MessageType = "approval_ack"     // client confirms it is still waiting
	MsgHelloAck        MessageType = "hello_ack"
	MsgError          MessageType = "error"
	MsgPing           MessageType = "ping"
	MsgPong           MessageType = "pong"

	// App & Window Discovery / Lifecycle
	MsgListState         MessageType = "list_state"
	MsgStateSnapshot     MessageType = "state_snapshot"
	MsgLaunchApp         MessageType = "launch_app"
	MsgFocusWindow       MessageType = "focus_window"
	MsgCloseWindow       MessageType = "close_window" // CloseWindowRequest; a failure comes as an error "close_failed"
	MsgResizeWindow      MessageType = "resize_window"
	MsgRestoreWindows    MessageType = "restore_windows"
	MsgWindowPopupNotice MessageType = "window_popup_notice"
	MsgGetThumbnails     MessageType = "get_thumbnails"
	MsgWindowThumbnail   MessageType = "window_thumbnail"
	MsgGetAppIcons       MessageType = "get_app_icons"
	MsgAppIcon           MessageType = "app_icon"
	MsgListApps          MessageType = "list_apps"        // client to host: which apps are installed
	MsgAppList           MessageType = "app_list"         // AppList, host to client
	MsgGetSystemStats    MessageType = "get_system_stats" // client to host: how busy the computer is
	MsgSystemStats       MessageType = "system_stats"     // SystemStats, host to client
	MsgSwitchSpace       MessageType = "switch_space"     // SwitchSpaceRequest; a failure comes as an error "space_failed"

	// Per-App Graphical Stream Control & Input
	MsgStartWindowStream  MessageType = "start_window_stream"
	MsgUpdateWindowStream MessageType = "update_window_stream"
	MsgStopWindowStream   MessageType = "stop_window_stream"
	MsgFrameAck           MessageType = "frame_ack"
	MsgStreamStats        MessageType = "stream_stats"
	MsgInputEvent         MessageType = "input_event"
	MsgTextFocus          MessageType = "text_focus"
	MsgPointerShape       MessageType = "pointer_shape" // PointerShape, host to client
	MsgInputAck           MessageType = "input_ack"     // InputAck, host to client
	MsgArranging          MessageType = "arranging"     // Arranging, host to client
	MsgWindowGone         MessageType = "window_gone"   // WindowGone, host to client
	MsgKeyframeRequest    MessageType = "keyframe_request"
	MsgFileChunk          MessageType = "file_chunk"
	MsgFileResult         MessageType = "file_result"
	// The computer's files (文件传输): a client lists a folder and reads a file in pieces; each
	// answer carries the request's RequestID.
	MsgFileList       MessageType = "file_list"        // FileListRequest, client to host
	MsgFileListResult MessageType = "file_list_result" // FileList, host to client
	MsgFileRead       MessageType = "file_read"        // FileReadRequest, client to host
	MsgFileReadResult MessageType = "file_read_result" // FileReadResult, host to client
	// A file the computer sends a device: it tells of it, the device takes it with MsgFileRead and says
	// how that went.
	MsgFileOffer        MessageType = "file_offer"        // FileOffer, host to client
	MsgFileOfferResult  MessageType = "file_offer_result" // FileOfferResult, client to host
	MsgClipboardImage   MessageType = "clipboard_image"
	MsgClipboardSync    MessageType = "clipboard_sync"
	MsgClipboardGet     MessageType = "clipboard_get" // the computer answers with its clipboard_sync
	MsgUnlockHost       MessageType = "unlock_host"
	MsgUnlockHostResult MessageType = "unlock_host_result"
	// 电源: lock, sleep, restart or shut down the computer (PowerRequest); the answer is a PowerResult with the request's RequestID.
	MsgPower       MessageType = "power"
	MsgPowerResult MessageType = "power_result"

	// 远程唤醒: a client asks a computer that is on to send Wake-on-LAN packets on its own network,
	// for another computer there that is asleep or off.
	MsgWake       MessageType = "wake"        // WakeRequest, client to host
	MsgWakeResult MessageType = "wake_result" // WakeResult, host to client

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

	// Pictures over UDP on the tailnet, when WebRTC finds no way around it (PictureUDP): a device on a
	// Tailscale address asks, and the computer answers with its port. Older computers don't answer.
	MsgPictureUDP MessageType = "picture_udp" // PictureUDP, both ways

	// Port forwarding: a TCP connection on the phone carried to a port on the computer's loopback.
	MsgPortOpen   MessageType = "port_open"   // PortOpen, client to host
	MsgPortOpened MessageType = "port_opened" // PortOpened, host to client
	MsgPortData   MessageType = "port_data"   // PortData, both ways
	MsgPortAck    MessageType = "port_ack"    // PortAck, both ways: bytes the other side may send again
	MsgPortClose  MessageType = "port_close"  // PortClose, both ways

	// The computer's sound (远程声音): a client asks for it, and the host sends AAC packets as
	// binary frames with Codec CodecAAC until asked to stop or the client leaves.
	MsgAudioStart MessageType = "audio_start" // no payload, client to host
	MsgMicrophone MessageType = "microphone"  // MicrophonePacket, phone to computer
	MsgAudioStop  MessageType = "audio_stop"  // no payload, client to host

	// Speaking to the AI agent in a terminal (对 agent 说话).
	MsgAgentVoice       MessageType = "agent_voice"        // AgentVoice, client to host
	MsgAgentVoiceResult MessageType = "agent_voice_result" // AgentVoiceResult, host to client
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
	// DeviceGroup is optional so existing peers can keep using direct connections.
	DeviceGroup            bool     `json:"device_group,omitempty"`
	HostID                 string   `json:"host_id"`
	Hostname               string   `json:"hostname"`
	OS                     string   `json:"os"`
	Arch                   string   `json:"arch"`
	Version                string   `json:"version"`
	HasGUI                 bool     `json:"has_gui"`
	ScreenRecordingGranted bool     `json:"screen_recording_granted"`
	AccessibilityGranted   bool     `json:"accessibility_granted"`
	ScreenLocked           bool     `json:"screen_locked"`
	SessionDisconnected    bool     `json:"session_disconnected,omitempty"`
	CanUnlock              bool     `json:"can_unlock"`
	LoginUser              string   `json:"login_user,omitempty"`
	UnlockPublicKey        string   `json:"unlock_public_key,omitempty"`
	UnlockEscrow           bool     `json:"unlock_escrow,omitempty"` // keeps unlock passwords itself (Keep / EscrowKey)
	ResizedWindows         int      `json:"resized_windows,omitempty"`
	Addresses              []string `json:"addresses,omitempty"`
	// PublicKey is the computer's identity key, only in the answer to /api/v1/info: the person's other
	// devices check with it over Tailscale who they are connected to (clientconn.SameAccount).
	PublicKey string `json:"public_key,omitempty"`
	Port      int    `json:"port"`
	// Power lists the PowerRequest actions the computer can do.
	Power []string `json:"power,omitempty"`
	// Wake is how to wake the computer over its network when it sleeps or is off: one entry a
	// wired or Wi-Fi interface. WakeReady says the computer is set to wake for network access.
	Wake      []WakeTarget `json:"wake,omitempty"`
	WakeReady bool         `json:"wake_ready,omitempty"`
	// WindowVoice: the computer types speech into windows (AgentVoice with WindowID).
	WindowVoice bool `json:"window_voice,omitempty"`
	// Supports sending continuous PCM to a virtual microphone. The driver may be offline.
	Microphone bool `json:"microphone,omitempty"`
	// PrivacyCurtain lets controllers distinguish capable Windows hosts from older ones.
	PrivacyCurtain bool `json:"privacy_curtain,omitempty"`
	// Skydive is available through the Mac's ChatGPT desktop app.
	Skydive   bool `json:"skydive,omitempty"`
	GameInput bool `json:"game_input,omitempty"` // Relative mouse motion and session-scoped buttons.
	// InputAck: the computer answers for numbered keys and text (InputEvent.Seq).
	InputAck bool `json:"input_ack,omitempty"`
	// Spaces: the computer switches between its desktops (SwitchSpaceRequest).
	Spaces bool `json:"spaces,omitempty"`
	// Virtual desktops, not displays. Only snapshots include these fields.
	SpaceCount   int      `json:"space_count,omitempty"`
	CurrentSpace int      `json:"current_space,omitempty"`
	SpaceNames   []string `json:"space_names,omitempty"`
	// AppList: the computer lists its installed apps (MsgListApps).
	AppList bool `json:"app_list,omitempty"`
	// CloseWindow: the computer closes windows (CloseWindowRequest).
	CloseWindow bool `json:"close_window,omitempty"`
	// SystemStats: the computer tells how busy it is (MsgGetSystemStats).
	SystemStats bool `json:"system_stats,omitempty"`
	// FrontWindow: a StateSnapshot comes whenever another window is in front (WindowInfo.Focused).
	FrontWindow bool `json:"front_window,omitempty"`
	// InputBlockedBy names a blocking foreground window or a recently targeted elevated window.
	// "?" means Windows rejected input without a known window. Only in an authenticated snapshot.
	InputBlockedBy string `json:"input_blocked_by,omitempty"`
}

// WakeTarget is one network interface to send Wake-on-LAN packets to.
type WakeTarget struct {
	MAC       string `json:"mac"`                 // aa:bb:cc:dd:ee:ff
	Broadcast string `json:"broadcast,omitempty"` // the interface's network's IPv4 broadcast address
	Wired     bool   `json:"wired,omitempty"`     // Ethernet (Wi-Fi wakes only through a sleep proxy)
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
	// OtherSpace: on a desktop (Space) the computer isn't showing now; focusing it goes there.
	OtherSpace bool `json:"other_space,omitempty"`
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

// How speech said to an app's window is handled, AppEntry.WindowVoice.
const (
	WindowVoiceSubmit = "submit" // pure AI chat window: type without unsure prompt and press Enter
	WindowVoiceType   = "type"   // AI IDE or agent terminal: type without unsure prompt; Enter only when asked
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
	WindowVoice  string       `json:"window_voice,omitempty"`
	Windows      []WindowInfo `json:"windows,omitempty"`
}

// TermSessionInfo describes a persistent headless PTY session managed by snowremoted.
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
	// AIStatus is what an AI agent running in the terminal is doing: what it reports, or what its
	// screen shows.
	AIStatus AIStatus `json:"ai_status,omitempty"`
	// AtPrompt is whether the shell waits for a command, with nothing running in front.
	AtPrompt bool `json:"at_prompt,omitempty"`
	// Voice is how the agent in it takes speech (AgentVoice): VoiceAudio, VoiceText, or empty when
	// no agent runs in it (or the computer is older).
	Voice string `json:"voice,omitempty"`
}

// StateSnapshot returns the full inventory of GUI apps/windows and CLI sessions.
type StateSnapshot struct {
	Host     HostInfo          `json:"host"`
	Apps     []AppEntry        `json:"apps"`
	Sessions []TermSessionInfo `json:"sessions"`
	// Displays are the computer's screens, each streamable whole: start a window stream (and send
	// input) with DisplayID as the window ID.
	Displays []DisplayInfo `json:"displays,omitempty"`
}

// DisplayStreamFlag marks a window ID that stands for a whole display (DisplayInfo.DisplayID).
const DisplayStreamFlag uint32 = 0x80000000

// WallpaperStillID asks GetThumbnails for the main screen's desktop picture, with no windows on
// it: what the phone shows for the computer while it's offline. Computers that can't give one
// skip it.
const WallpaperStillID uint32 = 0xFFFFFFFF

// IsDisplayStream reports whether a window ID is a whole display.
func IsDisplayStream(windowID uint32) bool { return windowID&DisplayStreamFlag != 0 }

// DisplayInfo is one of the computer's screens.
type DisplayInfo struct {
	DisplayID uint32 `json:"display_id"` // the ID to stream and send input to, DisplayStreamFlag set
	Name      string `json:"name"`
	Main      bool   `json:"main"`
	Bounds    Rect   `json:"bounds"` // global points
}

// Authentication Handshake Payloads
const (
	ConnectManual = "manual"
	ConnectAuto   = "auto"
)

type HelloRequest struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	PublicKey  string `json:"public_key"` // base64 Ed25519 public key
	Version    string `json:"version"`
	Platform   string `json:"platform,omitempty"`
	// The client's account device chain, if it holds one: the seq and hash of its last record. A
	// computer on the same account lets the client ask the person there when the client is active on
	// the chain the computer holds, and lets it in once allowed (auth/account_chain.go).
	ChainSeq  uint64 `json:"chain_seq,omitempty"`
	ChainHead string `json:"chain_head,omitempty"`
	// ChainTail is the records after the computer's last one, sent on a second try when the computer
	// asked for them (HelloChallenge.ChainWanted) and wanted a code. At most MaxChainTail.
	ChainTail []devicechain.Record `json:"chain_tail,omitempty"`
	// AskApproval asks a computer that doesn't trust this device yet to ask the person at it instead of
	// wanting a pairing code. HelloChallenge.Approval says whether it will.
	AskApproval bool `json:"ask_approval,omitempty"`
	// Intent distinguishes a computer the user picked from an automatic reconnect.
	// Older clients omit it. It never grants access or replaces authentication.
	Intent string `json:"intent,omitempty"`
	// CodeVersion is ApprovalCodeVersion: how the device makes the code both screens show. A computer
	// asks its person only for a device that makes it the same way.
	CodeVersion int `json:"code_version,omitempty"`
	// Peek marks a short connection that only fetches a screen still for the app's device page:
	// the computer keeps it out of 连接记录 and doesn't tell its person a device connected.
	Peek bool `json:"peek,omitempty"`
}

// MaxChainTail is the most chain records a hello may bring.
const MaxChainTail = 64

type HelloChallenge struct {
	// A host with a fixed PIN can still take it during migration. A
	// reconnect without the PIN should wait for the cached grant instead.
	GroupSyncPending bool     `json:"group_sync_pending,omitempty"`
	RequiresPIN      bool     `json:"requires_pin"`
	Host             HostInfo `json:"host"`
	// HostPublicKey is the host's Ed25519 identity key; Host.HostID must be its fingerprint.
	HostPublicKey string `json:"host_public_key"`
	// ChainWanted means the client's chain is further along than the computer's: the client sends the
	// records after ChainSeq, in HelloAuth when no code is asked for, else by connecting again with them
	// in HelloRequest.ChainTail (the computer may be asking for a code only because it is behind).
	ChainWanted bool   `json:"chain_wanted,omitempty"`
	ChainSeq    uint64 `json:"chain_seq,omitempty"`
	// Approval answers HelloRequest.AskApproval: the computer will ask the person at it (who sees the
	// same securechan.Channel.ApprovalCode the device shows) after HelloAuth, so no code goes into the channel key.
	// The HelloAck can take as long as that person does, up to PairingApprovalTimeout.
	Approval bool `json:"approval,omitempty"`
	// CodeCommit commits the computer to its part of that code (securechan.Channel.CodeCommit). A device refuses
	// an Approval without it.
	CodeCommit string `json:"code_commit,omitempty"`
}

// Version 3 binds both random contributions to the TLS session.
const ApprovalCodeVersion = 3

// HelloCode follows HelloAuth when HelloChallenge.Approval was set, before the person is asked.
type HelloCode struct {
	Nonce string `json:"nonce"` // the computer's value
}

// PairingApprovalTimeout is how long a computer waits for its person to allow a device.
const PairingApprovalTimeout = 2 * time.Minute

// ErrCodeGroupSyncPending is transient. Retry without asking for a new pairing.
const ErrCodeGroupSyncPending = "group_sync_pending"

// ErrCodePairingDenied is the error a computer answers when its person refused the device (or didn't
// answer in time).
const ErrCodePairingDenied = "pairing_denied"

// ErrCodeAuthFailed is the error a computer answers when authentication or account authorization fails.
const ErrCodeAuthFailed = "auth_failed"

// Structured Reason values carried in ErrorPayload.Reason for ErrCodePairingDenied and ErrCodeAuthFailed.
const (
	DenyReasonApprovalRequired = "approval_required"
	DenyReasonTimeout          = "approval_timeout"
	DenyReasonRejected         = "rejected"
	DenyReasonCooldown         = "cooldown"
	DenyReasonBusy             = "busy"
	DenyReasonVerifyFailed     = "verify_failed"
	DenyReasonClientUpgrade    = "client_upgrade_required"
	DenyReasonHostUpgrade      = "host_upgrade_required"
)

// All application messages, including HelloRequest, travel inside mutual TLS.
type HelloAuth struct {
	ClipboardChunks bool `json:"clipboard_chunks,omitempty"`
	// CodeNonce is the device's part of the approval code, when the challenge had Approval.
	CodeNonce string `json:"code_nonce,omitempty"`
	// ConfirmApproval means the device expects MsgApprovalGranted after a person allows it and
	// replies with MsgApprovalAck before the host records trust and sends MsgHelloAck.
	ConfirmApproval bool `json:"confirm_approval,omitempty"`
	// TakesFiles means the device answers MsgFileOffer.
	TakesFiles bool `json:"takes_files,omitempty"`
	// ChainTail answers HelloChallenge.ChainWanted when no code was asked for. At most MaxChainTail.
	ChainTail []devicechain.Record `json:"chain_tail,omitempty"`
}

type HelloAck struct {
	ClipboardChunks bool          `json:"clipboard_chunks,omitempty"`
	Trusted         bool          `json:"trusted"`
	Snapshot        StateSnapshot `json:"snapshot"`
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

// DefaultSTUN lists low-latency public STUN servers both ends try after their gateway's own, so
// WebRTC can discover public endpoints and punch NAT fast both in mainland China (Bilibili, Xiaomi)
// and globally / dual-stack IPv6 (Cloudflare) without stalling on unreachable Google STUN.
func DefaultSTUN() []string {
	return []string{"stun:stun.chat.bilibili.com:3478", "stun:stun.miwifi.com:3478", "stun:stun.cloudflare.com:3478"}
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

// ErrCodeHostDisconnected ends a session at the host's request. Don't resume it automatically.
const ErrCodeHostDisconnected = "host_disconnected"

type ErrorPayload struct {
	Code    string `json:"code"`
	Reason  string `json:"reason,omitempty"`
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

// InputFrame pairs a sampled input with the first subsequent picture prepared
// for its window. Both timestamps used to time the trip stay on the client.
type InputFrame struct {
	Probe    uint64 `json:"probe"`
	WindowID uint32 `json:"window_id"`
	SentUs   uint64 `json:"sent_us"`
}

// StreamStats is how the picture is doing, sent about once a second while streaming.
type StreamStats struct {
	MediaRTTMs  int64        `json:"media_rtt_ms,omitempty"` // RTT on Via for UDP video, zero if unknown
	InputFrames []InputFrame `json:"input_frames,omitempty"`
	ResponseMs  float64      `json:"response_ms,omitempty"` // client only, before decoding
	FPS         float64      `json:"fps"`                   // frames sent per second
	KBPerFrame  float64      `json:"kb_per_frame"`          // average JPEG size
	DeliveryMs  float64      `json:"delivery_ms"`           // from sending a frame to the phone saying it arrived
	Width       uint32       `json:"width"`                 // pixels
	Height      uint32       `json:"height"`
	Direct      bool         `json:"direct"` // sent over the direct (WebRTC) channel
	Via         string       `json:"via"`    // "webrtc", "tailnet-udp" or "websocket"

	// Older computers send none of these.
	HostMs     float64  `json:"host_ms,omitempty"`     // from a picture taken to sent: mostly encoding; Macs' video only
	LossPct    *float64 `json:"loss_pct,omitempty"`    // share of packets lost in the last two seconds, before any is made good, 0–100; nil over TCP, which hides it, and with nothing sent
	Codec      string   `json:"codec,omitempty"`       // "hevc444", "hevc", "h264" or "jpeg"
	Encoder    string   `json:"encoder,omitempty"`     // "hardware" or "software"
	EncoderIs  string   `json:"encoder_is,omitempty"`  // the video encoder's name: "VideoToolbox", "NVIDIA NVENC"…
	Capture    string   `json:"capture,omitempty"`     // what takes the pictures: "ScreenCaptureKit", "X11", "DXGI"…
	AppVersion string   `json:"app_version,omitempty"` // the computer's SnowRemote
	System     string   `json:"system,omitempty"`      // the computer's system: "macOS 15.1 (arm64)"
	ClientIP   string   `json:"client_ip,omitempty"`   // the device's address, as the computer sees it

	// Filled in by the device's own end of the connection (clientconn).
	FrameMs  float64 `json:"frame_ms,omitempty"`  // from a picture taken to here, not yet decoded
	RecvFPS  float64 `json:"recv_fps,omitempty"`  // pictures that came a second, over the last two
	RecvKBps float64 `json:"recv_kbps,omitempty"` // and their KB a second
	HostIP   string  `json:"host_ip,omitempty"`   // the computer's address, as the device sees it
	Route    string  `json:"route,omitempty"`     // "direct", "tailnet-direct", "tailnet-relay", "tailnet" (either) or "wireguard"
	Sealed   bool    `json:"sealed,omitempty"`    // end-to-end encrypted
}

// Arranging tells the phone that the computer is putting the watched window, or the windows of the
// watched display, in place (On), and when it is done. It takes no clicks for it meanwhile; a phone sends neither clicks nor keys.
type Arranging struct {
	WindowID uint32 `json:"window_id"`
	On       bool   `json:"on"`
}

// WindowGone tells the phone that the window it watches was closed (Gone), so no more pictures come,
// or that it is back: one closed to the tray can be opened again.
type WindowGone struct {
	WindowID uint32 `json:"window_id"`
	Gone     bool   `json:"gone"`
}

// TextFocus tells the phone, after a click, whether it landed in a text box, so the phone can
// bring up its keyboard.
type TextFocus struct {
	WindowID uint32 `json:"window_id"`
	Editable bool   `json:"editable"`
}

// PointerShape is what the computer's mouse pointer looks like now (an arrow, the bar over text, a
// hand over a link), for a device that draws the pointer itself. It comes at the start of a stream
// that asked for it (StartWindowStreamRequest.PointerShape) and whenever it changes. Sizes are in
// points, however many pixels the picture has; the hot spot is the point that clicks.
type PointerShape struct {
	Hidden bool   `json:"hidden,omitempty"` // Windows explicitly hid the cursor, e.g. for camera control.
	PNG    []byte  `json:"png,omitempty"` // empty: not known, the device draws its own arrow
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	HotX   float64 `json:"hot_x"`
	HotY   float64 `json:"hot_y"`
}

// AppIcon is one app's icon as PNG. Hosts that have no icons don't answer.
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

// AppList is the computer's installed apps, by name. An ID is the one the snapshot has for the app
// once it has windows, and the one LaunchAppRequest and GetAppIconsRequest take.
type AppList struct {
	Apps []InstalledApp `json:"apps"`
}

type InstalledApp struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SystemStats is how busy a computer is at the moment. What it can't tell is 0.
type SystemStats struct {
	CPU       float64 `json:"cpu"` // percent of all cores together, 0 to 100
	Cores     int     `json:"cores,omitempty"`
	MemUsed   uint64  `json:"mem_used"` // bytes, as the rest
	MemTotal  uint64  `json:"mem_total"`
	DiskUsed  uint64  `json:"disk_used"` // of the disk the system is on
	DiskTotal uint64  `json:"disk_total"`
	NetDown   uint64  `json:"net_down"` // a second, over its network interfaces
	NetUp     uint64  `json:"net_up"`
	Uptime    uint64  `json:"uptime,omitempty"` // seconds
}

// SwitchSpaceRequest goes to the desktop on the left (-1) or right (1), shows all windows (0),
// or jumps directly to a 1-based virtual desktop index when Index > 0.
type SwitchSpaceRequest struct {
	Way   int `json:"way"`
	Index int `json:"index,omitempty"`
}

type FocusWindowRequest struct {
	WindowID uint32 `json:"window_id"`
}

// CloseWindowRequest closes a window as its own close button does.
type CloseWindowRequest struct {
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

// ClipboardPayload is text or an image (PNG) copied on one side, for the other's clipboard.
// In the computer's answer to MsgClipboardGet, Off says the computer doesn't share its clipboard (its setting).
type ClipboardPayload struct {
	Chat     bool   `json:"chat,omitempty"` // explicit message, never set for a clipboard read or automatic sync
	Text     string `json:"text,omitempty"`
	ImagePNG []byte `json:"image_png,omitempty"`
	Off      bool   `json:"off,omitempty"`
}

// MaxClipboardText is the most text either side takes from, or puts on, a clipboard in one go.
const MaxClipboardText = 1 << 20

// MaxClipboardImage is the largest PNG image either side syncs over the clipboard in one go.
const MaxClipboardImage = 8 << 20

// UnlockHostRequest carries a password protected by RFC 9180 HPKE inside TLS.
type UnlockHostRequest struct {
	Encapsulation string `json:"hpke_enc,omitempty"`
	Ciphertext    string `json:"ciphertext,omitempty"`
	VerifyOnly    bool   `json:"verify_only,omitempty"`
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
	// LockResolution keeps MaxWidth and Quality fixed while reducing MaxFPS when frames queue on a
	// slow network (原画: drop frame rate first instead of blurring text).
	LockResolution bool   `json:"lock_resolution,omitempty"`
	PreferRTC      bool   `json:"prefer_rtc"`
	Codec          string `json:"codec,omitempty"` // "hevc444", "hevc" or "h264" for video; empty: JPEG pictures
	// Add keeps the device's other window streams going (split screen); otherwise this one
	// replaces them.
	Add bool `json:"add,omitempty"`
	// FitWidth and FitHeight, for a whole display (IsDisplayStream), are the device's screen in
	// points: the computer shows the display through a virtual screen of that shape, as sharp as
	// a Retina one, for as long as the stream runs. Zero keeps the display as it is. A computer
	// that can't make one streams the display as it is.
	FitWidth  int `json:"fit_width,omitempty"`
	FitHeight int `json:"fit_height,omitempty"`
	// FitExact makes FitWidth × FitHeight the virtual screen's own size in points (a resolution
	// picked by the user) rather than a device's shape. Older computers take it for a shape.
	FitExact bool `json:"fit_exact,omitempty"`
	// Privacy, for a whole display, covers the computer's own screens while the stream runs (隐私
	// 屏保): people by the computer don't see what is done from the device, which still does.
	Privacy bool `json:"privacy,omitempty"`
	// Older controllers default Privacy to true even for Windows. Require a separate
	// opt-in from a viewer that handles local dismissal.
	InteractivePrivacy bool `json:"interactive_privacy,omitempty"`
	// Boost lets the computer send far more than usual (a higher bitrate, MaxFPS over 60) while
	// the network has room. Devices leave it off where traffic costs or is shared: on a metered
	// network, or through a relay.
	Boost bool `json:"boost,omitempty"`
	// PointerShape asks to be told what the pointer looks like (MsgPointerShape). Older computers
	// don't answer.
	PointerShape bool `json:"pointer_shape,omitempty"`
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

// WithFitExact is the request with its fit, if it has one, as the screen's own size.
func (r StartWindowStreamRequest) WithFitExact(on bool) StartWindowStreamRequest {
	r.FitExact = on && r.FitWidth > 0
	return r
}

// WithPrivacy is the request asking for the privacy curtain when it is for a whole display.
func (r StartWindowStreamRequest) WithPrivacy(on, interactive bool) StartWindowStreamRequest {
	r.Privacy = on && IsDisplayStream(r.WindowID)
	r.InteractivePrivacy = r.Privacy && interactive
	return r
}

// StopWindowStreamRequest stops one window's stream (a pane closed); no window ID stops all.
type StopWindowStreamRequest struct {
	WindowID uint32 `json:"window_id,omitempty"`
	// Away: the device's app went to the background, and will likely be back soon.
	Away bool `json:"away,omitempty"`
}

// FileChunk is part of a file the phone sends the computer, in order. The computer saves it in
// ~/Downloads/SnowRemote; with Paste set, it then puts it on the clipboard and pastes it into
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
	// Dir, on the first chunk, saves the file in that folder of the computer instead of
	// ~/Downloads/SnowRemote (sent from the phone's file browser).
	Dir string `json:"dir,omitempty"`
}

// FileListRequest asks for a folder's contents; an empty Path or "~" is the home folder.
type FileListRequest struct {
	Path string `json:"path"`
}

// FileEntry is one item in a folder.
type FileEntry struct {
	Name    string `json:"name"`
	Dir     bool   `json:"dir,omitempty"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"` // unix seconds
	Hidden  bool   `json:"hidden,omitempty"`
}

// FileList is a folder's contents, folders first, then by name.
type FileList struct {
	Path    string      `json:"path"`             // absolute
	Parent  string      `json:"parent,omitempty"` // empty at the root
	Home    string      `json:"home,omitempty"`
	Entries []FileEntry `json:"entries"`
	Error   string      `json:"error,omitempty"`
}

// FileReadRequest asks for up to Length bytes of a file from Offset.
type FileReadRequest struct {
	Path   string `json:"path"`
	Offset int64  `json:"offset"`
	Length int    `json:"length"`
}

// FileReadResult is a piece of a file; EOF when it reaches the end.
type FileReadResult struct {
	Path   string `json:"path"`
	Offset int64  `json:"offset"`
	Size   int64  `json:"size"`
	Data   []byte `json:"data"`
	EOF    bool   `json:"eof,omitempty"`
	Error  string `json:"error,omitempty"`
}

// FileOffer is a file the computer sends the device, which reads it at Path.
type FileOffer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	Path string `json:"path"`
	// Tailnet is where the computer's own Tailscale has it, for the device to check whose it is.
	Tailnet []string `json:"tailnet,omitempty"`
}

// FileOfferResult is how taking an offered file went.
type FileOfferResult struct {
	ID    string `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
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
	QueuedAt   time.Time      `json:"-"`               // local monotonic clock, before coalescing
	Probe      uint64         `json:"probe,omitempty"` // connection-local sample, independent of typing acknowledgements
	WindowID   uint32         `json:"window_id"`
	Kind       InputEventKind `json:"kind"`
	RX         float64        `json:"rx"` // always sent: 0 is the left edge, and the Mac takes a missing one for the middle
	RY         float64        `json:"ry"`
	Button     int            `json:"button,omitempty"` // 0=left, 1=right, 2=middle
	ClickCount int            `json:"click_count,omitempty"`
	Game       bool           `json:"game,omitempty"` // Game input uses deltas instead of RX/RY.
	DeltaX     float64        `json:"delta_x,omitempty"`
	DeltaY     float64        `json:"delta_y,omitempty"`
	KeyCode    uint16         `json:"key_code,omitempty"`
	Key        string         `json:"key,omitempty"` // e.g. "enter", "escape", "tab", "k", "up"
	Repeat     bool           `json:"repeat,omitempty"`
	Modifiers  []string       `json:"modifiers,omitempty"` // "cmd", "ctrl", "alt", "shift"
	Text       string         `json:"text,omitempty"`      // UTF-8 text from mobile native keyboard / voice
	Submit     SubmitAction   `json:"submit,omitempty"`

	// Keys and text are numbered when the computer has HostInfo.InputAck: Seq counts from 1 for each
	// Typist (a run of the device's app), and the computer answers with InputAck. What isn't answered
	// is sent again, so the computer leaves out what it has had and waits for one missing in between,
	// unless it is before From: the device gave up on that.
	Typist string `json:"typist,omitempty"`
	Seq    uint64 `json:"seq,omitempty"`
	From   uint64 `json:"from,omitempty"`
}

// Typed reports whether an event is typing, which must neither get lost nor come twice.
func (e InputEvent) Typed() bool {
	// Game holds end with the connection. Never replay them in a later session.
	if e.Game {
		return false
	}
	switch e.Kind {
	case InputKeyDown, InputKeyUp, InputKeyShortcut, InputIMEText:
		return true
	}
	return false
}

// InputAck tells the device that everything a typist sent up to Seq was typed.
type InputAck struct {
	Typist string `json:"typist"`
	Seq    uint64 `json:"seq"`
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

// How a terminal's agent takes speech, TermSessionInfo.Voice.
const (
	VoiceAudio = "audio" // the recording itself (Codex, with a model that hears)
	VoiceText  = "text"  // only text: the phone turns the speech into it first
)

// MaxVoiceBytes is the longest recording AgentVoice carries: over ten minutes at the phone's 32 kbit/s.
const MaxVoiceBytes = 3 << 20

// Skydive actions use the same request/acknowledgement as a spoken prompt, but
// never specify a session or window. An older host cannot type into another app.
const (
	SkydiveOpen = "open"
	SkydiveSend = "send"
	SkydiveStop = "stop"
)

// MicrophonePacket is a separate, ordered audio stream. ID requests an
// AgentVoiceResult acknowledgement. No packet can type or submit a prompt.
type MicrophonePacket struct {
	Stream string `json:"stream"`
	ID     string `json:"id,omitempty"`
	Action string `json:"action"` // start, pcm, stop
	Rate   int    `json:"rate,omitempty"`
	PCM    []byte `json:"pcm,omitempty"` // mono signed 16-bit little endian
}

// AgentVoice is something said to the agent in a terminal: the recording (Audio) or, for an agent
// that can't hear, its text. The computer sends it to the agent as a message.
type AgentVoice struct {
	Skydive   string `json:"skydive,omitempty"`
	ID        string `json:"id"` // names the answer
	SessionID string `json:"session_id"`
	Audio     []byte `json:"audio,omitempty"`
	Format    string `json:"format,omitempty"` // "m4a" or "wav"
	Text      string `json:"text,omitempty"`

	// WindowID, in place of SessionID, types Text into the text box with the focus in a window (or a
	// whole display). Submit presses Enter after it. Force types even when the computer can't tell
	// whether a text box has the focus.
	WindowID uint32 `json:"window_id,omitempty"`
	Submit   bool   `json:"submit,omitempty"`
	Force    bool   `json:"force,omitempty"`
}

// AgentVoiceResult answers AgentVoice. NeedText: the agent can't hear; send the text. For a window,
// Submitted: Enter was pressed too; Unsure: nothing was typed, send again with Force to do so.
type AgentVoiceResult struct {
	MicrophoneRoute string `json:"microphone_route,omitempty"`
	ID              string `json:"id"`
	OK              bool   `json:"ok"`
	NeedText        bool   `json:"need_text,omitempty"`
	Submitted       bool   `json:"submitted,omitempty"`
	Unsure          bool   `json:"unsure,omitempty"`
	Error           string `json:"error,omitempty"`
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

	// What the two ends tell each other to get through their routers (transport/punch.go), with an
	// empty Candidate: older versions leave such a message alone.
	NAT   string   `json:"nat,omitempty"`   // the kind of the sender's network, a transport.NAT
	Aim   string   `json:"aim,omitempty"`   // the sender's public address, to open many ports toward
	Aimed []uint16 `json:"aimed,omitempty"` // done; the public ports the sender was seen with before
	Meet  string   `json:"meet,omitempty"`  // the public address the sender will come to, or "-": it can't tell
}

// PictureUDP asks for a UDP socket on the tailnet to send pictures to (transport/tailnet_media.go),
// or to close it again (Off); the answer says which port it is on, at the address of the WebSocket,
// or 0 when there is none.
type PictureUDP struct {
	// Generation is the public TLS exporter context for a fresh UDP socket.
	Generation uint64 `json:"generation,omitempty"`
	Off        bool   `json:"off,omitempty"`
	Port       uint16 `json:"port,omitempty"`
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
	// CodecAAC is the computer's sound, not a picture: one raw AAC-LC access unit (1024 samples a
	// channel, no ADTS header) in a frame whose Width is the sample rate, Height the channel count
	// and WindowID 0. It gets no FrameAck and doesn't count towards the picture's pacing.
	CodecAAC uint8 = 6
)

// IsAudio says whether a binary frame carries the computer's sound.
func IsAudio(codec uint8) bool { return codec == CodecAAC }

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

// PowerRequest's actions.
const (
	PowerLock         = "lock"          // lock the screen
	PowerDisplaySleep = "display_sleep" // turn the screens off
	PowerSleep        = "sleep"         // put the computer to sleep
	PowerRestart      = "restart"
	PowerShutdown     = "shutdown"
	PowerLogout       = "logout"
)

// PowerRequest asks the computer to do a power action.
type PowerRequest struct {
	Action string `json:"action"`
}

// PowerResult answers a PowerRequest.
// WakeRequest asks the host to send Wake-on-LAN packets for another computer on its network.
type WakeRequest struct {
	Targets []WakeTarget `json:"targets"`
}

// WakeResult says how many packets went out.
type WakeResult struct {
	Sent  int    `json:"sent"`
	Error string `json:"error,omitempty"`
}

type PowerResult struct {
	Action string `json:"action"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
}
