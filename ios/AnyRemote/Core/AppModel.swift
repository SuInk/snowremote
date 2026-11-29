import Foundation
import Mobilecore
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

/// A computer the user can connect to: one they connected to before, one on their account, or one
/// found nearby, merged by host ID.
struct Computer: Identifiable, Equatable {
    enum Reach: Equatable { case lan, tailscale, relay, gateway, offline }

    var id: String // host ID
    var name: String
    var reach: Reach
    var onAccount: Bool
    var saved: SavedComputer?
    var nearby: NearbyHost?
}

/// Asks for a computer's pairing code, when the computer doesn't know this phone yet.
struct PINPrompt: Identifiable, Equatable {
    var id = UUID()
    var endpoint: String
    var hostName: String
    var message: String
}

@MainActor
final class AppModel: ObservableObject {
    enum Tab: Hashable { case windows, terminals, computers, me }

    @Published var tab: Tab = .computers
    @Published private(set) var connection = ConnectionState()
    @Published private(set) var snapshot: StateSnapshot?
    @Published private(set) var rttMs: Int?
    @Published private(set) var nearby: [NearbyHost] = []
    /// Found by the Go core (UDP broadcast, Tailscale) and by Bonjour, merged into nearby.
    private var coreNearby: [NearbyHost] = []
    private var bonjourNearby: [NearbyHost] = []
    private let bonjour = BonjourBrowser()
    @Published private(set) var saved: [SavedComputer] = []
    @Published private(set) var account: AccountInfo?
    @Published private(set) var accountLoading = false
    @Published var accountError: String?
    @Published var pinPrompt: PINPrompt?
    @Published var alert: String?
    /// Unlocking the computer's screen: the last news, what is saved, and the password sheet.
    @Published private(set) var unlockStatus: UnlockStatus?
    @Published private(set) var unlockSettings = UnlockSettings()
    @Published var unlockSheet = false

    /// The window shown full screen, if any.
    @Published var streaming: StreamTarget? {
        didSet { if let w = streaming?.window { markSeen(window: w.windowID) } }
    }
    /// The last click on the computer landed in a text box of this window (counted, so a second
    /// click in one brings the keyboard back too).
    @Published var textBoxClicked: (window: UInt32, count: Int) = (0, 0)
    /// AI apps and agents that finished while you weren't looking ("w:<window>" / "t:<session>"):
    /// they show 待回复 until opened, and count in the tab badges.
    @Published private(set) var unseen: Set<String> = []
    private var lastAIStatus: [String: AIStatus] = [:]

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

    @AppStorage("accountGateway") var accountGateway = ""
    @AppStorage("accountUser") var accountUser = ""
    @Published private(set) var accountToken: String

    let core: MobilecoreCore?
    private let listener = CoreListener()
    /// The endpoints of the computer being connected to, remembered with it once connected.
    private var pendingEndpoints = ""
    private var accountFetchedAt: Date?
    /// The app is in front (reconnecting only happens then).
    private var active = false
    /// Reconnecting by itself after a connection that was up dropped: to which computer, how many
    /// tries so far, and the next one waiting.
    private var reconnectHostID = ""
    private var reconnectTries = 0
    private var reconnectTask: Task<Void, Never>?

    var signedIn: Bool { !accountToken.isEmpty && !accountGateway.isEmpty }

    init() {
        let dir = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("anyremote", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        var err: NSError?
        core = MobilecoreNewCore(dir.path, UIDevice.current.userInterfaceIdiom == .pad ? "iPad" : "iPhone", listener, &err)
        accountToken = Keychain.get("accountToken") ?? ""
        listener.model = self
        bonjour.onChange = { [weak self] list in
            self?.bonjourNearby = list
            self?.mergeNearby()
        }
        if let data = UserDefaults.standard.data(forKey: "savedComputers"),
           let list = try? JSONDecoder().decode([SavedComputer].self, from: data) {
            saved = list
        }
        if core == nil {
            alert = "启动失败：" + (err?.localizedDescription ?? "无法创建本机身份")
        }
    }

    // MARK: - Lifecycle

    /// Starts looking for computers and reconnects to the last one, at launch and on returning to
    /// the foreground.
    func becameActive() {
        active = true
        core?.startDiscovery()
        bonjour.start()
        refreshAccountIfStale()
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
                connect(endpoints: last.endpoints, pin: "", name: last.name, hostID: last.hostID)
            }
        }
    }

    func wentToBackground() {
        active = false
        reconnectTask?.cancel() // tried again on coming back
        reconnectTask = nil
        core?.stopDiscovery()
        bonjour.stop()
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
                if was != .connected, !reconnected { tab = .windows }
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
                if s.errorCode == MobilecoreErrCodePINRequired || s.errorCode == MobilecoreErrCodePINWrong {
                    pinPrompt = PINPrompt(endpoint: s.endpoint, hostName: s.host.hostname, message: s.errorMessage)
                }
                snapshot = nil
                rttMs = nil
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
                snapshot = s
                loadUnlockSettings()
                loadIcons(for: s)
                openPendingTerminal(in: s)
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
            }
        default:
            break
        }
    }

    /// How the connection gets there: "P2P 直连", "局域网", "经网关", "经 <computer> 转接".
    func route(short: Bool = false) -> String {
        let c = connection
        if c.p2p { return short ? "P2P" : "P2P 直连" }
        if c.isRelay { return "经网关" }
        if c.isForwarded {
            let via = nearby.first { $0.hostID == c.host.hostID && $0.source == "relay" }?.via
            return via.map { short ? "经 \($0)" : "经 \($0) 转接" } ?? "经其他电脑转接"
        }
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

    func connect(endpoints: String, pin: String, name: String = "", hostID: String = "") {
        stopReconnecting()
        pendingEndpoints = endpoints
        core?.connect(endpoints, pin: pin)
    }

    func connect(_ c: Computer) {
        connect(endpoints: endpoints(for: c), pin: "", name: c.name, hostID: c.id)
    }

    /// Everywhere a computer might answer: nearby addresses first, then the saved ones, then the
    /// account's gateway.
    private func endpoints(for c: Computer) -> String {
        var eps: [String] = []
        if let n = c.nearby { eps.append(contentsOf: n.endpoint.split(separator: ",").map(String.init)) }
        if let s = c.saved {
            for e in s.endpoints.split(separator: ",").map(String.init) where !eps.contains(e) { eps.append(e) }
        }
        if c.onAccount, signedIn {
            let relay = MobilecoreRelayEndpoint(accountGateway, c.id)
            if !eps.contains(relay) { eps.append(relay) }
        }
        return eps.joined(separator: ",")
    }

    /// Connects with a pairing link (a QR code or a deep link). False when text isn't one.
    @discardableResult
    func connect(link: String) -> Bool {
        guard MobilecoreIsPairingLink(link), let core else { return false }
        pendingEndpoints = MobilecoreLinkEndpoints(link)
        return core.connectLink(link)
    }

    func submitPIN(_ pin: String, for prompt: PINPrompt) {
        pinPrompt = nil
        let eps = pendingEndpoints.isEmpty ? prompt.endpoint : pendingEndpoints
        connect(endpoints: eps, pin: pin)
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
        core?.connect(pendingEndpoints, pin: "")
    }

    private func stopReconnecting() {
        reconnectTask?.cancel()
        reconnectTask = nil
        reconnectTries = 0
        reconnectHostID = ""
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
        let entry = SavedComputer(hostID: s.host.hostID, name: s.host.hostname.isEmpty ? "电脑" : s.host.hostname,
                                  endpoints: eps.joined(separator: ","), lastConnected: Date())
        saved.removeAll { $0.hostID == entry.hostID }
        saved.append(entry)
        persistSaved()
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

    /// The computers to list: remembered ones and the account's, then the ones only found nearby.
    var computers: (mine: [Computer], nearbyOnly: [Computer]) {
        var byID: [String: Computer] = [:]
        for s in saved {
            byID[s.hostID] = Computer(id: s.hostID, name: s.name, reach: .offline, onAccount: false, saved: s)
        }
        if signedIn, let account {
            for d in account.devices where !d.isSelf && !d.isPhone {
                var c = byID[d.deviceID] ?? Computer(id: d.deviceID, name: d.deviceName, reach: .offline, onAccount: true)
                c.onAccount = true
                if !d.deviceName.isEmpty { c.name = d.deviceName }
                if d.online { c.reach = .gateway }
                byID[d.deviceID] = c
            }
        }
        var nearbyOnly: [Computer] = []
        for n in nearby {
            let reach: Computer.Reach = n.source == "tailscale" ? .tailscale : (n.source == "relay" ? .relay : .lan)
            if var c = byID[n.hostID] {
                c.nearby = n
                c.reach = reach
                byID[n.hostID] = c
            } else {
                nearbyOnly.append(Computer(id: n.hostID, name: n.name, reach: reach, onAccount: false, nearby: n))
            }
        }
        let mine = byID.values.sorted { a, b in
            if (a.reach == .offline) != (b.reach == .offline) { return b.reach == .offline }
            return a.name.localizedStandardCompare(b.name) == .orderedAscending
        }
        return (mine, nearbyOnly)
    }

    // MARK: - Account

    func signIn(gateway: String, username: String, password: String, signUp: Bool) async -> String? {
        guard let core else { return "核心未启动" }
        let gw = gateway.trimmingCharacters(in: .whitespacesAndNewlines)
        let result: Result<SignInResponse, Error> = await Task.detached {
            do {
                var err: NSError?
                let json = core.sign(in: gw, username: username, password: password, signUp: signUp, error: &err)
                if let err { return .failure(err) }
                return .success(try JSONDecoder().decode(SignInResponse.self, from: Data(json.utf8)))
            } catch {
                return .failure(error)
            }
        }.value
        switch result {
        case .success(let r):
            accountGateway = gw
            accountUser = r.username
            accountToken = r.token
            Keychain.set("accountToken", r.token)
            account = nil
            refreshAccount()
            return nil
        case .failure(let e):
            return e.localizedDescription
        }
    }

    func signOut() {
        let gw = accountGateway, tok = accountToken
        accountToken = ""
        account = nil
        Keychain.set("accountToken", nil)
        if let core {
            Task.detached { core.signOut(gw, token: tok) }
        }
    }

    func refreshAccountIfStale() {
        if let at = accountFetchedAt, Date().timeIntervalSince(at) < 30 { return }
        refreshAccount()
    }

    func refreshAccount() {
        guard signedIn, !accountLoading, let core else { return }
        let gw = accountGateway, tok = accountToken
        accountLoading = true
        Task {
            let result: Result<AccountInfo, Error> = await Task.detached {
                do {
                    var err: NSError?
                    let json = core.fetchAccount(gw, token: tok, error: &err)
                    if let err { return .failure(err) }
                    return .success(try JSONDecoder().decode(AccountInfo.self, from: Data(json.utf8)))
                } catch {
                    return .failure(error)
                }
            }.value
            accountLoading = false
            accountFetchedAt = Date()
            guard tok == accountToken else { return }
            switch result {
            case .success(let info):
                account = info
                accountError = nil
            case .failure(let e):
                if e.localizedDescription == MobilecoreErrNotSignedIn {
                    signOut()
                    accountError = "登录已失效（可能在别的设备上移除了本机），请重新登录"
                } else {
                    accountError = e.localizedDescription
                }
            }
        }
    }

    func removeFromAccount(_ d: AccountDevice) {
        guard let core else { return }
        let gw = accountGateway, tok = accountToken
        Task {
            let err: String? = await Task.detached {
                do { try core.removeAccountDevice(gw, token: tok, deviceID: d.deviceID); return nil } catch { return error.localizedDescription }
            }.value
            if let err { accountError = err }
            refreshAccount()
        }
    }

    var deviceID: String { core?.deviceID() ?? "" }
}
