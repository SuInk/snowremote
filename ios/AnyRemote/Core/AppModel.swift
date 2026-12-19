import Foundation
import Mobilecore
import Security
import SwiftUI

/// Hears the Go core, on its goroutines, and hands each event to the model on the main thread.
private final class CoreListener: NSObject, MobilecoreListenerProtocol {
    weak var model: AppModel?

    func onEvent(_ kind: String?, payload: String?) {
        guard let kind, let data = payload?.data(using: .utf8) else { return }
        DispatchQueue.main.async { [weak self] in
            self?.model?.handle(kind: kind, data: data)
        }
    }
}

/// A computer the user can connect to: one they connected to before, or one found on the LAN or the
/// tailnet, merged by host ID.
struct Computer: Identifiable, Equatable {
    enum Reach: Equatable { case lan, tailscale, offline }

    var id: String // host ID
    var name: String
    var reach: Reach
    var saved: SavedComputer?
    var nearby: NearbyHost?
}

@MainActor
final class AppModel: ObservableObject {
    enum Tab: Hashable { case computers, windows, terminals, me }

    @Published var tab: Tab = .computers
    /// The 电脑 panel, opened from the computer capsule atop 窗口 and 终端.
    @Published var showComputers = false
    @Published private(set) var connection = ConnectionState()
    @Published private(set) var snapshot: StateSnapshot?
    @Published private(set) var rttMs: Int?
    @Published private(set) var nearby: [NearbyHost] = []
    /// Found by the Go core (UDP broadcast, Tailscale) and by Bonjour, merged into nearby.
    private var coreNearby: [NearbyHost] = []
    private var bonjourNearby: [NearbyHost] = []
    private let bonjour = BonjourBrowser()
    @Published private(set) var saved: [SavedComputer] = []
    @Published var alert: String?
    /// Unlocking the computer's screen: the last news, what is saved, and the password sheet.
    @Published private(set) var unlockStatus: UnlockStatus?
    @Published private(set) var unlockSettings = UnlockSettings()
    @Published var unlockSheet = false
    /// The port forwarding sheet is up.
    @Published var portForwardSheet = false
    /// The computer's files (电脑文件) sheet is up.
    @Published var filesSheet = false
    /// Downloads and uploads of the file browser, by id: how far along (0–1).
    @Published var transferProgress: [String: Double] = [:]

    /// The window shown full screen, if any.
    @Published var streaming: StreamTarget? {
        didSet {
            if oldValue?.isDesktop == true, streaming == nil {
                // Back from the desktop: the list shows it as it was left.
                Task { @MainActor [weak self] in
                    try? await Task.sleep(for: .milliseconds(800))
                    self?.requestScreenStill()
                }
            }
            if let t = streaming, !t.isDesktop {
                markSeen(window: t.window.windowID)
                noteRecent(t)
            }
            saveLastOpen()
            if let t = streaming, t.isDesktop {
                lastDisplay[connection.host.hostID] = t.window.windowID
            }
            syncAudio()
        }
    }

    /// 远程声音: the computer's sound plays while one of its windows or its desktop is shown.
    /// On unless turned off.
    @Published var soundOn: Bool = UserDefaults.standard.object(forKey: "remoteSound") as? Bool ?? true {
        didSet {
            UserDefaults.standard.set(soundOn, forKey: "remoteSound")
            syncAudio()
        }
    }
    private let audioPlayer = AudioPlayer()
    private var audioWanted = false

    private func syncAudio() {
        let want = soundOn && streaming != nil
        guard want != audioWanted else { return }
        audioWanted = want
        if want {
            audioPlayer.start()
            core?.setAudioSink(audioPlayer)
        } else {
            audioPlayer.stop()
        }
        core?.setAudio(want)
    }


    /// The display last watched on each computer, by host ID: the whole desktop opens on it.
    private var lastDisplay: [String: UInt32] {
        get { (UserDefaults.standard.dictionary(forKey: "lastDisplay") as? [String: Int] ?? [:]).mapValues { UInt32($0) } }
        set { UserDefaults.standard.set(newValue.mapValues { Int($0) }, forKey: "lastDisplay") }
    }

    /// The computer's screens to choose from (a hook for screens that aren't the person's own).
    func screens(_ displays: [DisplayInfo]) -> [DisplayInfo] { displays }

    /// The display the whole desktop opens on: the one last watched on this computer, else the
    /// main one.
    func preferredDisplay(_ displays: [DisplayInfo]) -> DisplayInfo? {
        let list = screens(displays)
        if let id = lastDisplay[connection.host.hostID], let d = list.first(where: { $0.displayID == id }) { return d }
        return list.first(where: \.main) ?? list.first
    }

    /// A display's name for buttons: numbered when there are several, and when two share a name.
    func displayLabel(_ d: DisplayInfo, in displays: [DisplayInfo]) -> String {
        let list = screens(displays)
        guard list.count > 1, let i = list.firstIndex(of: d) else { return d.name }
        return "\(i + 1) · \(d.name)" + (d.main ? "（主）" : "")
    }
    /// An app asked for from a quick action, link or Shortcut, to open once its computer is
    /// connected and lists a window of it; when it was asked for, and whether it was launched.
    private var pendingApp: (link: RemoteAppLink, since: Date, launched: Bool, dialed: Bool)?
    /// Apps opened lately, newest first (quick actions, Shortcuts).
    @Published private(set) var recentApps: [RemoteAppLink] = RecentApps.load()
    /// The last click on the computer landed in a text box of this window (counted, so a second
    /// click in one brings the keyboard back too).
    @Published var textBoxClicked: (window: UInt32, count: Int) = (0, 0)
    /// AI apps and agents that finished while you weren't looking ("w:<window>" / "t:<session>"):
    /// they show 待回复 until opened, and count in the tab badges.
    @Published private(set) var unseen: Set<String> = []
    private var lastAIStatus: [String: AIStatus] = [:]

    /// A file on its way to the computer (the progress capsule), and files shared in from other apps.
    @Published var upload: Upload?
    var currentUploadID = ""
    @Published var incomingFiles: [URL]?

    /// How the picture is doing, from the computer, once a second while streaming.
    @Published var streamStats: StreamStats?
    /// The terminals tab's navigation: the open terminal, if any.
    @Published var terminalPath: [TermSession] = [] {
        didSet { for t in terminalPath { markSeen(session: t.sessionID) } }
    }
    /// A terminal asked for, to open as soon as the computer lists it.
    private var pendingTerminal: (title: String, after: Set<String>)?
    /// Icons of the connected computer's apps, by app ID.
    @Published private(set) var icons: [String: UIImage] = [:]
    /// The last still of each computer's whole screen, by host ID: the computers list's pictures.
    @Published private(set) var screenStills: [String: UIImage] = [:]
    /// Each computer's desktop picture, kept from when it was last connected: shown while it's offline.
    @Published private(set) var wallpapers: [String: UIImage] = [:]
    /// The last still of each of the connected computer's windows, by window ID.
    @Published private(set) var thumbnails: [UInt32: UIImage] = [:]
    private var thumbnailsAskedAt = Date.distantPast
    /// The window rows on screen in the windows list: only their stills are asked for.
    private var visibleThumbnailRows = Set<UInt32>()

    /// Servers added for SSH terminals.
    @Published private(set) var sshHosts: [SSHHost] = []

    let core: MobilecoreCore?
    private let listener = CoreListener()
    /// This app's own Tailscale node (Tailnet.swift).
    @Published var tailnet = TailnetStatus()
    @Published var wireguard = WireGuardStatus()
    var tailnetWantLogin = false
    var tailnetOpened = ""
    let tailnetWebAuth = WebAuth()
    /// The endpoints of the computer being connected to, remembered with it once connected.
    private var pendingEndpoints = ""
    /// The app is in front (reconnecting only happens then).
    private var active = false
    /// Reconnecting by itself after a connection that was up dropped: to which computer, how many
    /// tries so far, and the next one waiting.
    private var reconnectHostID = ""
    private var reconnectTries = 0
    private var reconnectTask: Task<Void, Never>?
    /// The window last shown, put back after the app was closed in the background (once).
    private var restoreLastOpen = true
    /// The window being put back at launch: shown full screen, but the tabs stay on 电脑.
    private var restoringLastOpen = false
    /// A computer was just tapped in the list: show its whole desktop once its first state comes,
    /// unless a window is opened by then. (Connecting by itself at launch stays on the list.)
    private var openDesktopNext = false
    /// The phone already connected by itself to the one computer online (once each time it comes
    /// to the front), and when it came to the front.
    private var autoPicked = false
    private var activeSince = Date()

    init() {
        let dir = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("anyremote", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        var err: NSError?
        core = MobilecoreNewCore(dir.path, UIDevice.current.userInterfaceIdiom == .pad ? "iPad" : "iPhone", listener, &err)
        listener.model = self
        Self.forgetOldAccount()
        StreamQuality.migrateFullChroma()
        _ = NetworkWatch.shared // start watching, so 画质「自动」knows the network by the first stream
        bonjour.onChange = { [weak self] list in
            self?.bonjourNearby = list
            self?.mergeNearby()
        }
        if let data = UserDefaults.standard.data(forKey: "savedComputers"),
           let list = try? JSONDecoder().decode([SavedComputer].self, from: data) {
            saved = Self.collapseReplaced(list)
            if saved.count != list.count { persistSaved() }
        }
        loadSSHHosts()
        startTailnetIfOn()
        startWireGuardIfOn()
        // `-startTab settings` on the launch command line (devicectl, Xcode): open on 设置.
        if UserDefaults.standard.string(forKey: "startTab") == "settings" { tab = .me }
        #if DEBUG
        // Tests only: connect straight to a computer and show its desktop (simctl launch with
        // SIMCTL_CHILD_ANYREMOTE_TEST_CONNECT=host:port).
        if let ep = ProcessInfo.processInfo.environment["ANYREMOTE_TEST_CONNECT"], !ep.isEmpty {
            openDesktopNext = ProcessInfo.processInfo.environment["ANYREMOTE_TEST_FILES"] == nil
            filesSheet = ProcessInfo.processInfo.environment["ANYREMOTE_TEST_FILES"] != nil
            connect(endpoints: ep)
        }
        #endif
        if core == nil {
            alert = "启动失败：" + (err?.localizedDescription ?? "无法创建本机身份")
        }
    }

    // MARK: - Lifecycle

    /// The refresh on the computers page: looks for computers afresh, and updates the connected
    /// one's state and screen still.
    func refreshComputers() {
        core?.stopDiscovery()
        bonjour.stop()
        core?.startDiscovery()
        bonjour.start()
        if connection.phase == .connected {
            refreshState()
            requestScreenStill()
        }
    }

    /// Starts looking for computers and reconnects to the last one, at launch and on returning to
    /// the foreground.
    func becameActive() {
        active = true
        autoPicked = false
        activeSince = Date()
        core?.startDiscovery()
        bonjour.start()
        reopenLastWindow()
        switch connection.phase {
        case .connected, .connecting:
            return
        case .failed where connection.errorCode != MobilecoreErrCodeLost && reconnectTries == 0:
            return // a refusal, which a retry won't fix
        default:
            if reconnectTries > 0, !reconnectHostID.isEmpty {
                reconnectTask?.cancel()
                reconnectTask = nil
                redial(reconnectHostID)
            } else if let last = saved.max(by: { $0.lastConnected < $1.lastConnected }) {
                connect(endpoints: last.endpoints, name: last.name, hostID: last.hostID)
            }
        }
    }

    func wentToBackground() {
        active = false
        // No picture while nobody looks: the computer lifts its privacy curtain. Asked here, not
        // only by the stream's own screen (which may not be showing), with a moment granted to send
        // it before the app is put to sleep.
        if streaming != nil, let core {
            var task = UIBackgroundTaskIdentifier.invalid
            task = UIApplication.shared.beginBackgroundTask { UIApplication.shared.endBackgroundTask(task) }
            Task.detached {
                core.stopStream()
                try? await Task.sleep(for: .seconds(2))
                await MainActor.run { UIApplication.shared.endBackgroundTask(task) }
            }
        }
        reconnectTask?.cancel() // tried again on coming back
        reconnectTask = nil
        core?.stopDiscovery()
        bonjour.stop()
        // Forwarded ports listen on this phone's loopback, where other apps could reach them: they
        // live only while the app is in front.
        core?.stopAllForwards()
        // Leaving the app: windows resized for the phone go back to their size on the computer.
        if (snapshot?.host.resizedWindows ?? 0) > 0 { restore(nil) }
    }

    /// One entry per computer: Bonjour's addresses first (they work on a real iPhone), then the
    /// core's, for Tailscale and hosts too old to register with Bonjour.
    private func mergeNearby() {
        var byID: [String: NearbyHost] = [:]
        for h in coreNearby { byID[h.hostID] = h }
        for h in bonjourNearby {
            if var known = byID[h.hostID] {
                let eps = (h.endpoint.split(separator: ",") + known.endpoint.split(separator: ","))
                    .map(String.init).reduce(into: [String]()) { if !$0.contains($1) { $0.append($1) } }
                known.endpoint = eps.joined(separator: ",")
                known.source = known.source == "tailscale" ? "tailscale" : "lan"
                byID[h.hostID] = known
            } else {
                byID[h.hostID] = h
            }
        }
        let me = deviceID
        nearby = byID.values.filter { $0.hostID != me }.sorted { $0.name < $1.name }
    }

    // MARK: - Events

    fileprivate func handle(kind: String, data: Data) {
        let dec = JSONDecoder()
        switch kind {
        case MobilecoreEventTailnet:
            tailnetChanged(data)
        case MobilecoreEventWireGuard:
            wireguardChanged(data)
        case MobilecoreEventState:
            guard let s = try? dec.decode(ConnectionState.self, from: data) else { return }
            let was = connection.phase
            connection = s
            switch s.phase {
            case .connected:
                remember(s)
                let reconnected = reconnectTries > 0 && s.host.hostID == reconnectHostID
                stopReconnecting()
                // Back after a drop: stay where you were (the window open, the same tab).
                // Picked in the 电脑 panel or tab: close it and show the computer's windows (from
                // 电脑 or 设置, on to 窗口; switching from 窗口 or 终端 stays put).
                if was != .connected, !reconnected {
                    showComputers = false
                }
            case .failed:
                if s.errorCode == MobilecoreErrCodeLost {
                    reconnectHostID = s.host.hostID
                    scheduleReconnect()
                } else if reconnectTries > 0, s.errorCode == MobilecoreErrCodeNetwork {
                    scheduleReconnect() // not back yet: try again in a while
                } else {
                    stopReconnecting()
                }
                icons = [:]
                thumbnails = [:]
                snapshot = nil
                rttMs = nil
                if let p = pendingApp {
                    pendingApp = nil
                    alert = "连不上\(p.link.hostName.isEmpty ? "电脑" : p.link.hostName)，没能打开 \(p.link.appName)"
                }
            case .idle:
                snapshot = nil
                rttMs = nil
            case .connecting:
                break
            }
        case MobilecoreEventSnapshot:
            if let s = try? dec.decode(StateSnapshot.self, from: data) {
                if s.host.screenLocked, snapshot?.host.screenLocked != true, unlockStatus?.phase != .working {
                    unlockStatus = nil // a new lock: forget how the last one went
                }
                noteAIStatus(s)
                let first = snapshot == nil
                snapshot = s
                if first { requestScreenStill() }
                loadUnlockSettings()
                loadIcons(for: s)
                loadThumbnails(for: s)
                openPendingTerminal(in: s)
                openPendingApp(in: s)
                openDesktopIfNew(s)
            }
        case MobilecoreEventUnlock:
            if let u = try? dec.decode(UnlockStatus.self, from: data) {
                unlockStatus = u
                if u.wrongPassword { unlockSheet = true }
                loadUnlockSettings()
            }
        case MobilecoreEventAppIcon:
            if let r = try? dec.decode([String: String].self, from: data), let id = r["app_id"], let path = r["path"],
               let img = UIImage(contentsOfFile: path) {
                icons[id] = img
            }
        case MobilecoreEventThumbnail:
            if let r = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
               let id = (r["window_id"] as? NSNumber)?.uint32Value, let path = r["path"] as? String,
               let img = UIImage(contentsOfFile: path) {
                if id == 0xFFFF_FFFF {
                    if !connection.host.hostID.isEmpty { wallpapers[connection.host.hostID] = img }
                } else if id & 0x8000_0000 != 0 {
                    if !connection.host.hostID.isEmpty { screenStills[connection.host.hostID] = img }
                } else {
                    thumbnails[id] = img
                }
            }
        case MobilecoreEventFileProgress:
            noteUploadProgress(data)
        case MobilecoreEventStreamStats:
            // A still picture sends nothing: keep showing the last second that had frames.
            if let st = try? dec.decode(StreamStats.self, from: data), st.fps > 0 { streamStats = st }
        case MobilecoreEventTextFocus:
            if let t = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
               t["editable"] as? Bool == true, let id = (t["window_id"] as? NSNumber)?.uint32Value {
                textBoxClicked = (id, textBoxClicked.count + 1)
            }
        case MobilecoreEventRTT:
            if let r = try? dec.decode([String: Int].self, from: data) { rttMs = r["ms"] }
        case MobilecoreEventNearby:
            if let list = try? dec.decode([NearbyHost].self, from: data) {
                coreNearby = list
                mergeNearby()
                connectToOnlyComputer()
            }
        default:
            break
        }
    }

    /// How the connection gets there: "Tailscale 直连", "P2P 直连", "局域网".
    func route(short: Bool = false) -> String {
        let c = connection
        if c.route == "wireguard" { return short ? "WireGuard" : "WireGuard 直连" }
        if c.route == "tailnet" {
            switch c.tailnetPath {
            case "direct": return short ? "Tailscale" : "Tailscale 直连"
            case "derp": return short ? "Tailscale 中继" : "经 Tailscale 中继（\(c.tailnetAddr)）"
            default: return "Tailscale"
            }
        }
        if c.p2p { return short ? "P2P" : "P2P 直连" }
        return short ? "局域网" : "局域网直连"
    }

    // MARK: - AI status

    /// Something that was working and now isn't finished while you weren't looking: remember it
    /// until you open it.
    private func noteAIStatus(_ s: StateSnapshot) {
        var now: [String: AIStatus] = [:]
        for w in s.apps.flatMap(\.windows) { if let st = w.aiStatus { now["w:\(w.windowID)"] = st } }
        for t in s.sessions { if let st = t.aiStatus { now["t:\(t.sessionID)"] = st } }
        let open = streaming.map { "w:\($0.window.windowID)" }
        for (key, st) in now {
            if st == .working || st == .approval {
                unseen.remove(key)
            } else if lastAIStatus[key] == .working, key != open, !terminalPath.contains(where: { "t:\($0.sessionID)" == key }) {
                unseen.insert(key)
            }
        }
        unseen = unseen.filter { now[$0] != nil } // gone: forget it
        lastAIStatus = now
    }

    func status(of w: WindowInfo) -> AIStatus? {
        guard let st = w.aiStatus else { return nil }
        return st == .idle && unseen.contains("w:\(w.windowID)") ? .waiting : st
    }

    func status(of t: TermSession) -> AIStatus? {
        guard let st = t.aiStatus else { return nil }
        return st == .idle && unseen.contains("t:\(t.sessionID)") ? .waiting : st
    }

    func markSeen(window id: UInt32) { unseen.remove("w:\(id)") }
    func markSeen(session id: String) { unseen.remove("t:\(id)") }

    /// Windows that want you (a yes/no, or finished and unseen): the 窗口 tab's badge.
    var windowsNeedingYou: Int {
        (snapshot?.apps.flatMap(\.windows) ?? []).filter { status(of: $0)?.needsYou == true }.count
    }

    /// Terminals whose agent wants you: the 终端 tab's badge.
    var terminalsNeedingYou: Int {
        (snapshot?.sessions ?? []).filter { status(of: $0)?.needsYou == true }.count
    }

    // MARK: - Connecting

    /// The computer being dialed, before it says who it is: the list shows it under its name.
    @Published var dialing: (id: String, name: String) = ("", "")

    func connect(endpoints: String, name: String = "", hostID: String = "") {
        stopReconnecting()
        dialing = (hostID, name)
        pendingEndpoints = endpoints
        core?.connect(endpoints)
    }

    /// Switching from one computer to another from the 窗口 or 终端 tab (or a remote window): you
    /// stay on the tab you're on.
    /// A computer tapped in the list: its whole desktop, connecting first when it isn't yet.
    func switchTo(_ c: Computer) {
        // The one already connected (or connecting) isn't dialed again: after a failure or a
        // disconnect the last computer is still in `connection.host`, and tapping it must try again.
        let live = connection.phase == .connected || connection.isConnecting
        if live && c.id == connection.host.hostID {
            if connection.phase == .connected, let s = snapshot,
               let d = preferredDisplay(s.displays) {
                streaming = .desktop(d)
            } else {
                openDesktopNext = true
            }
            return
        }
        streaming = nil
        terminalPath = []
        openDesktopNext = true
        connect(c)
    }

    func connect(_ c: Computer) {
        connect(endpoints: endpoints(for: c), name: c.name, hostID: c.id)
    }

    /// Why the last try failed, when it was this computer it tried.
    func failure(_ c: Computer) -> String? {
        let s = connection
        guard s.phase == .failed, !s.errorMessage.isEmpty else { return nil }
        let tried = (!s.host.hostID.isEmpty && s.host.hostID == c.id) ||
            (!s.endpoint.isEmpty && endpoints(for: c).split(separator: ",").contains(Substring(s.endpoint)))
        return tried ? s.errorMessage : nil
    }

    /// Everywhere a computer might answer: nearby addresses first, then the saved ones.
    private func endpoints(for c: Computer) -> String {
        var eps: [String] = []
        if let n = c.nearby { eps.append(contentsOf: n.endpoint.split(separator: ",").map(String.init)) }
        if let s = c.saved {
            for e in s.endpoints.split(separator: ",").map(String.init) where !eps.contains(e) { eps.append(e) }
        }
        return eps.joined(separator: ",")
    }

    func disconnect() {
        stopReconnecting()
        core?.disconnect()
    }

    // MARK: - Reconnecting

    /// Tries the dropped computer again, soon at first and then every 10 seconds, while the app is
    /// in front: a Wi-Fi blip or the computer restarting needs no tap to get back.
    private func scheduleReconnect() {
        guard active, !reconnectHostID.isEmpty, reconnectTask == nil else { return }
        let delays: [Double] = [0.5, 1, 2, 3, 5, 8]
        let wait = reconnectTries < delays.count ? delays[reconnectTries] : 10
        reconnectTries += 1
        let hostID = reconnectHostID
        reconnectTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(wait))
            guard let self, !Task.isCancelled else { return }
            self.reconnectTask = nil
            guard self.active, self.connection.phase == .failed, self.reconnectHostID == hostID else { return }
            self.redial(hostID)
        }
    }

    private func redial(_ hostID: String) {
        let all = computers.mine + computers.nearbyOnly
        if let c = all.first(where: { $0.id == hostID }) {
            pendingEndpoints = endpoints(for: c)
        } else if let s = saved.first(where: { $0.hostID == hostID }) {
            pendingEndpoints = s.endpoints
        }
        guard !pendingEndpoints.isEmpty else { return }
        core?.connect(pendingEndpoints)
    }

    private func stopReconnecting() {
        reconnectTask?.cancel()
        reconnectTask = nil
        reconnectTries = 0
        reconnectHostID = ""
    }

    // MARK: - Straight to the desktop

    /// Right after connecting to a computer, its whole desktop, not the list of its windows: unless
    /// something else (a window put back, an app asked for) is opening, or it has no display.
    private func openDesktopIfNew(_ s: StateSnapshot) {
        guard openDesktopNext, connection.phase == .connected else { return }
        openDesktopNext = false
        guard streaming == nil, pendingApp == nil,
              let d = preferredDisplay(s.displays) else { return }
        streaming = .desktop(d)
    }

    /// Just opened and not connected (never connected anywhere, or the last computer isn't there):
    /// connect by itself when exactly one of the person's computers is online, as there is nothing
    /// to choose.
    private func connectToOnlyComputer() {
        guard active, !autoPicked, Date().timeIntervalSince(activeSince) < 20 else { return }
        switch connection.phase {
        case .connected, .connecting: return
        case .failed where connection.errorCode != MobilecoreErrCodeNetwork && connection.errorCode != MobilecoreErrCodeLost:
            return // refused: not a computer that isn't there
        default: break
        }
        let online = nearby.filter { $0.hasGUI }
        guard online.count == 1, let only = online.first else { return }
        autoPicked = true
        connect(endpoints: only.endpoint, name: only.name, hostID: only.hostID)
    }

    // MARK: - The window last open

    private func saveLastOpen() {
        guard let t = streaming, !t.isDesktop else {
            UserDefaults.standard.removeObject(forKey: "lastOpen")
            return
        }
        let host = connection.host
        let link = RemoteAppLink(hostID: host.hostID, hostName: host.hostname.isEmpty ? "电脑" : host.hostname,
                                 appID: t.app.id, appName: t.app.name)
        if let data = try? JSONEncoder().encode(link) {
            UserDefaults.standard.set(data, forKey: "lastOpen")
            UserDefaults.standard.set(Date(), forKey: "lastOpenAt")
        }
    }

    /// At launch: the window that was open when the app was last put away (and closed by the
    /// system since), if that was in the last half hour.
    private func reopenLastWindow() {
        guard restoreLastOpen else { return }
        restoreLastOpen = false
        guard streaming == nil, pendingApp == nil,
              let data = UserDefaults.standard.data(forKey: "lastOpen"),
              let link = try? JSONDecoder().decode(RemoteAppLink.self, from: data),
              let at = UserDefaults.standard.object(forKey: "lastOpenAt") as? Date,
              Date().timeIntervalSince(at) < 30 * 60 else { return }
        if let last = saved.max(by: { $0.lastConnected < $1.lastConnected }), last.hostID != link.hostID {
            return // another computer was used since
        }
        restoringLastOpen = true
        open(app: link)
    }

    func refreshState() {
        core?.refreshState()
    }

    func launchApp(_ app: AppEntry) {
        core?.launchApp(app.id)
    }

    // MARK: - Unlocking

    func loadUnlockSettings() {
        guard let json = core?.unlockSettingsJSON(),
              let s = try? JSONDecoder().decode(UnlockSettings.self, from: Data(json.utf8)) else { return }
        if s != unlockSettings { unlockSettings = s }
    }

    /// Unlocks with the saved password, or asks for it when none is saved.
    func unlockNow() {
        if core?.unlockWithSaved() != true { unlockSheet = true }
    }

    /// Sends the password typed in the sheet. Returns an error to show, or nil.
    func unlock(password: String, save: Bool, auto: Bool) -> String? {
        guard let core else { return "核心未启动" }
        do {
            try core.unlock(password, save: save, autoUnlock: auto)
        } catch {
            return error.localizedDescription
        }
        loadUnlockSettings()
        return nil
    }

    func setAutoUnlock(_ on: Bool) {
        core?.setAutoUnlock(on)
        loadUnlockSettings()
    }

    func forgetUnlock() {
        core?.forgetUnlock()
        loadUnlockSettings()
    }

    // MARK: - SSH servers

    func loadSSHHosts() {
        guard let json = core?.sshHostsJSON(), let data = json.data(using: .utf8),
              let list = try? JSONDecoder().decode([SSHHost].self, from: data) else { return }
        sshHosts = list
    }

    /// Adds or changes a server; the core's message (in Chinese) when it can't.
    func saveSSHHost(_ h: SSHHost) -> String? {
        guard let core else { return "核心未启动" }
        let obj: [String: Any] = ["id": h.id, "name": h.name, "addr": h.addr, "port": h.port, "user": h.user, "auth": h.auth]
        guard let data = try? JSONSerialization.data(withJSONObject: obj), let json = String(data: data, encoding: .utf8) else {
            return "保存失败"
        }
        var err: NSError?
        _ = core.saveSSHHost(json, error: &err)
        if let err { return err.localizedDescription }
        loadSSHHosts()
        return nil
    }

    func removeSSHHost(_ h: SSHHost) {
        core?.removeSSHHost(h.id)
        loadSSHHosts()
    }

    /// This phone's key, as a line for a server's ~/.ssh/authorized_keys.
    var sshPublicKey: String { core?.sshPublicKey() ?? "" }

    // MARK: - Terminals

    /// Starts a terminal on the computer (a shell, or an AI CLI by its app ID) and opens it.
    func createTerminal(preset: String, title: String) {
        guard let core else { return }
        pendingTerminal = (title, Set(snapshot?.sessions.map(\.sessionID) ?? []))
        tab = .terminals
        core.createTerminal(preset, title: title, cols: 80, rows: 30)
        refreshSoon()
    }

    func killTerminal(_ s: TermSession) {
        core?.killTerminal(s.sessionID)
        terminalPath.removeAll { $0.sessionID == s.sessionID }
        refreshSoon()
    }

    // MARK: - Apps on their own

    /// Opens one app of a computer full screen: connects to that computer if it isn't the one
    /// connected, launches the app if it has no window, then shows its window.
    func open(app link: RemoteAppLink) {
        pendingApp = (link, Date(), false, false)
        let here = connection.phase == .connected && (link.hostID.isEmpty || connection.host.hostID == link.hostID)
        if here {
            if let s = snapshot { openPendingApp(in: s) }
            return
        }
        // Already connecting (just opened, reconnecting to the last computer): see who answers.
        if connection.isConnecting { return }
        streaming = nil
        let all = computers.mine + computers.nearbyOnly
        if let c = all.first(where: { $0.id == link.hostID }) {
            pendingApp?.dialed = true
            connect(c)
        } else {
            pendingApp = nil
            alert = "没找到\(link.hostName.isEmpty ? "这台电脑" : link.hostName)，先在「电脑」里连上它"
        }
    }

    private func openPendingApp(in s: StateSnapshot) {
        guard let p = pendingApp else { return }
        if !p.link.hostID.isEmpty, s.host.hostID != p.link.hostID {
            if p.dialed { return } // the old computer's last news; the app's one is on its way
            pendingApp = nil
            open(app: p.link) // connected to another computer: go to the app's one
            return
        }
        guard let app = s.apps.first(where: { $0.id == p.link.appID }) else {
            pendingApp = nil
            alert = "电脑上没有 \(p.link.appName)"
            return
        }
        let wins = app.windows.sorted { ($0.focused ? 0 : $0.minimized ? 2 : 1) < ($1.focused ? 0 : $1.minimized ? 2 : 1) }
        if let w = wins.first {
            pendingApp = nil
            if !restoringLastOpen { tab = .windows } // at launch the app opens on 电脑
            restoringLastOpen = false
            streaming = StreamTarget(app: app, window: w)
            return
        }
        if !p.launched {
            pendingApp?.launched = true
            launchApp(app)
            refreshSoon()
        } else if Date().timeIntervalSince(p.since) > 25 {
            pendingApp = nil
            alert = "\(p.link.appName) 没有打开窗口"
        } else {
            refreshSoon()
        }
    }

    private func noteRecent(_ t: StreamTarget) {
        let host = connection.host
        let link = RemoteAppLink(hostID: host.hostID, hostName: host.hostname.isEmpty ? "电脑" : host.hostname,
                                 appID: t.app.id, appName: t.app.name)
        var list = recentApps.filter { $0.id != link.id }
        list.insert(link, at: 0)
        recentApps = Array(list.prefix(RecentApps.limit))
        RecentApps.save(recentApps)
        RecentApps.publishQuickActions(recentApps)
    }

    private func openPendingTerminal(in s: StateSnapshot) {
        guard let p = pendingTerminal else { return }
        if let new = s.sessions.last(where: { !p.after.contains($0.sessionID) }) {
            pendingTerminal = nil
            terminalPath = [new]
        }
    }

    func focus(_ w: WindowInfo) {
        core?.focusWindow(Int64(w.windowID))
        refreshSoon()
    }

    func restore(_ w: WindowInfo?) {
        core?.restoreWindow(Int64(w?.windowID ?? 0)) // 0: every window the phone resized
        refreshSoon()
    }

    func resize(_ w: WindowInfo, width: Double, height: Double) {
        core?.resizeWindow(Int64(w.windowID), width: width, height: height)
        refreshSoon()
    }

    private func refreshSoon() {
        Task {
            try? await Task.sleep(for: .milliseconds(400))
            core?.refreshState()
        }
    }

    /// Shows the icons saved for this computer and asks it for the ones missing.
    private func loadIcons(for s: StateSnapshot) {
        guard let core else { return }
        var missing: [String] = []
        for app in s.apps where icons[app.id] == nil {
            let path = core.iconPath(app.id)
            if !path.isEmpty, let img = UIImage(contentsOfFile: path) {
                icons[app.id] = img
            } else {
                missing.append(app.id)
            }
        }
        if !missing.isEmpty {
            core.requestAppIcons(missing.joined(separator: ","))
        }
    }

    /// The windows that get a still on the windows page: every app window but the terminals'.
    static func thumbnailWindows(_ s: StateSnapshot) -> [UInt32] {
        s.apps.filter { $0.category != "terminal" }.flatMap { $0.windows.map(\.windowID) }
    }

    /// Shows the stills kept from last time for windows that have none yet, and forgets the ones of
    /// windows that closed.
    private func loadThumbnails(for s: StateSnapshot) {
        guard let core else { return }
        let ids = Set(Self.thumbnailWindows(s))
        if thumbnails.keys.contains(where: { !ids.contains($0) }) {
            thumbnails = thumbnails.filter { ids.contains($0.key) }
        }
        for id in ids where thumbnails[id] == nil {
            let path = core.thumbnailPath(Int64(id))
            if !path.isEmpty, let img = UIImage(contentsOfFile: path) { thumbnails[id] = img }
        }
    }

    /// The still of a computer's screen kept from last time, read once.
    func loadScreenStill(_ hostID: String) {
        guard let core else { return }
        if screenStills[hostID] == nil {
            let path = core.screenStillPath(hostID)
            if !path.isEmpty, let img = UIImage(contentsOfFile: path) { screenStills[hostID] = img }
        }
        if wallpapers[hostID] == nil {
            let wp = core.wallpaperPath(hostID)
            if !wp.isEmpty, let img = UIImage(contentsOfFile: wp) { wallpapers[hostID] = img }
        }
    }

    /// Asks the connected computer for a fresh still of its main screen, for the computers list.
    func requestScreenStill() {
        guard let core, let s = snapshot, connection.phase == .connected,
              let d = s.displays.first(where: \.main) ?? s.displays.first else { return }
        core.requestThumbnails("\(d.displayID),\(UInt32.max)", maxWidth: 640)
    }

    /// Asks the computer for fresh stills of its windows; not more than once every few seconds.
    func requestThumbnails(force: Bool = false) {
        guard !stillApps.isEmpty, let core, let s = snapshot, connection.phase == .connected else { return }
        guard force || Date().timeIntervalSince(thumbnailsAskedAt) > 5 else { return }
        // Only the apps picked to show stills, and of those the rows on screen (the first dozen
        // before any has shown); the computer leaves out stills that haven't changed since it last sent them.
        let all = s.apps.filter { stillApps.contains($0.id) }.flatMap { $0.windows.map(\.windowID) }
        let ids = visibleThumbnailRows.isEmpty ? Array(all.prefix(12)) : all.filter { visibleThumbnailRows.contains($0) }
        guard !ids.isEmpty else { return }
        thumbnailsAskedAt = Date()
        core.requestThumbnails(ids.map(String.init).joined(separator: ","), maxWidth: 360)
    }

    /// A window row scrolled into view (true) or out of it. One that comes in with no still yet
    /// gets its own right away.
    func thumbnailRow(_ id: UInt32, app: String, visible: Bool) {
        if !visible { visibleThumbnailRows.remove(id); return }
        visibleThumbnailRows.insert(id)
        guard stillApps.contains(app), thumbnails[id] == nil, let core, connection.phase == .connected else { return }
        core.requestThumbnails(String(id), maxWidth: 360)
    }

    /// The apps whose windows show a still in the windows list. None by default, to save data;
    /// each is added from its row's menu.
    @Published private(set) var stillApps: Set<String> = Set(UserDefaults.standard.stringArray(forKey: "stillApps") ?? [])

    /// Shows or hides the stills of an app's windows; a newly shown one gets fresh stills at once.
    func setStills(_ on: Bool, for app: String) {
        if on { stillApps.insert(app) } else { stillApps.remove(app) }
        UserDefaults.standard.set(Array(stillApps), forKey: "stillApps")
        if on { requestThumbnails(force: true) }
    }

    /// How long the windows page waits between fresh stills: longer on cellular or a hotspot.
    var thumbnailInterval: Duration { NetworkWatch.shared.metered ? .seconds(60) : .seconds(15) }

    /// The other computers to switch to, for the menu at the top of the windows page.
    var otherComputers: [Computer] {
        let lists = computers
        return (lists.mine + lists.nearbyOnly).filter { $0.id != connection.host.hostID && ($0.reach != .offline || $0.saved != nil) }
    }

    // MARK: - Remembered computers

    private func remember(_ s: ConnectionState) {
        guard !s.host.hostID.isEmpty else { return }
        var eps = pendingEndpoints.split(separator: ",").map(String.init)
        if !s.endpoint.isEmpty, !eps.contains(s.endpoint) { eps.insert(s.endpoint, at: 0) }
        eps.removeAll { $0.hasPrefix("127.0.0.1:") } // a loopback port (an old UU tunnel) never lasts
        let entry = SavedComputer(hostID: s.host.hostID, name: s.host.hostname.isEmpty ? "电脑" : s.host.hostname,
                                  endpoints: eps.joined(separator: ","), lastConnected: Date())
        saved.removeAll { $0.hostID == entry.hostID }
        saved.append(entry)
        saved = Self.collapseReplaced(saved)
        persistSaved()
    }

    /// Drops remembered computers that a newer entry replaced: the same computer name at the same
    /// address under a new ID means the computer's identity was reset (or a test copy ran), and the
    /// old ID will never answer again. An old entry with no usable address left (only a loopback
    /// port, from the UU tunnels of old) goes the same way. Two different computers that share a
    /// name keep their own addresses, so both stay.
    static func collapseReplaced(_ list: [SavedComputer]) -> [SavedComputer] {
        func addresses(_ s: SavedComputer) -> Set<String> {
            Set(s.endpoints.split(separator: ",").map(String.init).filter { !$0.hasPrefix("127.0.0.1:") && !$0.isEmpty })
        }
        var kept: [SavedComputer] = []
        for s in list.sorted(by: { $0.lastConnected > $1.lastConnected }) {
            let mine = addresses(s)
            let replaced = kept.contains { newer in
                newer.name == s.name && (mine.isEmpty || !mine.isDisjoint(with: addresses(newer)))
            }
            if !replaced { kept.append(s) }
        }
        return kept
    }

    func forget(_ c: Computer) {
        saved.removeAll { $0.hostID == c.id }
        persistSaved()
    }

    private func persistSaved() {
        if let data = try? JSONEncoder().encode(saved) {
            UserDefaults.standard.set(data, forKey: "savedComputers")
        }
    }

    /// The computers to list: remembered ones, then the ones only found nearby (LAN, Tailscale).
    var computers: (mine: [Computer], nearbyOnly: [Computer]) {
        var byID: [String: Computer] = [:]
        for s in saved {
            byID[s.hostID] = Computer(id: s.hostID, name: s.name, reach: .offline, saved: s)
        }
        var nearbyOnly: [Computer] = []
        for n in nearby {
            let reach: Computer.Reach = n.source == "tailscale" ? .tailscale : .lan
            if var c = byID[n.hostID] {
                c.nearby = n
                c.reach = reach
                byID[n.hostID] = c
            } else {
                nearbyOnly.append(Computer(id: n.hostID, name: n.name, reach: reach, nearby: n))
            }
        }
        let mine = byID.values.sorted { a, b in
            if (a.reach == .offline) != (b.reach == .offline) { return b.reach == .offline }
            return a.name.localizedStandardCompare(b.name) == .orderedAscending
        }
        return (mine, nearbyOnly)
    }

    var deviceID: String { core?.deviceID() ?? "" }

    /// The AnyRemote account sign-in of old versions, kept in the Keychain: gone with the account.
    private static func forgetOldAccount() {
        let q: [String: Any] = [kSecClass as String: kSecClassGenericPassword,
                                kSecAttrService as String: "net.0oq.anyremote.native"]
        SecItemDelete(q as CFDictionary)
    }
}
