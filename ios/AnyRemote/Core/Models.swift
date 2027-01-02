import Foundation
import Mobilecore
import SwiftUI

// The Go core's JSON (mobilecore, internal/protocol), decoded. Fields the app
// doesn't use yet are left out; unknown keys are ignored.

struct HostInfo: Codable, Equatable {
    var hostID: String = ""
    var hostname: String = ""
    var os: String = ""
    var hasGUI: Bool = false
    var version = ""
    var deviceGroup = false
    var upgradeForPairing: Bool { !version.isEmpty && !deviceGroup }
    var screenRecordingGranted: Bool = false
    var accessibilityGranted: Bool = false
    /// A successful handshake does not imply that macOS will allow capture or input.
    var desktopPermissionHelp: String? {
        guard os == "darwin", hasGUI else { return nil }
        var zh: [String] = []
        var en: [String] = []
        if !screenRecordingGranted {
            zh.append("「屏幕录制」")
            en.append("Screen Recording")
        }
        if !accessibilityGranted {
            zh.append("「辅助功能」")
            en.append("Accessibility")
        }
        guard !zh.isEmpty else { return nil }
        return say(
            "请在电脑的「系统设置 › 隐私与安全性」中为 SnowRemote 开启" + zh.joined(separator: "和") + "，按提示重新打开应用。",
            "Allow " + en.joined(separator: " and ") + " for SnowRemote in System Settings › Privacy & Security on the Mac, then reopen the app as prompted."
        )
    }

    var desktopUnavailable: String {
        let name = hostname.isEmpty ? say("电脑", "the computer") : hostname
        if let help = desktopPermissionHelp {
            return say(
                "已连接到\(name)，" + (screenLocked ? "电脑已锁屏。" : "暂时无法打开桌面。") + help,
                "Connected to \(name). " + (screenLocked ? "The computer is locked. " : "The desktop isn’t available right now. ") + help
            )
        }
        if screenLocked {
            return say("已连接到\(name)，电脑已锁屏。请先解锁，再轻点电脑卡片。",
                       "Connected to \(name), which is locked. Unlock it first, then tap the computer card.")
        }
        if !hasGUI {
            return say("已连接到\(name)，这台电脑没有图形桌面，可从工作台打开终端。",
                       "Connected to \(name). This computer has no graphical desktop — open a terminal from the Workspace tab.")
        }
        return say("已连接到\(name)，暂时没有可用的显示器。请确认电脑的显示器已唤醒，再轻点电脑卡片。",
                   "Connected to \(name), with no active display right now. Make sure its display is awake, then tap the computer card.")
    }

    var screenLocked: Bool = false
    var sessionDisconnected = false
    var canUnlock: Bool = false
    var loginUser: String = ""
    var resizedWindows: Int = 0
    /// The power actions the computer can do (PowerAction raw values).
    var power: [String] = []
    /// How to wake it over its network when it sleeps or is off (远程唤醒).
    var wake: [WakeTarget] = []
    /// It is set to wake for network access.
    var wakeReady = false
    /// It types speech into windows, into the text box with the focus.
    var windowVoice = false
    var microphone = false
    var skydive = false
    /// It goes between its desktops (Spaces) when asked, and lists its installed apps.
    var spaces = false
    var spaceCount = 0
    var currentSpace = 0
    var spaceNames: [String] = []
    var canStepSpace: Bool { spaces && spaceCount > 1 }
    var appList = false
    /// It tells when another window is in front.
    var frontWindow = false
    /// The window in front when its system lets no mouse or keys through because of it: on Windows,
    /// one that runs as administrator.
    var gameInput = false
    var inputBlockedBy = ""

    enum CodingKeys: String, CodingKey {
        case hostID = "host_id", hostname, os, version, deviceGroup = "device_group"
        case hasGUI = "has_gui"
        case screenRecordingGranted = "screen_recording_granted"
        case accessibilityGranted = "accessibility_granted"
        case screenLocked = "screen_locked", sessionDisconnected = "session_disconnected"
        case canUnlock = "can_unlock", loginUser = "login_user"
        case resizedWindows = "resized_windows"
        case power, wake
        case wakeReady = "wake_ready", windowVoice = "window_voice"
        case microphone, skydive, spaces, appList = "app_list", frontWindow = "front_window"
        case spaceCount = "space_count", currentSpace = "current_space", spaceNames = "space_names"
        case gameInput = "game_input"
        case inputBlockedBy = "input_blocked_by"
    }

    init() {}

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hostID = try c.decodeIfPresent(String.self, forKey: .hostID) ?? ""
        hostname = try c.decodeIfPresent(String.self, forKey: .hostname) ?? ""
        os = try c.decodeIfPresent(String.self, forKey: .os) ?? ""
        version = try c.decodeIfPresent(String.self, forKey: .version) ?? ""
        deviceGroup = try c.decodeIfPresent(Bool.self, forKey: .deviceGroup) ?? false
        power = try c.decodeIfPresent([String].self, forKey: .power) ?? []
        wake = try c.decodeIfPresent([WakeTarget].self, forKey: .wake) ?? []
        wakeReady = try c.decodeIfPresent(Bool.self, forKey: .wakeReady) ?? false
        windowVoice = try c.decodeIfPresent(Bool.self, forKey: .windowVoice) ?? false
        microphone = try c.decodeIfPresent(Bool.self, forKey: .microphone) ?? false
        skydive = try c.decodeIfPresent(Bool.self, forKey: .skydive) ?? false
        spaceCount = try c.decodeIfPresent(Int.self, forKey: .spaceCount) ?? 0
        currentSpace = try c.decodeIfPresent(Int.self, forKey: .currentSpace) ?? 0
        spaceNames = try c.decodeIfPresent([String].self, forKey: .spaceNames) ?? []
        spaces = try c.decodeIfPresent(Bool.self, forKey: .spaces) ?? false
        frontWindow = try c.decodeIfPresent(Bool.self, forKey: .frontWindow) ?? false
        appList = try c.decodeIfPresent(Bool.self, forKey: .appList) ?? false
        gameInput = try c.decodeIfPresent(Bool.self, forKey: .gameInput) ?? false
        inputBlockedBy = try c.decodeIfPresent(String.self, forKey: .inputBlockedBy) ?? ""
        hasGUI = try c.decodeIfPresent(Bool.self, forKey: .hasGUI) ?? false
        screenRecordingGranted = try c.decodeIfPresent(Bool.self, forKey: .screenRecordingGranted) ?? false
        accessibilityGranted = try c.decodeIfPresent(Bool.self, forKey: .accessibilityGranted) ?? false
        screenLocked = try c.decodeIfPresent(Bool.self, forKey: .screenLocked) ?? false
        sessionDisconnected = try c.decodeIfPresent(Bool.self, forKey: .sessionDisconnected) ?? false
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
    var otherSpace = false // on a desktop the computer isn't showing now

    var id: UInt32 { windowID }

    enum CodingKeys: String, CodingKey {
        case windowID = "window_id", appName = "app_name", title, minimized, focused, bounds
        case originalBounds = "original_bounds"
        case aiStatus = "ai_status"
        case otherSpace = "other_space"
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
        otherSpace = try c.decodeIfPresent(Bool.self, forKey: .otherSpace) ?? false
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

    var id: UInt32 { displayID }

    enum CodingKeys: String, CodingKey { case displayID = "display_id", name, main, bounds }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        displayID = try c.decode(UInt32.self, forKey: .displayID)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? "显示器"
        main = try c.decodeIfPresent(Bool.self, forKey: .main) ?? false
        bounds = try c.decodeIfPresent(Rect.self, forKey: .bounds) ?? Rect()
    }
}

/// How the picture is doing: what the computer sent in the last second.
struct StreamStats: Decodable, Equatable {
    func networkMs(control: Int?) -> Int? {
        switch via {
        case "websocket": return control
        case "webrtc", "tailnet-udp": return mediaRTTMs.flatMap { $0 > 0 ? $0 : nil }
        default: return nil
        }
    }

    var fps: Double
    var kbPerFrame: Double
    var deliveryMs: Double
    var width: Int
    var height: Int
    var direct: Bool
    // Older computers send fewer of these.
    var via: String?
    var mediaRTTMs: Int?
    /// From a picture taken to here, not yet decoded; and what came a second.
    var responseMs: Double?
    var frameMs: Double?
    var recvFPS: Double?
    var recvKBps: Double?
    var lossPct: Double?
    var codec: String?
    var encoder: String?
    var encoderIs: String?
    var capture: String?
    var appVersion: String?
    var system: String?
    var clientIP: String?
    var hostIP: String?
    var route: String?
    var sealed: Bool?

    enum CodingKeys: String, CodingKey {
        case fps, width, height, direct, via, codec, encoder, capture, system, route, sealed
        case kbPerFrame = "kb_per_frame", deliveryMs = "delivery_ms", lossPct = "loss_pct"
        case mediaRTTMs = "media_rtt_ms"
        case responseMs = "response_ms"
        case frameMs = "frame_ms", recvFPS = "recv_fps", recvKBps = "recv_kbps"
        case appVersion = "app_version", clientIP = "client_ip", hostIP = "host_ip"
        case encoderIs = "encoder_is"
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

/// An app the computer can open, running or not.
struct InstalledApp: Codable, Identifiable, Equatable {
    var id: String
    var name: String
}

struct AppEntry: Codable, Identifiable, Equatable {
    var id: String
    var name: String
    var category: String
    var installedGUI: Bool
    var installedCLI: Bool
    var windowVoice: String?
    var windows: [WindowInfo]

    var isAICoding: Bool { category == "ai_coding" }

    /// How speech to this app's window behaves: "submit" (pure AI chat apps), "type" (AI IDEs &
    /// agent terminals), or nil (generic desktop apps). Falls back by app ID on older hosts.
    var effectiveWindowVoice: String? {
        if let v = windowVoice, !v.isEmpty { return v }
        if ["claude", "codex", "goose", "opencode"].contains(id) { return "submit" }
        if isAICoding { return "type" }
        return nil
    }

    enum CodingKeys: String, CodingKey {
        case id, name, category
        case installedGUI = "installed_gui", installedCLI = "installed_cli"
        case windowVoice = "window_voice"
        case windows
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? id
        category = try c.decodeIfPresent(String.self, forKey: .category) ?? "general"
        installedGUI = try c.decodeIfPresent(Bool.self, forKey: .installedGUI) ?? false
        installedCLI = try c.decodeIfPresent(Bool.self, forKey: .installedCLI) ?? false
        windowVoice = try c.decodeIfPresent(String.self, forKey: .windowVoice)
        windows = try c.decodeIfPresent([WindowInfo].self, forKey: .windows) ?? []
    }

    init(id: String, name: String, windows: [WindowInfo] = []) {
        self.id = id
        self.name = name
        category = "general"
        installedGUI = true
        installedCLI = false
        windowVoice = nil
        self.windows = windows
    }
}

struct TermSession: Codable, Identifiable, Hashable {
    /// How the agent in it takes speech: the recording, or only text. nil: no agent to speak to.
    enum Voice: String { case audio, text }

    var sessionID: String
    var title: String
    var running: Bool
    var aiStatus: AIStatus? // an AI agent in the terminal: what it's doing, read from its screen
    var clients = 0 // devices attached to it right now (phones, iPads, the computer)
    var voice: Voice?
    var atPrompt = false // the shell waits for a command, nothing runs in it

    /// Without an AI at work in it: a command runs, or nothing does.
    var doing: String { atPrompt || aiStatus == .idle ? "空闲" : "运行中" }

    var id: String { sessionID }

    // One terminal is one session, whatever its status says this second (it's a navigation value).
    static func == (a: TermSession, b: TermSession) -> Bool { a.sessionID == b.sessionID }
    func hash(into h: inout Hasher) { h.combine(sessionID) }

    enum CodingKeys: String, CodingKey {
        case sessionID = "session_id", title, running, clients, voice
        case aiStatus = "ai_status"
        case atPrompt = "at_prompt"
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionID = try c.decode(String.self, forKey: .sessionID)
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        running = try c.decodeIfPresent(Bool.self, forKey: .running) ?? false
        aiStatus = AIStatus(rawValue: try c.decodeIfPresent(String.self, forKey: .aiStatus) ?? "")
        clients = try c.decodeIfPresent(Int.self, forKey: .clients) ?? 0
        atPrompt = try c.decodeIfPresent(Bool.self, forKey: .atPrompt) ?? false
        voice = Voice(rawValue: try c.decodeIfPresent(String.self, forKey: .voice) ?? "")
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

    /// The app whose window is in front; nil from a computer that doesn't tell when that changes.
    var frontApp: AppEntry? { host.frontWindow ? apps.first { $0.windows.contains(where: \.focused) } : nil }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        host = try c.decodeIfPresent(HostInfo.self, forKey: .host) ?? HostInfo()
        apps = try c.decodeIfPresent([AppEntry].self, forKey: .apps) ?? []
        sessions = try c.decodeIfPresent([TermSession].self, forKey: .sessions) ?? []
        displays = try c.decodeIfPresent([DisplayInfo].self, forKey: .displays) ?? []
    }

    enum CodingKeys: String, CodingKey { case host, apps, sessions, displays }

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
    var errorDetail: String = ""
    var errorMessage: String = ""
    var updateTarget: String = ""
    /// While connected: back from the background, and the computer hasn't answered yet.
    var checking: Bool = false
    /// While connecting: the computer is asking its person to let this phone in, showing these digits too.
    var approvalCode: String = ""
    /// While connecting: what is being tried now, when the first way didn't work.
    var note: String = ""
    /// "tailnet": through this app's own Tailscale node; then tailnetPath is "direct" or "derp" (a
    /// Tailscale relay, region tailnetAddr), "" until known.
    var route: String = ""
    var tailnetPath: String = ""
    var tailnetAddr: String = ""
    var tailnetEndpoint: String = ""

    var isConnecting: Bool { phase == .connecting }
    /// Connected, and the computer answers.
    var answers: Bool { phase == .connected && !checking }

    enum CodingKeys: String, CodingKey {
        case phase, endpoint, host, p2p, checking, note
        case errorCode = "error_code", errorDetail = "error_detail", errorMessage = "error_message", approvalCode = "approval_code"
        case updateTarget = "update_target"
        case route, tailnetPath = "tailnet_path", tailnetAddr = "tailnet_addr"
        case tailnetEndpoint = "tailnet_endpoint"
    }

    init() {}

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        phase = try c.decodeIfPresent(Phase.self, forKey: .phase) ?? .idle
        endpoint = try c.decodeIfPresent(String.self, forKey: .endpoint) ?? ""
        host = try c.decodeIfPresent(HostInfo.self, forKey: .host) ?? HostInfo()
        p2p = try c.decodeIfPresent(Bool.self, forKey: .p2p) ?? false
        errorCode = try c.decodeIfPresent(String.self, forKey: .errorCode) ?? ""
        errorDetail = try c.decodeIfPresent(String.self, forKey: .errorDetail) ?? ""
        errorMessage = try c.decodeIfPresent(String.self, forKey: .errorMessage) ?? ""
        updateTarget = try c.decodeIfPresent(String.self, forKey: .updateTarget) ?? ""
        checking = try c.decodeIfPresent(Bool.self, forKey: .checking) ?? false
        approvalCode = try c.decodeIfPresent(String.self, forKey: .approvalCode) ?? ""
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
        route = try c.decodeIfPresent(String.self, forKey: .route) ?? ""
        tailnetPath = try c.decodeIfPresent(String.self, forKey: .tailnetPath) ?? ""
        tailnetAddr = try c.decodeIfPresent(String.self, forKey: .tailnetAddr) ?? ""
        tailnetEndpoint = try c.decodeIfPresent(String.self, forKey: .tailnetEndpoint) ?? ""
    }

    /// The WebRTC path can be up even while signaling still goes over a relay.
    var throughRelay: Bool { !p2p && (route == "relay" || (route == "tailnet" && tailnetPath == "derp")) }

    func routeLabel(short: Bool = false) -> String {
        if p2p { return short ? "P2P" : "P2P 直连" }
        if route == "relay" { return "跨网中继" }
        if route == "wireguard" { return "WireGuard" }
        if route == "tailnet" && tailnetPath == "derp" {
            return short || tailnetAddr.isEmpty ? "Tailscale 中继" : "Tailscale 中继（\(tailnetAddr)）"
        }
        if route == "tailnet" || ServerRoute.of(FoundService.address(endpoint)) == .tailscale { return "Tailscale" }
        return short ? "局域网" : "局域网直连"
    }
}

/// A computer found on the LAN or Tailscale (mobilecore.NearbyHost).
struct NearbyHost: Codable, Identifiable, Equatable {
    var hostID: String
    var name: String
    var endpoint: String
    var source: String // "lan", "tailscale" or "group"
    var hasGUI: Bool
    var upgradeForPairing: Bool?

    var id: String { hostID }

    enum CodingKeys: String, CodingKey {
        case hostID = "host_id", name, endpoint, source, hasGUI = "has_gui", upgradeForPairing = "upgrade_for_pairing"
    }
}

/// What a computer is called here, unless the user named it: what it calls itself now, else what it did
/// when last connected, else what the account has, which is only its name the day it signed in ("Mac",
/// if a network called it that). A host name's .local isn't part of it.
func computerName(now: String?, last: String?, account: String?) -> String {
    for n in [now, last == "电脑" ? nil : last, account] {
        guard var n, !n.isEmpty else { continue }
        if n.hasSuffix(".local") { n.removeLast(6) }
        if !n.isEmpty { return n }
    }
    return "电脑"
}

/// A device on the account (the account service's /v1/me).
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
    var accountID: String
    var deviceStatus: String
    var approvalCode: String
    var usernames: [String]
    var identities: [AccountIdentity]
    var devices: [AccountDevice]
    /// The account's nickname, or a name its sign-ins give; nameSet when it isn't such a fallback.
    var name: String
    var nameSet: Bool
    /// The account's picture: AppModel.avatar holds it once fetched.
    var avatarURL: String
    /// The way this phone signed in ("github", …); "" when not known.
    var provider: String
    /// Set when binding a way to sign in found that it is another account's: nothing was added.
    var merge: MergeOffer?

    /// The other account, which can be merged into this one.
    struct MergeOffer: Codable, Equatable {
        var provider: String
        var identities: [AccountIdentity]
        var devices: [String]
    }

    var active: Bool { deviceStatus == "active" }

    /// The account's sign-in with provider ("password", "github", "google", "apple"), if any.
    func identity(_ provider: String) -> AccountIdentity? { identities.first { $0.provider == provider } }

    enum CodingKeys: String, CodingKey {
        case accountID = "account_id", deviceStatus = "device_status", approvalCode = "approval_code", usernames, identities, devices
        case name, nameSet = "name_set", avatarURL = "avatar_url"
        case provider, merge
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        accountID = try c.decodeIfPresent(String.self, forKey: .accountID) ?? ""
        deviceStatus = try c.decodeIfPresent(String.self, forKey: .deviceStatus) ?? ""
        approvalCode = try c.decodeIfPresent(String.self, forKey: .approvalCode) ?? ""
        usernames = try c.decodeIfPresent([String].self, forKey: .usernames) ?? []
        identities = try c.decodeIfPresent([AccountIdentity].self, forKey: .identities) ?? []
        devices = try c.decodeIfPresent([AccountDevice].self, forKey: .devices) ?? []
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        nameSet = try c.decodeIfPresent(Bool.self, forKey: .nameSet) ?? false
        avatarURL = try c.decodeIfPresent(String.self, forKey: .avatarURL) ?? ""
        provider = try c.decodeIfPresent(String.self, forKey: .provider) ?? ""
        merge = try c.decodeIfPresent(MergeOffer.self, forKey: .merge)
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
    var anyWeb: Bool { github || google || apple || x }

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
    /// Not the AnyRemote account: the built-in Tailscale node's sign-in, the other account a computer takes.
    case tailscale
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
    var way: String { Self.wayName(provider) }

    static func wayName(_ provider: String) -> String {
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

/// A member of the local device group.
struct GroupDevice: Codable, Identifiable, Equatable {
    var deviceID: String
    var deviceName: String
    var platform: String
    var lastSeen: Int64
    var online: Bool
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
        case deviceID = "device_id", deviceName = "device_name", platform, online, lastSeen = "last_seen", isSelf = "is_self"
    }

    init(id: String, name: String, platform: String, isSelf: Bool = false, online: Bool = false) {
        deviceID = id
        deviceName = name
        self.platform = platform
        self.isSelf = isSelf
        self.online = online
        lastSeen = 0
    }

    // Keep live group status when both directories list the same key.
    static func merged(_ members: [GroupDevice], account: [AccountDevice]) -> [GroupDevice] {
        var devices = members
        var seen = Set(members.map(\.id))
        for d in account where !d.id.isEmpty && seen.insert(d.id).inserted {
            var row = GroupDevice(id: d.id, name: d.deviceName, platform: d.platform, isSelf: d.isSelf)
            row.lastSeen = d.lastSeen
            devices.append(row)
        }
        return devices
    }

    // A new installation has no group record until the first approval.
    static func ordered(_ devices: [GroupDevice], local: GroupDevice) -> [GroupDevice] {
        let me = devices.first(where: \.isSelf) ?? local
        let others = devices.filter { !$0.isSelf && $0.id != local.id && $0.id != me.id }
        return [me] + others.sorted { ($0.deviceName, $0.id) < ($1.deviceName, $1.id) }
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        deviceID = try c.decode(String.self, forKey: .deviceID)
        deviceName = try c.decodeIfPresent(String.self, forKey: .deviceName) ?? ""
        platform = try c.decodeIfPresent(String.self, forKey: .platform) ?? ""
        lastSeen = try c.decodeIfPresent(Int64.self, forKey: .lastSeen) ?? 0
        online = try c.decodeIfPresent(Bool.self, forKey: .online) ?? false
        isSelf = try c.decodeIfPresent(Bool.self, forKey: .isSelf) ?? false
    }
}

struct DeviceGroup: Decodable, Equatable {
    var devices: [GroupDevice]?
    var connected: Bool?
}

struct WakeTarget: Codable, Equatable {
    var mac: String
    var broadcast: String?
    var wired: Bool?
}

struct SavedComputer: Codable, Identifiable, Equatable {
    var hostID: String
    var name: String
    var endpoints: String // comma-separated, raced
    var lastConnected: Date
    var tailnetEndpoint: String? = nil
    var magicDNS: String? = nil

    // A hint is for discovery only. It has to answer before it joins the dial candidates.
    var discoveryEndpoints: String {
        guard let ep = tailnetEndpoint, !ep.isEmpty,
              !endpoints.split(separator: ",").contains(Substring(ep)) else { return endpoints }
        return endpoints.isEmpty ? ep : endpoints + "," + ep
    }

    /// Only remember an authenticated service endpoint, never an ephemeral
    /// WebRTC candidate or Tailscale's public UDP mapping.
    struct DirectHint: Codable, Equatable {
        let endpoint: String
        let at: Date
    }
    var directHint: DirectHint? = nil

    // A hint only changes the dial order. It cannot add an address to this computer.
    func preferredEndpoint(in candidates: String) -> String {
        guard let hint = directHint,
              candidates.split(separator: ",").contains(Substring(hint.endpoint)) else { return "" }
        return hint.endpoint
    }

    mutating func noteRoute(_ state: ConnectionState, now: Date = Date()) {
        guard state.answers, state.host.hostID == hostID, !state.endpoint.isEmpty,
              endpoints.split(separator: ",").contains(Substring(state.endpoint)) else { return }
        // A direct media path can coexist with a relayed control connection.
        // It does not imply that the control endpoint was direct.
        if state.route == "wireguard" || (state.route == "tailnet" && state.tailnetPath == "direct") ||
            (state.route.isEmpty && ServerRoute.of(FoundService.address(state.endpoint)) == .lan) {
            directHint = DirectHint(endpoint: state.endpoint, at: now)
        }
    }

    /// How to wake it (远程唤醒), as it said when last connected.
    var wake: [WakeTarget]? = nil
    var wakeReady: Bool? = nil

    var id: String { hostID }
}

/// A computer's own settings on this phone (编辑); nil follows what the app uses for all of them.
struct ComputerPrefs: Codable, Equatable {
    /// 连接方式 (ConnectWay).
    var way: String?
    /// 隐私屏保 while watching its whole desktop.
    var privacy: Bool?
    /// How its whole desktop fits the phone (PortraitMode).
    var mode: String?
    /// How a single window of it shows (PortraitMode).
    var windowMode: String?
    /// 显示方向: turned a quarter, for an upright phone held sideways.
    var turned: Bool?
    /// How much its phone-shaped screen has on it (ScreenRoom).
    var room: String?
    /// The size of its screen with 自定义 (ScreenSize).
    var size: String?
    /// 画质 (StreamQuality).
    var quality: String?
    /// Its sound plays on the phone while its picture is watched.
    var sound: Bool?
    /// 剪贴板同步: text copied on it goes on the phone's clipboard.
    var clipboard: Bool?
    /// 操作方式 on its whole desktop (ControlMode).
    var controlMode: String?
    /// 摇杆布局 (JoystickAction).
    var joystickAction: String?
    /// 左摇杆按键 (LeftStickKeys).
    var leftStickKeys: String?
    /// 摇杆指针速度 (JoystickSpeed).
    var joystickSpeed: String?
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

/// A server reached over SSH (mobilecore/ssh.go): it doesn't run SnowRemote, the phone opens a shell on it.
struct SSHHost: Codable, Identifiable, Hashable {
    var id: String = ""
    var name: String = ""
    var addr: String = ""
    var port: Int = 22
    var user: String = ""
    var auth: String = "key" // "key", "private" or "password"
    var label: String = ""   // the name, or user@addr
    var target: String = ""  // user@addr[:port]
    var kind: String = "ssh" // "ssh", "vnc" or "rdp"

    /// A remote desktop (VNC or RDP) rather than an SSH terminal.
    var isDesktop: Bool { kind == "vnc" || kind == "rdp" }

    /// Name shown in lists and headers without exposing raw server IPs or usernames.
    var displayTitle: String {
        let n = name.trimmingCharacters(in: .whitespacesAndNewlines)
        if !n.isEmpty { return n }
        let rawHost: String = {
            if !addr.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                return addr.trimmingCharacters(in: .whitespacesAndNewlines)
            }
            let base = label.isEmpty ? target : label
            let noUser = base.split(separator: "@", maxSplits: 1).last.map(String.init) ?? base
            if noUser.hasPrefix("["), let end = noUser.firstIndex(of: "]") {
                return String(noUser[noUser.index(after: noUser.startIndex)..<end])
            }
            if let colon = noUser.lastIndex(of: ":"), noUser.firstIndex(of: ":") == colon {
                return String(noUser[..<colon])
            }
            return noUser
        }()
        return Self.maskIP(rawHost)
    }

    /// Clean protocol/auth summary for server rows (keeps raw IP/user@host out of home lists).
    var summaryText: String {
        if isDesktop { return "\(kind.uppercased()) · 远程桌面" }
        if auth == "private" { return say("SSH · 私钥", "SSH · Private key") }
        return auth == "password" ? "SSH · 密码登录" : "SSH · 本机密钥"
    }

    private static func maskIP(_ host: String) -> String {
        let parts = host.split(separator: ".", omittingEmptySubsequences: false)
        if parts.count == 4, parts.allSatisfy({ !$0.isEmpty && $0.allSatisfy(\.isNumber) }) {
            return "\(parts[0]).•••.\(parts[3])"
        }
        if host.contains(":") {
            let first = host.split(separator: ":").first.map(String.init) ?? ""
            return first.isEmpty ? "IPv6 主机" : "\(first):•••"
        }
        return host.isEmpty ? "服务器" : host
    }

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
/// What an ssh command pasted into the add-server form says (mobilecore.ParseSSHCommand).
struct SSHCommandTarget: Decodable {
    let ok: Bool
    let addr: String
    let port: Int
    let user: String
    let key_file: String
    let message: String
}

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

/// Why a computer couldn't be connected to: a word or two for its card, and the whole of it for the
/// panel the card opens.
struct ConnectFailure: Identifiable, Equatable {
    /// On the card's corner.
    let label: String
    let reason: String
    /// What to do about it.
    let tip: String
    /// Offer pairing guidance for a phone outside a device group.
    let offerSignIn: Bool
    /// The computer was reached: it isn't offline, whatever the list knows.
    let answered: Bool
    /// Not reached, and the phone isn't on Tailscale: away from home that is the way there.
    let offerTailscale: Bool
    /// No reachable endpoint was discovered for this computer: offer direct IP entry.
    var offerManualAddress = false
    var offerDesktopUpdate = false
    var offerClientUpdate = false
    /// Nothing the person can surely put right: 反馈 is offered. One that was refused says what to do.
    var offerFeedback = false
    var id: String { label + reason }

    init(_ s: ConnectionState, signedOut: Bool, onTailscale: Bool = false) {
        let approval = say("请登录同一账号，或在同一局域网内重新连接并在电脑上点「允许」。", "Sign in to the same account, or reconnect on the same local network and click Allow on the computer.")
        let missingPrompt = say("若电脑没有弹出确认窗口，请先解锁电脑，检查是否允许局域网连接，并将电脑端更新到最新版。", "If no prompt appears, unlock the computer, check that local requests are allowed and update SnowRemote on the computer.")
        switch s.errorCode {
        case MobilecoreErrCodeUpgradeRequired:
            if s.updateTarget != "client" {
                label = say("请更新电脑端", "Update desktop app")
                reason = say("请在这台电脑上安装最新版 SnowRemote，然后重新连接。", "Install the latest SnowRemote on this computer, then reconnect.")
                tip = say("在电脑上访问 snowremote.com 下载，无需删除已保存的设备。", "Visit snowremote.com on the computer. You can keep your saved devices.")
                offerDesktopUpdate = true
            } else {
                label = say("请更新本机", "Update this device")
                reason = say("请在这台设备上更新 SnowRemote，然后重新连接。", "Update SnowRemote on this device, then reconnect.")
                tip = ""
                offerClientUpdate = true
            }
            offerSignIn = false
            answered = true
            offerTailscale = false
        case MobilecoreErrCodeHostDisconnected:
            label = say("已断开", "Disconnected")
            reason = say("对方电脑已断开连接。", "The remote computer ended the connection.")
            tip = ""
            offerSignIn = false
            answered = true
            offerTailscale = false
        case MobilecoreErrCodeNotOnAccount:
            label = say("需要授权", "Approval required")
            reason = approval
            tip = missingPrompt
            offerDesktopUpdate = true
            offerSignIn = true
            answered = true
            offerTailscale = false
        case MobilecoreErrCodeWrongHost:
            label = say("主机身份不匹配", "Host identity mismatch")
            reason = say("该地址响应的设备与目标电脑身份不符，已中止连接。", "A different computer responded at this address. Connection stopped.")
            tip = say("若该电脑近期重装过系统或客户端，请将其移除后重新添加。", "If SnowRemote was reinstalled on that computer, remove it here and add it again.")
            offerSignIn = false
            answered = false
            offerTailscale = false
            offerFeedback = true
        case MobilecoreErrCodeDenied:
            switch s.errorDetail {
            case MobilecoreErrDetailVerifyFailed:
                label = say("连接校验失败", "Verification failed")
                reason = say("无法验证本次连接，已停止连接。", "The connection could not be verified and was stopped.")
                tip = say("请确认电脑和本机上的 SnowRemote 都已更新，再重新连接。", "Check that SnowRemote is up to date on both devices, then reconnect.")
                offerDesktopUpdate = true
                offerSignIn = false
            case MobilecoreErrDetailApprovalRequired:
                label = say("需要授权", "Approval required")
                reason = approval
                tip = missingPrompt
                offerDesktopUpdate = true
                offerSignIn = true
            case MobilecoreErrDetailApprovalTimeout:
                label = say("授权超时", "Approval timed out")
                reason = say("电脑未在规定时间内确认连接。请重新连接并在电脑上点「允许」。", "No one approved the request in time. Reconnect and click Allow on the computer.")
                tip = missingPrompt
                offerDesktopUpdate = true
                offerSignIn = false
            default:
                label = say("连接失败", "Connection failed")
                reason = s.errorMessage
                tip = say("登录同一账号后可直接连接；若使用局域网弹窗确认，请等待 30 秒后点「重新连接」。", "Sign in to the same account to connect directly, or wait 30 seconds before trying again.")
                offerSignIn = true
            }
            answered = true
            offerTailscale = false
        default:
            let self_ = s.errorCode == MobilecoreErrCodeSelf
            let reachedHost = s.errorDetail == MobilecoreErrDetailAppNotRunning
            offerTailscale = !self_ && !onTailscale
            offerSignIn = !self_ && signedOut
            if s.errorCode == MobilecoreErrCodeNetwork, s.endpoint.isEmpty {
                label = say("未找到可用地址", "No reachable address")
                reason = say("这台电脑可能未打开 SnowRemote，或与手机不在同一网络。", "This computer may not have SnowRemote open, or is on another network.")
                tip = onTailscale
                    ? say("SnowRemote 账号不含中继功能：跨网请确认电脑端也已启用同一「内置 Tailscale」；若使用系统 Tailscale 等其他组网，可点下方直接输入电脑 IP 连接。",
                          "SnowRemote accounts have no relay: make sure built-in Tailscale is enabled on the computer too, or enter its IP below if using system Tailscale / another VPN.")
                    : say("SnowRemote 账号不含中继功能：跨网请在两端启用同一「内置 Tailscale」；若使用系统 Tailscale 等其他组网，可点下方直接输入电脑 IP 连接。",
                          "SnowRemote accounts have no relay: enable built-in Tailscale on both devices across networks, or enter its IP below if using system Tailscale / another VPN.")
                offerManualAddress = true
            } else if !self_ && signedOut && !reachedHost {
                label = say("连接失败", "Connection failed")
                reason = say("当前网络无法连接电脑。", "The computer is unreachable.")
                tip = say("请检查电脑是否在线、SnowRemote 是否正在运行，以及两端网络是否互通。", "Check that the computer is online, SnowRemote is running and both devices can reach each other.")
            } else {
                label = say("连接失败", "Connection failed")
                reason = say(s.errorMessage, self_ ? "Cannot connect to this device itself." : "Could not reach the computer.")
                tip = self_ ? "" : say("请确认电脑已开机并运行 SnowRemote；跨网请开启内置 Tailscale 或处于同一网络。", "Check that the computer is on and running SnowRemote. Across networks, enable built-in Tailscale or join the same network.")
            }
            answered = false
            offerFeedback = !self_
        }
    }
}
