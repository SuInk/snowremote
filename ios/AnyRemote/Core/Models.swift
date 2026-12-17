import Foundation
import SwiftUI

// The Go core's JSON (mobilecore, internal/protocol, internal/relay), decoded. Fields the app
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
    /// approval: the computer's person is asked to allow this phone (approvalCode on both screens).
    enum Phase: String, Codable { case idle, connecting, approval, connected, failed }

    var phase: Phase = .idle
    var endpoint: String = ""
    var host: HostInfo = HostInfo()
    var p2p: Bool = false
    var errorCode: String = ""
    var errorMessage: String = ""
    var approvalCode: String = ""

    /// Connecting, or waiting at the computer for 允许.
    var isConnecting: Bool { phase == .connecting || phase == .approval }

    enum CodingKeys: String, CodingKey {
        case phase, endpoint, host, p2p
        case errorCode = "error_code", errorMessage = "error_message", approvalCode = "approval_code"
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
        approvalCode = try c.decodeIfPresent(String.self, forKey: .approvalCode) ?? ""
    }

    var isRelay: Bool { endpoint.contains("/r/") }
    /// Passed on by another AnyRemote computer (ws://<that computer>/f/<this one>/ws).
    var isForwarded: Bool { endpoint.contains("/f/") }
    /// Through UU Remote: a tunnel on this phone (UUTunnel).
    var isUU: Bool { endpoint.hasPrefix("127.0.0.1:") || endpoint.hasPrefix("ws://127.0.0.1:") }
}

/// A computer found on the LAN or Tailscale (mobilecore.NearbyHost).
struct NearbyHost: Codable, Identifiable, Equatable {
    var hostID: String
    var name: String
    var endpoint: String
    var source: String // "lan", "tailscale", "relay", or "uu"
    var hasGUI: Bool
    var via: String? // for "relay": the computer that passes the connection on

    var id: String { hostID }

    enum CodingKeys: String, CodingKey {
        case hostID = "host_id", name, endpoint, source, hasGUI = "has_gui", via
    }
}

/// A device on the account (the account service's /v1/me).
/// A computer of the account's on the built-in gateway (relay.HostStatus).
struct GatewayHost: Codable, Equatable {
    var hostID: String
    var hostname: String
    var online: Bool

    enum CodingKeys: String, CodingKey {
        case hostID = "host_id", hostname, online
    }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        hostID = try c.decode(String.self, forKey: .hostID)
        hostname = try c.decodeIfPresent(String.self, forKey: .hostname) ?? ""
        online = try c.decodeIfPresent(Bool.self, forKey: .online) ?? false
    }
}

struct AccountDevice: Codable, Identifiable, Equatable {
    var deviceID: String
    var deviceName: String
    var platform: String
    var lastSeen: Int64
    var isSelf: Bool

    var id: String { deviceID }

    /// Phones and tablets are on the account too, but they aren't computers to control.
    var isPhone: Bool { platform == "ios" || platform == "android" }

    var symbol: String {
        switch platform {
        case "ios": return "iphone"
        case "android": return "smartphone"
        default: return "laptopcomputer"
        }
    }

    enum CodingKeys: String, CodingKey {
        case deviceID = "device_id", deviceName = "device_name", platform, lastSeen = "last_seen", isSelf = "is_self"
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        deviceID = try c.decode(String.self, forKey: .deviceID)
        deviceName = try c.decodeIfPresent(String.self, forKey: .deviceName) ?? ""
        platform = try c.decodeIfPresent(String.self, forKey: .platform) ?? ""
        lastSeen = try c.decodeIfPresent(Int64.self, forKey: .lastSeen) ?? 0
        isSelf = try c.decodeIfPresent(Bool.self, forKey: .isSelf) ?? false
    }
}

/// A way to sign in to the account (account.IdentitySummary).
struct AccountIdentity: Codable, Equatable, Identifiable {
    var id: String
    var provider: String
    var email: String?
    var username: String?

    /// What to show under the provider's name.
    var detail: String {
        if let u = username, !u.isEmpty { return u }
        if let e = email, !e.isEmpty { return e }
        return "已绑定"
    }
}

/// What the account calls answer (mobilecore.AccountStatus).
struct AccountStatus: Codable, Equatable {
    var deviceStatus: String
    var approvalCode: String
    var recoveryCode: String
    var usernames: [String]
    var identities: [AccountIdentity]
    var devices: [AccountDevice]
    /// The account's nickname, or a name its sign-ins give; nameSet when it isn't such a fallback.
    var name: String
    var nameSet: Bool
    /// The account's picture: AppModel.avatar holds it once fetched.
    var avatarURL: String

    var active: Bool { deviceStatus == "active" }

    /// The account's sign-in with provider ("password", "github", "google", "apple"), if any.
    func identity(_ provider: String) -> AccountIdentity? { identities.first { $0.provider == provider } }

    enum CodingKeys: String, CodingKey {
        case deviceStatus = "device_status", approvalCode = "approval_code", recoveryCode = "recovery_code", usernames, identities, devices
        case name, nameSet = "name_set", avatarURL = "avatar_url"
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        deviceStatus = try c.decodeIfPresent(String.self, forKey: .deviceStatus) ?? ""
        approvalCode = try c.decodeIfPresent(String.self, forKey: .approvalCode) ?? ""
        recoveryCode = try c.decodeIfPresent(String.self, forKey: .recoveryCode) ?? ""
        usernames = try c.decodeIfPresent([String].self, forKey: .usernames) ?? []
        identities = try c.decodeIfPresent([AccountIdentity].self, forKey: .identities) ?? []
        devices = try c.decodeIfPresent([AccountDevice].self, forKey: .devices) ?? []
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        nameSet = try c.decodeIfPresent(Bool.self, forKey: .nameSet) ?? false
        avatarURL = try c.decodeIfPresent(String.self, forKey: .avatarURL) ?? ""
    }
}

/// The ways the account service takes a sign-in (account.Providers); only what the app uses.
struct AccountProviders: Decodable, Equatable {
    var github: Bool
    var google: Bool
    /// Sign in with Apple through the system sheet (the service takes this app's bundle ID).
    var apple: Bool
    var discord: Bool
    var x: Bool
    var vercel: Bool
    /// Passkeys, on the account service's page.
    var passkey: Bool
    /// Sign-up with an email and password, verified by a mailed link.
    var email: Bool

    private struct ClientID: Decodable { var client_id: String? }
    private struct GoogleClients: Decodable { var ios_client_id: String? }
    enum CodingKeys: String, CodingKey { case github, google, apple, discord, x, vercel, passkey, email, googleClients = "google_clients" }

    init(github: Bool = false, google: Bool = false, apple: Bool = false, discord: Bool = false, x: Bool = false, vercel: Bool = false,
         passkey: Bool = false, email: Bool = false) {
        self.github = github
        self.google = google
        self.apple = apple
        self.discord = discord
        self.x = x
        self.vercel = vercel
        self.passkey = passkey
        self.email = email
    }

    /// Any web sign-in besides a passkey.
    var anyWeb: Bool { github || google || discord || x || vercel }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let gh = try c.decodeIfPresent(ClientID.self, forKey: .github)
        github = !(gh?.client_id ?? "").isEmpty
        let dc = try c.decodeIfPresent(ClientID.self, forKey: .discord)
        discord = !(dc?.client_id ?? "").isEmpty
        x = !((try c.decodeIfPresent(ClientID.self, forKey: .x))?.client_id ?? "").isEmpty
        vercel = !((try c.decodeIfPresent(ClientID.self, forKey: .vercel))?.client_id ?? "").isEmpty
        passkey = try c.decodeIfPresent(Bool.self, forKey: .passkey) ?? false
        apple = try c.decodeIfPresent(Bool.self, forKey: .apple) ?? false
        email = try c.decodeIfPresent(Bool.self, forKey: .email) ?? false
        let gc = try c.decodeIfPresent(GoogleClients.self, forKey: .googleClients)
        google = (try c.decodeIfPresent(Bool.self, forKey: .google) ?? false) && !(gc?.ios_client_id ?? "").isEmpty
    }
}

/// A web sign-in, through the system's web-auth sheet.
enum OAuthProvider: String, Sendable {
    case github, google, apple, discord, x, vercel, passkey
}

/// How an email sign-in or sign-up failed, when the screen does something about it
/// (mobilecore.AccountErrorKind).
enum AccountErrorKind: String {
    case unverified, taken, otherProvider = "other_provider", wrongPassword = "wrong_password", locked
}

/// A device asking to join the account; both screens show `code`.
/// One of the account's sign-ins, from its history (mobilecore AccountSignInsJSON), newest first.
struct SignInRecord: Decodable, Identifiable, Equatable {
    var at: Date
    var deviceID: String
    var deviceName: String
    var platform: String
    var provider: String
    var ip: String
    var location: String
    var thisDevice: Bool
    var id: String { "\(deviceID)-\(at.timeIntervalSince1970)" }

    enum CodingKeys: String, CodingKey {
        case at, deviceID = "device_id", deviceName = "device_name", platform, provider, ip, location, thisDevice = "this_device"
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let raw = try c.decode(String.self, forKey: .at)
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        at = f.date(from: raw) ?? ISO8601DateFormatter().date(from: raw) ?? .distantPast
        deviceID = try c.decodeIfPresent(String.self, forKey: .deviceID) ?? ""
        deviceName = try c.decodeIfPresent(String.self, forKey: .deviceName) ?? ""
        platform = try c.decodeIfPresent(String.self, forKey: .platform) ?? ""
        provider = try c.decodeIfPresent(String.self, forKey: .provider) ?? ""
        ip = try c.decodeIfPresent(String.self, forKey: .ip) ?? ""
        location = try c.decodeIfPresent(String.self, forKey: .location) ?? ""
        thisDevice = try c.decodeIfPresent(Bool.self, forKey: .thisDevice) ?? false
    }

    var symbol: String {
        switch platform {
        case "ios", "android": return "iphone"
        case "": return deviceName.localizedCaseInsensitiveContains("phone") ? "iphone" : "laptopcomputer"
        default: return "laptopcomputer"
        }
    }

    /// How it signed in, as a person reads it.
    var way: String {
        switch provider {
        case "password": return "用户名密码"
        case "email": return "邮箱"
        case "github": return "GitHub"
        case "google": return "Google"
        case "apple": return "Apple"
        case "discord": return "Discord"
        case "x": return "X"
        case "vercel": return "Vercel"
        case "passkey": return "Passkey"
        default: return provider
        }
    }
}

struct PendingApproval: Codable, Identifiable, Equatable {
    var id: String
    var deviceName: String
    var platform: String
    var code: String

    enum CodingKeys: String, CodingKey { case id, deviceName = "device_name", platform, code }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        deviceName = try c.decodeIfPresent(String.self, forKey: .deviceName) ?? ""
        platform = try c.decodeIfPresent(String.self, forKey: .platform) ?? ""
        code = try c.decodeIfPresent(String.self, forKey: .code) ?? ""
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
