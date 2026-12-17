import Foundation
import SwiftUI

// The Go core's JSON (mobilecore, internal/protocol), decoded. Fields the app
// doesn't use yet are left out; unknown keys are ignored.

struct HostInfo: Codable, Equatable {
    var hostID: String = ""
    var hostname: String = ""
    var os: String = ""
    var hasGUI: Bool = false
    var screenRecordingGranted: Bool = false
    var accessibilityGranted: Bool = false
    var screenLocked: Bool = false
    var canUnlock: Bool = false
    var loginUser: String = ""
    var resizedWindows: Int = 0

    enum CodingKeys: String, CodingKey {
        case hostID = "host_id", hostname, os
        case hasGUI = "has_gui"
        case screenRecordingGranted = "screen_recording_granted"
        case accessibilityGranted = "accessibility_granted"
        case screenLocked = "screen_locked"
        case canUnlock = "can_unlock", loginUser = "login_user"
        case resizedWindows = "resized_windows"
    }

    init() {}

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hostID = try c.decodeIfPresent(String.self, forKey: .hostID) ?? ""
        hostname = try c.decodeIfPresent(String.self, forKey: .hostname) ?? ""
        os = try c.decodeIfPresent(String.self, forKey: .os) ?? ""
        hasGUI = try c.decodeIfPresent(Bool.self, forKey: .hasGUI) ?? false
        screenRecordingGranted = try c.decodeIfPresent(Bool.self, forKey: .screenRecordingGranted) ?? false
        accessibilityGranted = try c.decodeIfPresent(Bool.self, forKey: .accessibilityGranted) ?? false
        screenLocked = try c.decodeIfPresent(Bool.self, forKey: .screenLocked) ?? false
        resizedWindows = try c.decodeIfPresent(Int.self, forKey: .resizedWindows) ?? 0
        canUnlock = try c.decodeIfPresent(Bool.self, forKey: .canUnlock) ?? false
        loginUser = try c.decodeIfPresent(String.self, forKey: .loginUser) ?? ""
    }
}

struct Rect: Codable, Equatable {
    var width: Double = 0
    var height: Double = 0
}

struct WindowInfo: Codable, Identifiable, Equatable {
    var windowID: UInt32
    var appName: String
    var title: String
    var minimized: Bool
    var focused: Bool
    var bounds: Rect
    var resized: Bool // the phone changed its size; it can go back
    var aiStatus: AIStatus? // what an AI coding app is doing, when the computer can tell

    var id: UInt32 { windowID }

    enum CodingKeys: String, CodingKey {
        case windowID = "window_id", appName = "app_name", title, minimized, focused, bounds
        case originalBounds = "original_bounds"
        case aiStatus = "ai_status"
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(windowID, forKey: .windowID)
        try c.encode(title, forKey: .title)
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        windowID = try c.decode(UInt32.self, forKey: .windowID)
        appName = try c.decodeIfPresent(String.self, forKey: .appName) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        minimized = try c.decodeIfPresent(Bool.self, forKey: .minimized) ?? false
        focused = try c.decodeIfPresent(Bool.self, forKey: .focused) ?? false
        bounds = try c.decodeIfPresent(Rect.self, forKey: .bounds) ?? Rect()
        resized = try c.decodeIfPresent(Rect.self, forKey: .originalBounds) != nil
        aiStatus = AIStatus(rawValue: try c.decodeIfPresent(String.self, forKey: .aiStatus) ?? "")
    }

    init(windowID: UInt32, appName: String, title: String, bounds: Rect) {
        self.windowID = windowID
        self.appName = appName
        self.title = title
        minimized = false
        focused = false
        self.bounds = bounds
        resized = false
        aiStatus = nil
    }
}

/// One of the computer's screens, streamed whole: its displayID goes where a window ID would.
struct DisplayInfo: Codable, Identifiable, Equatable {
    var displayID: UInt32
    var name: String
    var main: Bool
    var bounds: Rect
    /// The agent screen (AgentState), not one of the computer's own.
    var agent: Bool

    var id: UInt32 { displayID }

    enum CodingKeys: String, CodingKey { case displayID = "display_id", name, main, bounds, agent }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        displayID = try c.decode(UInt32.self, forKey: .displayID)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? "显示器"
        main = try c.decodeIfPresent(Bool.self, forKey: .main) ?? false
        bounds = try c.decodeIfPresent(Rect.self, forKey: .bounds) ?? Rect()
        agent = try c.decodeIfPresent(Bool.self, forKey: .agent) ?? false
    }
}

/// The computer's agent screen (protocol.AgentState): a screen of its own where Claude Code or
/// Codex works through AnyRemote's MCP tools, which the phone watches and can pause.
struct AgentState: Codable, Equatable {
    var available = false
    var on = false
    var displayID: UInt32 = 0
    var paused = false
    var status: String = ""
    var lastAction: String = ""
    var lastAt: Int64 = 0
    var waiting = 0

    enum CodingKeys: String, CodingKey {
        case available, on, paused, status, waiting
        case displayID = "display_id", lastAction = "last_action", lastAt = "last_at"
    }

    init() {}

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        available = try c.decodeIfPresent(Bool.self, forKey: .available) ?? false
        on = try c.decodeIfPresent(Bool.self, forKey: .on) ?? false
        displayID = try c.decodeIfPresent(UInt32.self, forKey: .displayID) ?? 0
        paused = try c.decodeIfPresent(Bool.self, forKey: .paused) ?? false
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        lastAction = try c.decodeIfPresent(String.self, forKey: .lastAction) ?? ""
        lastAt = try c.decodeIfPresent(Int64.self, forKey: .lastAt) ?? 0
        waiting = try c.decodeIfPresent(Int.self, forKey: .waiting) ?? 0
    }

    /// What the agent is doing, in a few words.
    var statusText: String {
        if !on { return "已关闭" }
        if paused { return waiting > 0 ? "已暂停 · 代理在等你继续" : "已暂停" }
        switch status {
        case "working": return lastAction.isEmpty ? "代理在操作" : "代理在操作 · \(lastAction)"
        case "idle": return "代理空闲"
        default: return "等代理接入"
        }
    }
}

/// How the picture is doing: what the computer sent in the last second.
struct StreamStats: Decodable, Equatable {
    var fps: Double
    var kbPerFrame: Double
    var deliveryMs: Double
    var width: Int
    var height: Int
    var direct: Bool

    enum CodingKeys: String, CodingKey {
        case fps, width, height, direct
        case kbPerFrame = "kb_per_frame", deliveryMs = "delivery_ms"
    }
}

/// What an AI coding app is doing.
enum AIStatus: String, Hashable {
    case working, approval, idle
    /// Not from the computer: the phone's own note that this one finished while you weren't
    /// looking (idle, but unseen), until you open it.
    case waiting

    var text: String {
        switch self {
        case .working: return "工作中"
        case .approval: return "待确认"
        case .waiting: return "待回复"
        case .idle: return "空闲"
        }
    }

    var color: Color {
        switch self {
        case .working: return .blue
        case .approval: return .orange
        case .waiting: return .green
        case .idle: return Color(uiColor: .systemGray)
        }
    }

    /// Wants you: a yes/no, or a finished task you haven't seen.
    var needsYou: Bool { self == .approval || self == .waiting }
}

struct AppEntry: Codable, Identifiable, Equatable {
    var id: String
    var name: String
    var category: String
    var installedGUI: Bool
    var installedCLI: Bool
    var windows: [WindowInfo]

    var isAICoding: Bool { category == "ai_coding" }

    enum CodingKeys: String, CodingKey {
        case id, name, category
        case installedGUI = "installed_gui", installedCLI = "installed_cli"
        case windows
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? id
        category = try c.decodeIfPresent(String.self, forKey: .category) ?? "general"
        installedGUI = try c.decodeIfPresent(Bool.self, forKey: .installedGUI) ?? false
        installedCLI = try c.decodeIfPresent(Bool.self, forKey: .installedCLI) ?? false
        windows = try c.decodeIfPresent([WindowInfo].self, forKey: .windows) ?? []
    }

    init(id: String, name: String, windows: [WindowInfo] = []) {
        self.id = id
        self.name = name
        category = "general"
        installedGUI = true
        installedCLI = false
        self.windows = windows
    }
}

struct TermSession: Codable, Identifiable, Hashable {
    var sessionID: String
    var title: String
    var running: Bool
    var aiStatus: AIStatus? // an AI agent in the terminal: what it's doing, read from its screen
    var clients = 0 // devices attached to it right now (phones, iPads, the computer)

    var id: String { sessionID }

    // One terminal is one session, whatever its status says this second (it's a navigation value).
    static func == (a: TermSession, b: TermSession) -> Bool { a.sessionID == b.sessionID }
    func hash(into h: inout Hasher) { h.combine(sessionID) }

    enum CodingKeys: String, CodingKey {
        case sessionID = "session_id", title, running, clients
        case aiStatus = "ai_status"
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionID = try c.decode(String.self, forKey: .sessionID)
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        running = try c.decodeIfPresent(Bool.self, forKey: .running) ?? false
        aiStatus = AIStatus(rawValue: try c.decodeIfPresent(String.self, forKey: .aiStatus) ?? "")
        clients = try c.decodeIfPresent(Int.self, forKey: .clients) ?? 0
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(sessionID, forKey: .sessionID)
        try c.encode(title, forKey: .title)
        try c.encode(running, forKey: .running)
        try c.encodeIfPresent(aiStatus?.rawValue, forKey: .aiStatus)
    }
}

struct StateSnapshot: Codable, Equatable {
    var host: HostInfo
    var apps: [AppEntry]
    var sessions: [TermSession]
    var displays: [DisplayInfo]
    var agent: AgentState?

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        host = try c.decodeIfPresent(HostInfo.self, forKey: .host) ?? HostInfo()
        apps = try c.decodeIfPresent([AppEntry].self, forKey: .apps) ?? []
        sessions = try c.decodeIfPresent([TermSession].self, forKey: .sessions) ?? []
        displays = try c.decodeIfPresent([DisplayInfo].self, forKey: .displays) ?? []
        agent = try c.decodeIfPresent(AgentState.self, forKey: .agent)
    }

    enum CodingKeys: String, CodingKey { case host, apps, sessions, displays, agent }

    /// The agent screen to stream, while it is on.
    var agentDisplay: DisplayInfo? {
        guard let a = agent, a.on else { return nil }
        return displays.first { $0.agent || $0.displayID == a.displayID }
    }

    var openWindowCount: Int { apps.reduce(0) { $0 + $1.windows.count } }
}

/// The connection's state (mobilecore.StateEvent).
struct ConnectionState: Codable, Equatable {
    enum Phase: String, Codable { case idle, connecting, connected, failed }

    var phase: Phase = .idle
    var endpoint: String = ""
    var host: HostInfo = HostInfo()
    var p2p: Bool = false
    var errorCode: String = ""
    var errorMessage: String = ""
    /// "tailnet": through this app's own Tailscale node; then tailnetPath is "direct" or "derp" (a
    /// Tailscale relay, region tailnetAddr), "" until known.
    var route: String = ""
    var tailnetPath: String = ""
    var tailnetAddr: String = ""

    var isConnecting: Bool { phase == .connecting }

    enum CodingKeys: String, CodingKey {
        case phase, endpoint, host, p2p
        case errorCode = "error_code", errorMessage = "error_message"
        case route, tailnetPath = "tailnet_path", tailnetAddr = "tailnet_addr"
    }

    init() {}

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        phase = try c.decodeIfPresent(Phase.self, forKey: .phase) ?? .idle
        endpoint = try c.decodeIfPresent(String.self, forKey: .endpoint) ?? ""
        host = try c.decodeIfPresent(HostInfo.self, forKey: .host) ?? HostInfo()
        p2p = try c.decodeIfPresent(Bool.self, forKey: .p2p) ?? false
        errorCode = try c.decodeIfPresent(String.self, forKey: .errorCode) ?? ""
        errorMessage = try c.decodeIfPresent(String.self, forKey: .errorMessage) ?? ""
        route = try c.decodeIfPresent(String.self, forKey: .route) ?? ""
        tailnetPath = try c.decodeIfPresent(String.self, forKey: .tailnetPath) ?? ""
        tailnetAddr = try c.decodeIfPresent(String.self, forKey: .tailnetAddr) ?? ""
    }

    /// Through a Tailscale relay (DERP) rather than straight to the computer.
    var throughRelay: Bool { route == "tailnet" && tailnetPath == "derp" }
}

/// A computer found on the LAN or Tailscale (mobilecore.NearbyHost).
struct NearbyHost: Codable, Identifiable, Equatable {
    var hostID: String
    var name: String
    var endpoint: String
    var source: String // "lan" or "tailscale"
    var hasGUI: Bool

    var id: String { hostID }

    enum CodingKeys: String, CodingKey {
        case hostID = "host_id", name, endpoint, source, hasGUI = "has_gui"
    }
}

/// A computer this phone connected to, remembered so it can reconnect without a code.
struct SavedComputer: Codable, Identifiable, Equatable {
    var hostID: String
    var name: String
    var endpoints: String // comma-separated, raced
    var lastConnected: Date

    var id: String { hostID }
}

/// What this phone keeps for unlocking the connected computer (mobilecore.UnlockSettings).
struct UnlockSettings: Codable, Equatable {
    var canUnlock = false
    var saved = false
    var auto = false
    var loginUser = ""

    enum CodingKeys: String, CodingKey {
        case canUnlock = "can_unlock", saved, auto, loginUser = "login_user"
    }

    init() {}

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        canUnlock = try c.decodeIfPresent(Bool.self, forKey: .canUnlock) ?? false
        saved = try c.decodeIfPresent(Bool.self, forKey: .saved) ?? false
        auto = try c.decodeIfPresent(Bool.self, forKey: .auto) ?? false
        loginUser = try c.decodeIfPresent(String.self, forKey: .loginUser) ?? ""
    }
}

/// Unlocking the computer's screen, as it goes (mobilecore.UnlockEvent).
struct UnlockStatus: Codable, Equatable {
    enum Phase: String, Codable { case working, done, failed }
    var phase: Phase
    var auto: Bool
    var message: String
    var wrongPassword: Bool

    enum CodingKeys: String, CodingKey {
        case phase, auto, message, wrongPassword = "wrong_password"
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        phase = try c.decodeIfPresent(Phase.self, forKey: .phase) ?? .failed
        auto = try c.decodeIfPresent(Bool.self, forKey: .auto) ?? false
        message = try c.decodeIfPresent(String.self, forKey: .message) ?? ""
        wrongPassword = try c.decodeIfPresent(Bool.self, forKey: .wrongPassword) ?? false
    }
}

/// A server reached over SSH (mobilecore/ssh.go): it doesn't run AnyRemote, the phone opens a shell on it.
struct SSHHost: Codable, Identifiable, Hashable {
    var id: String = ""
    var name: String = ""
    var addr: String = ""
    var port: Int = 22
    var user: String = ""
    var auth: String = "key" // "key" (this phone's key) or "password" (asked when connecting)
    var label: String = ""   // the name, or user@addr
    var target: String = ""  // user@addr[:port]
    var kind: String = "ssh" // "ssh", "vnc" or "rdp"

    /// A remote desktop (VNC or RDP) rather than an SSH terminal.
    var isDesktop: Bool { kind == "vnc" || kind == "rdp" }

    init() {}

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        addr = try c.decodeIfPresent(String.self, forKey: .addr) ?? ""
        port = try c.decodeIfPresent(Int.self, forKey: .port) ?? 22
        user = try c.decodeIfPresent(String.self, forKey: .user) ?? ""
        auth = try c.decodeIfPresent(String.self, forKey: .auth) ?? "key"
        label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        target = try c.decodeIfPresent(String.self, forKey: .target) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? "ssh"
    }
}

/// What OpenSSH answers: ok, or a code with its message (need-password, auth, unknown-host,
/// host-changed, error).
struct SSHResult: Decodable {
    var ok: Bool = false
    var code: String = ""
    var fingerprint: String = ""
    var message: String = ""

    enum CodingKeys: String, CodingKey { case ok, code, fingerprint, message }

    init(code: String, message: String) {
        self.code = code
        self.message = message
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        ok = try c.decodeIfPresent(Bool.self, forKey: .ok) ?? false
        code = try c.decodeIfPresent(String.self, forKey: .code) ?? ""
        fingerprint = try c.decodeIfPresent(String.self, forKey: .fingerprint) ?? ""
        message = try c.decodeIfPresent(String.self, forKey: .message) ?? ""
    }
}
