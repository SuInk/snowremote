import Combine
import Foundation
import Mobilecore
import SwiftUI

/// Hears the Go core, on its goroutines, and hands each event to the model on the main thread.
private final class CoreListener: NSObject, MobilecoreListenerProtocol {
    weak var model: AppModel?
    var ownsAccount = false

    func onEvent(_ kind: String?, payload: String?) {
        guard let kind, let data = payload?.data(using: .utf8) else { return }
        // Go serializes rotations under the session lock. Persist the new
        // single-use credential before returning, even while UI work is queued.
        let saved = kind != MobilecoreEventAccountSession || !ownsAccount ||
            Keychain.set("accountSession", payload == "null" ? nil : payload)
        DispatchQueue.main.async { [weak self] in
            self?.model?.handle(kind: kind, data: data)
            if !saved {
                self?.model?.alert = say("无法更新钥匙串，重启后可能需要重新登录。", "Could not update Keychain. You may need to sign in again after restarting.")
            }
        }
    }
}

/// A computer the user can connect to: one they connected to before, one on their account, or one
/// found nearby, merged by host ID.
struct Computer: Identifiable, Equatable {
    /// looking: not found yet, and not looked for long enough to call it offline.
    enum Reach: Equatable { case lan, tailscale, relay, looking, offline }

    var id: String // host ID
    var name: String
    var reach: Reach
    var onAccount: Bool = false
    var saved: SavedComputer?
    var nearby: NearbyHost?

    /// Found where it is now.
    var found: Bool { reach == .lan || reach == .tailscale || reach == .relay }
}

/// What 删除 does with the computers picked in 编辑: the ones it lets go of, and what it says first.
/// The one connected, and those only found nearby, stay. The same as the Android app's.
struct DeletePlan {
    let computers: [Computer]
    let title: String
    let note: String

    /// passwords: the computers with an unlock password saved here, which goes with them.
    init(picked: [Computer], current: String, passwords: Set<String> = []) {
        computers = picked.filter { ($0.saved != nil || $0.onAccount) && $0.id != current }
        let kept = picked.count - computers.count
        title = computers.isEmpty ? "没有可删除的电脑" : "删除 \(computers.count) 台电脑？"
        note = computers.isEmpty ? "当前已连接或未保存在本机的电脑无法删除。" : (computers.contains { passwords.contains($0.id) } ? Self.passwordToo : "")
            + (computers.contains(where: \.onAccount) ? "会同时从当前账号或设备组中移除。" : "删除后下次访问需重新连接。")
            + (kept > 0 ? "另有 \(kept) 台处于连接中或未保存在本机，已跳过。" : "")
    }

    static let passwordToo = "已保存的登录密码也将一并删除。"

    /// What is said before one computer is deleted.
    static func note(for c: Computer, password: Bool) -> String {
        (password ? passwordToo : "") + (c.onAccount ? "会同时从当前账号或设备组中移除。" : "删除后下次访问需重新连接。")
    }
}

@MainActor
final class AppModel: ObservableObject {
    enum Tab: Hashable { case computers, workspace, me }

    @Published var tab: Tab = .computers
    /// The 电脑 panel, opened from the computer capsule atop 窗口 and 终端.
    @Published var showComputers = false
    /// Opens 设置 → 设备互联 directly from prompts on 电脑.
    @Published var openDevicesPage = false
    /// Opens 设置 → SnowRemote 账号 directly from authorization prompts.
    @Published var openAccountPage = false
    @Published var showSignInSheet = false

    func openDevices() {
        showComputers = false
        tab = .me
        openDevicesPage = true
    }

    func openAccountFromPrompt() {
        showComputers = false
        connectPrompt = nil
        if signedIn {
            tab = .me
            openAccountPage = true
        } else {
            Task { @MainActor in
                try? await Task.sleep(for: .milliseconds(220))
                showSignInSheet = true
            }
        }
    }
    @Published private(set) var connection = ConnectionState()
    @Published private(set) var snapshot: StateSnapshot?
    @Published private(set) var rttMs: Int?
    @Published private(set) var nearby: [NearbyHost] = []
    /// Found by the Go core (UDP broadcast, Tailscale) and by Bonjour, merged into nearby.
    private var coreNearby: [NearbyHost] = []
    private var bonjourNearby: [NearbyHost] = []
    private let bonjour = BonjourBrowser()
    private let services = ServiceBrowser()
    /// Screen sharing and SSH found on the local network.
    @Published private(set) var foundServices: [FoundService] = []
    /// A server to open, or to fill in first (ConnectWay).
    @Published var serverShown: ServerLaunch?
    @Published var serverDraft: SSHHost?
    /// iOS doesn't let the app onto the local network: computers at home go the long way round, or not at all.
    @Published private(set) var localNetworkOff = false
    @Published private(set) var saved: [SavedComputer] = [] {
        didSet {
            lookAtSaved()
            updateOnTop()
        }
    }
    /// Names given to computers on this phone (电脑 › ⋯ › 编辑), by host ID.
    @Published private(set) var computerPrefs: [String: ComputerPrefs] =
        UserDefaults.standard.data(forKey: "computerPrefs").flatMap { try? JSONDecoder().decode([String: ComputerPrefs].self, from: $0) } ?? [:]
    @Published private(set) var computerNames: [String: String] =
        UserDefaults.standard.dictionary(forKey: "computerNames") as? [String: String] ?? [:]
    /// The AnyRemote account: this phone's standing on it, the devices on it, devices asking to join.
    @Published private(set) var account: AccountStatus? {
        didSet {
            if let account, let data = try? JSONEncoder().encode(account) {
                UserDefaults.standard.set(data, forKey: "accountStatusCache")
            } else if account == nil {
                UserDefaults.standard.removeObject(forKey: "accountStatusCache")
            }
            syncAvatar()
            updateOnTop()
        }
    }
    @Published private(set) var group: DeviceGroup? {
        didSet { if oldValue?.devices != group?.devices { updateOnTop() } }
    }
    /// The account's picture, fetched for avatarFor.
    @Published private(set) var avatar: UIImage?
    private var avatarFor = ""
    @Published private(set) var approvals: [PendingApproval] = []
    /// The account's latest sign-ins, newest first (empty from a service without the history).
    @Published private(set) var signIns: [SignInRecord] = []
    @Published private(set) var accountBusy = false
    @Published var accountError: String?
    /// The web sign-ins the account service has on (fetched when the sign-in screen shows).
    /// Shown at once: the last answer kept on the phone, else the four ways the service has had on;
    /// the fresh answer follows.
    @Published private(set) var accountProviders = AppModel.keptProviders()
        ?? AccountProviders(github: true, google: true, apple: true, passkey: true)
    /// Whether accountProviders came from the service yet: the sign-in page waits for it rather than
    /// falling back to the password form.
    enum ProvidersState { case loading, loaded, failed }
    @Published private(set) var accountProvidersState = ProvidersState.loaded
    private static let providersKey = "accountProvidersJSON"
    private static func keptProviders() -> AccountProviders? {
        guard let s = UserDefaults.standard.string(forKey: providersKey) else { return nil }
        return try? json(s, as: AccountProviders.self)
    }
    private var providersAt: Date?
    /// The web sign-in out in the browser now, if any.
    @Published private(set) var oauthBusy: OAuthProvider?
    private let webAuth = WebAuth()
    private let appleAuth = AppleAuth()

    @Published private var pendingRemovedAccountIDs: Set<String> = []

    var linkedDevices: [GroupDevice] {
        let active = signedIn && account?.active == true
        let groupList = (group?.devices ?? []).filter { !pendingRemovedAccountIDs.contains($0.deviceID) }
        let acctList = (active ? account?.devices ?? [] : []).filter { !pendingRemovedAccountIDs.contains($0.deviceID) }
        return GroupDevice.merged(groupList, account: acctList)
    }

    func isGroupDevice(_ id: String) -> Bool { group?.devices?.contains { $0.id == id } == true }

    func isAccountDevice(_ id: String) -> Bool {
        signedIn && account?.active == true && account?.devices.contains { $0.deviceID == id } == true
    }

    func isSavedComputer(_ id: String) -> Bool {
        saved.contains { $0.hostID == id }
    }

    func canRemoveDevice(_ id: String, isSelf: Bool = false) -> Bool {
        isSelf ? isGroupDevice(id) : (isGroupDevice(id) || isAccountDevice(id) || isSavedComputer(id))
    }

    func removeDeviceMessage(id: String, isSelf: Bool) -> String {
        if isSelf { return "退出后需重新关联才能使用设备组连接。" }
        let inGroup = isGroupDevice(id)
        let inAcct = isAccountDevice(id)
        let pwd = unlockSaved.contains(id) ? DeletePlan.passwordToo : ""
        if inGroup && inAcct {
            return pwd + "会将该设备移出设备组，并从当前 SnowRemote 账号中移除。"
        } else if inAcct {
            return pwd + "会将该设备从当前 SnowRemote 账号中移除（该设备会退出账号）。"
        } else if inGroup {
            return pwd + "会将该设备移出设备组。"
        }
        return pwd + "将从本机移除已保存的记录，下次需重新连接。"
    }

    func removeLinkedDevice(_ id: String, isSelf: Bool = false) {
        if isSelf {
            if isGroupDevice(id) {
                group?.devices = nil
                core?.removeGroupDevice(id)
            }
            return
        }
        let hadGroup = isGroupDevice(id)
        let hadAcct = signedIn && (account == nil || account?.devices.contains { $0.deviceID == id } == true)
        if hadGroup {
            group?.devices?.removeAll { $0.deviceID == id }
            core?.removeGroupDevice(id)
        }
        if let c = (computers.mine + computers.nearbyOnly).first(where: { $0.id == id }) {
            forget(c)
        } else {
            forget(Computer(id: id, name: "", reach: .offline, onAccount: false))
        }
        if hadAcct {
            pendingRemovedAccountIDs.insert(id)
            account?.devices.removeAll { $0.deviceID == id }
            Task {
                let res = await accountCall { core in try core.accountRemoveDevice(id) }
                await refreshAccount()
                pendingRemovedAccountIDs.remove(id)
                if case .failure(let err) = res,
                   account?.devices.contains(where: { $0.deviceID == id }) == true {
                    alert = err.localizedDescription
                }
            }
        }
    }

    var grouped: Bool { !(group?.devices ?? []).isEmpty }
    @Published var alert: String?
    /// A computer that couldn't be connected to for something wanted there.
    @Published var connectPrompt: ConnectPrompt?
    /// The digits to compare are up in a panel (AskingSheet), while the computer asks its person.
    @Published var asking = false
    /// Unlocking the computer's screen: the last news, what is saved, and the password sheet.
    @Published private(set) var unlockStatus: UnlockStatus?
    /// Goes up each time unlocking fails: what shakes watches it.
    @Published private(set) var unlockFailures = 0
    /// The computer has just been unlocked: its open lock still shows (LockMotion).
    @Published private(set) var lockOpening = false
    @Published private(set) var unlockSettings = UnlockSettings()
    @Published private(set) var unlockRevision = 0
    @Published var unlockSheet = false
    /// The port forwarding sheet is up.
    @Published var portForwardSheet = false
    /// The computer's files (电脑文件) sheet is up.
    @Published var filesSheet = false
    /// 新建终端 on the connected computer: what it starts with is being picked, over 终端.
    @Published var newTerminalSheet = false
    /// The conversation with the computer (会话), and its sheet is up.
    let chat = ChatModel()
    @Published var chatSheet = false
    /// Downloads and uploads of the file browser, by id: how far along (0–1).
    @Published var transferProgress: [String: Double] = [:]

    /// The window shown full screen, if any.
    @Published var streaming: StreamTarget? {
        didSet {
            if streaming != nil {
                desktopIssue = nil
                openDesktopAfterUnlock = false
            }
            streamFailure = nil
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
    /// The connected computer's sound plays here: each computer's own, on unless turned off (or, for one
    /// it was never set for, as it was for all of them up to 0.2.6).
    var soundOn: Bool {
        get { sound(of: connection.host.hostID) }
        set {
            var p = prefs(connection.host.hostID)
            p.sound = newValue
            setPrefs(connection.host.hostID, p)
        }
    }

    func sound(of hostID: String) -> Bool {
        prefs(hostID).sound ?? UserDefaults.standard.object(forKey: "remoteSound") as? Bool ?? true
    }
    private let audioPlayer = AudioPlayer()
    private var audioWanted = false

    /// The microphone is on: the computer's sound pauses, or it would be recorded too.
    private var listening = false

    func startListening() async {
        listening = true
        syncAudio()
        await audioPlayer.settled()
    }

    func stopListening() {
        listening = false
        syncAudio()
    }

    private func syncAudio() {
        let want = soundOn && streaming != nil && !listening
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
    /// What the computer's mouse pointer looks like now; nil when it doesn't say (an older one).
    @Published private(set) var pointerVisible = false
    @Published private(set) var pointerPicture: PointerPicture?
    /// AI apps and agents that finished while you weren't looking ("w:<window>" / "t:<session>"):
    /// they show 待回复 until opened, and count in the tab badges.
    @Published private(set) var unseen: Set<String> = []
    private var lastAIStatus: [String: AIStatus] = [:]
    private var aiHost = "" // the computer both are about

    /// A file on its way to the computer (the progress capsule), and files shared in from other apps.
    @Published var upload: Upload?
    /// A short line on the clipboard shared with the computer (Clipboard.swift); clears itself.
    @Published var clipNotice: String? {
        didSet {
            guard let n = clipNotice else { return }
            DispatchQueue.main.asyncAfter(deadline: .now() + 2) { [weak self] in
                if self?.clipNotice == n { self?.clipNotice = nil }
            }
        }
    }
    /// What the computer sent, in a line at the top that opens 会话; clears itself.
    @Published var gotNotice: String? {
        didSet {
            guard let n = gotNotice else { return }
            DispatchQueue.main.asyncAfter(deadline: .now() + 5) { [weak self] in
                if self?.gotNotice == n { self?.gotNotice = nil }
            }
        }
    }
    var currentUploadID = ""
    @Published var incomingFiles: [URL]?

    /// How the picture is doing, from the computer, once a second while streaming.
    @Published var streamStats: StreamStats?
    /// Nothing came in the last second: the picture doesn't move.
    @Published var streamStill = false
    /// The terminals tab's navigation: the open terminal, if any.
    @Published var terminalPath: [TermSession] = [] {
        didSet { for t in terminalPath { markSeen(session: t.sessionID) } }
    }
    /// A terminal asked for, to open as soon as the computer lists it.
    private var pendingTerminal: (title: String, after: Set<String>)?
    /// A terminal from last time that was tapped, to open once its computer is connected.
    @Published private(set) var wantedTerminal: (hostID: String, hostName: String, terminal: SavedTerminal)?
    /// What was picked in the ⋯ of a computer not connected yet, to open once it is.
    private var wantedPlace: (hostID: String, place: ComputerPlace)?
    /// Icons of the connected computer's apps, by app ID.
    @Published private(set) var icons: [String: UIImage] = [:]
    /// The connected computer's installed apps, once 切换 asked for them.
    @Published private(set) var installedApps: [InstalledApp] = []
    /// The computer the installed apps, icons and window pictures kept are of.
    private var appsOf = ""
    /// The watched windows (or displays) the computer is putting in place: no clicks or keys for them now.
    @Published private(set) var arranging: Set<UInt32> = []
    /// The watched windows that were closed on the computer: no more pictures come of them.
    @Published private(set) var goneWindows: Set<UInt32> = []
    private var iconsAsked: Set<String> = []
    private var iconsPending: [String] = []
    private var iconBatchTask: Task<Void, Never>?
    /// The last still of each computer's whole screen, by host ID: shown for one that sends no desktop picture.
    @Published private(set) var screenStills: [String: UIImage] = [:]
    /// Each computer's desktop picture, kept from when it was last connected: the computers list's pictures.
    @Published private(set) var wallpapers: [String: UIImage] = [:]
    /// The last still of each of the connected computer's windows, by window ID.
    @Published private(set) var thumbnails: [UInt32: UIImage] = [:]
    private var thumbnailsAskedAt = Date.distantPast
    /// The window rows on screen in the windows list: only their stills are asked for.
    private var visibleThumbnailRows = Set<UInt32>()
    private var loadingStills = Set<String>()
    private static let imageQueue = DispatchQueue(label: "dev.anyremote.images", qos: .userInitiated, attributes: .concurrent)

    nonisolated private static func decodeImage(at path: String) -> UIImage? {
        guard !path.isEmpty, let img = UIImage(contentsOfFile: path) else { return nil }
        return img.preparingForDisplay() ?? img
    }

    @AppStorage("accountUser") var accountUser = ""
    /// The way this phone signed in last ("github", …): the sign-in page marks it 上次使用.
    @AppStorage("lastSignInWay") var lastSignInWay = ""
    /// The way just bound is another account's: 登录方式 asks whether to merge the two.
    @Published var mergeOffer: AccountStatus.MergeOffer?
    /// Servers added for SSH terminals.
    @Published private(set) var sshHosts: [SSHHost] = []
    /// Signed in on this phone (it may still be waiting for another device to let it in).
    @Published private(set) var signedIn = false
    @AppStorage("snowSessionEnded") var snowSessionEnded = false
    @Published private(set) var sessionAccountID: String?

    let core: MobilecoreCore?
    private let listener = CoreListener()
    /// This app's own Tailscale node (Tailnet.swift).
    @Published var tailnet = TailnetStatus()
    @Published var wireguard = WireGuardStatus()
    @Published var tailnetWantLogin = false
    @Published var tailnetRemindAnyRemote = false
    var tailnetRemindDismissed = false
    @Published var accountRemindTailscale = false
    var accountRemindTailscaleDismissed = false
    /// Whose sign-in page is wanted: Headscale's address, "" for Tailscale's.
    var tailnetWantControl = ""
    /// Signing out of Tailscale.
    @Published var tailnetLeaving = false
    var tailnetOpened = ""
    let tailnetWebAuth = WebAuth()
    /// The endpoints of the computer being connected to, remembered with it once connected.
    private var pendingEndpoints = ""
    private var routeWatch: AnyCancellable?
    private var accountPoll: Task<Void, Never>?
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
    @Published private(set) var desktopIssue: String?
    @Published var streamFailure: String?
    private var openDesktopAfterUnlock = false
    private var desktopWait: Task<Void, Never>?
    private var openDesktopNext = false {
        didSet {
            desktopWait?.cancel()
            desktopWait = nil
            if openDesktopNext {
                desktopIssue = nil
                enteringDesktop = true
            }
        }
    }
    /// From the tap on a computer until its desktop covers the screen: the pages under it don't say
    /// 已连接, or change to the computer's windows, before that.
    @Published private(set) var enteringDesktop = false
    /// The computer whose whole desktop was open when the app was put away: shown again at launch.
    private var restoreDesktopOn = ""
    /// The phone already connected by itself to the one computer online (once each time it comes
    /// to the front), and when it came to the front.
    private var autoPicked = false
    private var activeSince = Date()

    /// Signed in, but no device on the account has let this phone in yet.
    var accountPending: Bool { signedIn && account.map { !$0.active } == true }


    @Published private(set) var retained: [StateSnapshot] = []
    private var splitOnly = false

    func upgradeForPairing(_ id: String) -> Bool {
        if connection.phase == .connected && connection.host.hostID == id { return connection.host.upgradeForPairing }
        if let session = retained.first(where: { $0.host.hostID == id }) { return session.host.upgradeForPairing }
        return nearby.first(where: { $0.hostID == id })?.upgradeForPairing == true
    }

    func retainedHost(_ id: String) -> Bool { retained.contains { $0.host.hostID == id } }

    // An independent stream, without a second discovery, clipboard or account owner.
    init?(splitFrom parent: AppModel, computer: StateSnapshot) {
        core = parent.core?.openSplit(computer.host.hostID, listener: listener)
        guard let core, let data = core.stateJSON().data(using: .utf8),
              let state = try? JSONDecoder().decode(ConnectionState.self, from: data),
              state.phase == .connected, state.host.hostID == computer.host.hostID else {
            core?.closeSplit()
            return nil
        }
        splitOnly = true
        listener.model = self
        connection = state
        snapshot = computer
    }

    // A device alias elsewhere in the app stays private. Only publish a name
    // saved explicitly for this phone, or the name iOS makes available.
    private static var savedLocalName: String { UserDefaults.standard.string(forKey: "localDeviceName") ?? "" }
    @Published private(set) var localNameOverride = AppModel.savedLocalName
    static var defaultDeviceName: String {
        let name = UIDevice.current.name.trimmingCharacters(in: .whitespacesAndNewlines)
        return name.isEmpty ? (UIDevice.current.userInterfaceIdiom == .pad ? "iPad" : "iPhone") : name
    }
    var localDeviceName: String { localNameOverride.isEmpty ? Self.defaultDeviceName : localNameOverride }

    func setLocalDeviceName(_ input: String) {
        localNameOverride = String(input.trimmingCharacters(in: .whitespacesAndNewlines).prefix(64))
        UserDefaults.standard.set(localNameOverride, forKey: "localDeviceName")
        rename(id: deviceID, to: "") // Clear the old, local-only label for this device.
        guard let core else { return }
        let name = localDeviceName
        Task.detached { try? core.setLocalDeviceName(name) }
    }

    init() {
        let dir = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("anyremote", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        var err: NSError?
        let name = Self.savedLocalName
        listener.ownsAccount = true
        core = MobilecoreNewCore(dir.path, name.isEmpty ? Self.defaultDeviceName : name, listener, &err)
        core?.setSSHKeyVault(PhoneSSHKeyVault())
        listener.model = self
        Keychain.set("accountToken", nil) // the old gateway sign-in
        StreamQuality.migrateFullChroma()
        routeWatch = NotificationCenter.default.publisher(for: NetworkWatch.routeChanged)
            .debounce(for: .milliseconds(150), scheduler: DispatchQueue.main)
            .sink { [weak self] _ in
                guard let self, self.active else { return }
                self.core?.networkChanged()
                self.core?.accountNetworkAvailable()
            }
        _ = NetworkWatch.shared // start watching, so 画质「自动」knows the network by the first stream
        if let raw = Keychain.get("accountSession"), let core, (try? core.accountRestore(raw)) != nil {
            let session = try? JSONSerialization.jsonObject(with: Data(raw.utf8)) as? [String: Any]
            sessionAccountID = session?["account_id"] as? String
            signedIn = true
            if let data = UserDefaults.standard.data(forKey: "accountStatusCache"),
               let cached = try? JSONDecoder().decode(AccountStatus.self, from: data) {
                account = cached
            }
        }
        if let raw = core?.groupJSON() {
            group = try? JSONDecoder().decode(DeviceGroup.self, from: Data(raw.utf8))
        }
        bonjour.onChange = { [weak self] list in
            self?.bonjourNearby = list
            self?.mergeNearby()
        }
        services.onChange = { [weak self] in
            #if DEBUG
            if ProcessInfo.processInfo.environment["ANYREMOTE_TEST_NEARBY"] != nil { return }
            #endif
            if self?.foundServices != $0 { self?.foundServices = $0 }
        }
        bonjour.onDenied = { [weak self] off in
            if self?.localNetworkOff != off { self?.localNetworkOff = off }
        }
        if let data = UserDefaults.standard.data(forKey: "savedComputers"),
           let list = try? JSONDecoder().decode([SavedComputer].self, from: data) {
            saved = Self.collapseReplaced(list)
            if saved.count != list.count { persistSaved() }
            for item in saved { loadScreenStill(item.hostID) }
        }
        GestureHint.skipIfUsed(!saved.isEmpty)
        for id in seenNearby.keys { loadScreenStill(id) }
        loadSSHHosts()
        startTailnetIfOn()
        startWireGuardIfOn()
        // `-startTab settings` on the launch command line (devicectl, Xcode): open on 设置.
        if UserDefaults.standard.string(forKey: "startTab") == "settings" { tab = .me }
        #if DEBUG
        // Tests only: signed in to an account with no computer on it, without asking the service.
        if ProcessInfo.processInfo.environment["ANYREMOTE_TEST_ACCOUNT"] != nil {
            signedIn = true
            account = try? JSONDecoder().decode(AccountStatus.self, from: Data(#"{"device_status":"active"}"#.utf8))
        }
        // Tests only: connect straight to a computer and show its desktop (simctl launch with
        // SIMCTL_CHILD_ANYREMOTE_TEST_CONNECT=host:port).
        if let ep = ProcessInfo.processInfo.environment["ANYREMOTE_TEST_CONNECT"], !ep.isEmpty {
            let terminals = ProcessInfo.processInfo.environment["ANYREMOTE_TEST_TERMINALS"] != nil
            if terminals { tab = .workspace }
            openDesktopNext = ProcessInfo.processInfo.environment["ANYREMOTE_TEST_FILES"] == nil && !terminals
            enteringDesktop = openDesktopNext // no didSet in init
            filesSheet = ProcessInfo.processInfo.environment["ANYREMOTE_TEST_FILES"] != nil
            if ProcessInfo.processInfo.environment["ANYREMOTE_TEST_CHAT"] != nil {
                openDesktopNext = false
                chatSheet = true
            }
            connect(endpoints: ep, ask: true)
        }
        #endif
        if core == nil {
            alert = "启动失败：" + (err?.localizedDescription ?? "无法创建本机身份")
        }
    }

    // MARK: - Lifecycle

    /// Pulling down the computers page: looks for computers afresh, and updates the connected
    /// one's state and screen still.
    func refreshComputers() {
        core?.stopDiscovery()
        bonjour.stop()
        services.stop()
        core?.startDiscovery()
        bonjour.start()
        services.start()
        if connection.phase == .connected {
            refreshState()
            requestScreenStill()
        }
    }

    /// A page pulled down: looks for computers afresh, and at what the connected one has open. It takes a
    /// moment, so that the spinner is seen.
    func refreshPulled() async {
        refreshComputers()
        requestThumbnails(force: true)
        try? await Task.sleep(for: .seconds(1.2))
    }

    /// Starts looking for computers and reconnects to the last one, at launch and on returning to
    /// the foreground.
    func becameActive() {
        active = true
        endAwake()
        autoPicked = false
        activeSince = Date()
        offlineSince = [:] // nobody looked while the app was away
        away = []
        lookAtSaved()
        updateOnTop()
        core?.startDiscovery()
        bonjour.start()
        services.start()
        startAccountPolling()
        reopenLastWindow()
        switch connection.phase {
        case .connected:
            requestComputerClipboard()
            return
        case .connecting:
            return
        case .failed where ![MobilecoreErrCodeLost, MobilecoreErrCodeNetwork].contains(connection.errorCode)
            && reconnectTries == 0 && !autoDialed:
            return // a refusal, which a retry won't fix
        default:
            // Dropped while in use. The news of it often comes just before the app counts as in front,
            // when nothing is tried yet: at once now.
            if !reconnectHostID.isEmpty {
                reconnectTask?.cancel()
                reconnectTask = nil
                reconnectTries = 1 // the short waits again, should this try fail
                redial(reconnectHostID)
            } else if let last = saved.max(by: { $0.lastConnected < $1.lastConnected }), !last.endpoints.isEmpty {
                connect(endpoints: last.endpoints, name: last.name, hostID: last.hostID, auto: true)
            }
        }
    }

    /// The time iOS gives to go on in the background, until it runs out or the app is back.
    private var awakeTask = UIBackgroundTaskIdentifier.invalid

    private func stayAwake() {
        guard awakeTask == .invalid else { return }
        awakeTask = UIApplication.shared.beginBackgroundTask(withName: "connection") { [weak self] in
            MainActor.assumeIsolated { self?.endAwake() } // iOS ends an app that doesn't let go
        }
    }

    private func endAwake() {
        guard awakeTask != .invalid else { return }
        UIApplication.shared.endBackgroundTask(awakeTask)
        awakeTask = .invalid
    }

    /// The remote screen's 画中画.
    weak var pip: StreamPip?

    func wentToBackground() {
        guard streaming != nil, pip?.goesOn() == true else { return leftForGood() }
        // The picture goes on in the small window, and the connection with it: made again should it drop.
        saveLastOpen()
        stayAwake() // until the window is up
        accountPoll?.cancel()
        stopServing()
    }

    /// What is only for an app in front: looking for computers, and forwarded ports. Those listen on this
    /// phone's loopback, where other apps could reach them.
    private func stopServing() {
        core?.stopDiscovery()
        bonjour.stop()
        services.stop()
        core?.stopAllForwards()
    }

    /// In the background with nothing of the computer's on screen.
    func leftForGood() {
        active = false
        watchForStuck() // the wait starts over on coming back
        if streaming != nil { saveLastOpen() } // the half hour counts from now
        accountPoll?.cancel()
        // Going to another app for a moment shouldn't cost the connection: iOS puts the app to sleep
        // within seconds unless asked for longer, and gives about half a minute at most. After that
        // the connection is made again on coming back.
        if streaming != nil || connection.phase == .connected { stayAwake() }
        // No picture while nobody looks: the computer lifts its privacy curtain. Asked here, not
        // only by the stream's own screen (which may not be showing).
        if streaming != nil, let core { Task.detached { core.stopStreamAway() } }
        reconnectTask?.cancel() // tried again on coming back
        reconnectTask = nil
        onTopCheck?.cancel()
        onTopCheck = nil
        stopServing()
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
                if !["tailscale", "group"].contains(known.source) { known.source = "lan" }
                byID[h.hostID] = known
            } else {
                byID[h.hostID] = h
            }
        }
        let me = deviceID
        let before = Set(nearby.map(\.hostID))
        #if DEBUG
        // Tests only: these computers instead of what is really found on this network ("[]": none).
        if let raw = ProcessInfo.processInfo.environment["ANYREMOTE_TEST_NEARBY"] {
            let list = (try? JSONDecoder().decode([NearbyHost].self, from: Data(raw.utf8))) ?? []
            byID = Dictionary(list.map { ($0.hostID, $0) }) { a, _ in a }
        }
        #endif
        nearby = byID.values.filter { $0.hostID != me }.sorted { $0.name < $1.name }
        // Remembered by the name it has now, for when it is offline.
        var known = saved
        for i in known.indices {
            if let n = byID[known[i].hostID]?.name, !n.isEmpty { known[i].name = computerName(now: n, last: nil, account: nil) }
        }
        if known != saved {
            saved = known
            persistSaved()
        }
        updateOnTop()
        // The computer a try failed on has just shown up: that failure is old news.
        if connection.phase == .failed {
            let failedOn = [connection.host.hostID, dialing.id].filter { !$0.isEmpty }
            if failedOn.contains(where: { id in !before.contains(id) && nearby.contains(where: { $0.hostID == id }) }) {
                failureCleared = true
            }
        }
    }

    // MARK: - Events

    func handle(kind: String, data: Data) {
        let dec = JSONDecoder()
        if splitOnly {
            switch kind {
            case MobilecoreEventState:
                if let state = try? dec.decode(ConnectionState.self, from: data) { connection = state }
                return
            case MobilecoreEventSnapshot:
                if let next = try? dec.decode(StateSnapshot.self, from: data) { snapshot = next }
                return
            case MobilecoreEventArranging, MobilecoreEventWindowGone, MobilecoreEventPointerShape, MobilecoreEventTextFocus:
                break
            default: return
            }
        }
        switch kind {
        case MobilecoreEventAccountSession:
            accountSessionChanged(data)
        case MobilecoreEventSessions:
            retained = (try? dec.decode([StateSnapshot].self, from: data)) ?? []
        case MobilecoreEventDeviceGroup:
            group = try? dec.decode(DeviceGroup.self, from: data)
        case MobilecoreEventTailnet:
            tailnetChanged(data)
        case MobilecoreEventWireGuard:
            wireguardChanged(data)
        case MobilecoreEventState:
            guard let s = try? dec.decode(ConnectionState.self, from: data) else { return }
            let was = connection.phase
            let code = connection.approvalCode
            connection = s
            if s.phase != .connected {
                desktopIssue = nil
                openDesktopAfterUnlock = false
                streamFailure = nil
            }
            if s.phase != was, !arranging.isEmpty { arranging = [] }
            if s.phase != was, !goneWindows.isEmpty { goneWindows = [] }
            if !s.approvalCode.isEmpty, s.approvalCode != code { asking = true }
            if s.approvalCode.isEmpty { asking = false }
            failureCleared = false
            updateOnTop()
            if s.phase == .failed, s.errorCode == MobilecoreErrCodeNetwork, !quietFailure {
                // Tapped, and nothing answered at any of its addresses: offline, no more looking.
                let id = s.host.hostID.isEmpty ? dialing.id : s.host.hostID
                if !id.isEmpty, !nearby.contains(where: { $0.hostID == id }) { away.insert(id) }
            }
            switch s.phase {
            case .connected:
                if was != .connected && openDesktopNext { waitForDesktop(on: s.host.hostID) }
                autoDialed = false
                if s.host.hostID != appsOf { // another computer: not the last one's apps
                    dropApps()
                    appsOf = s.host.hostID
                }
                remember(s)
                if was != .connected {
                    ChatNotifications.connected()
                    chat.connected(s.host.hostID)
                    requestComputerClipboard()
                }
                let reconnected = reconnectTries > 0 && s.host.hostID == reconnectHostID
                stopReconnecting()
                // Back after a drop: stay where you were (the window open, the same tab).
                // Picked in the 电脑 panel or tab: close it and show the computer's windows (from
                // 电脑 or 设置, on to 窗口; switching from 窗口 or 终端 stays put).
                if was != .connected, !reconnected {
                    showComputers = false
                    if !wantedName.isEmpty { rename(id: s.host.hostID, to: wantedName) }
                    wantedName = ""
                }
            case .failed:
                desktopWait?.cancel()
                enteringDesktop = false
                sayFailure(s)
                if s.errorCode == MobilecoreErrCodeLost {
                    reconnectHostID = s.host.hostID
                    scheduleReconnect()
                } else if reconnectTries > 0, s.errorCode == MobilecoreErrCodeNetwork {
                    retryReason = ConnectFailure(s, signedOut: !signedIn && !grouped, onTailscale: onTailscale).reason
                    scheduleReconnect() // not back yet: try again in a while
                } else {
                    stopReconnecting()
                    if s.errorCode == MobilecoreErrCodeHostDisconnected {
                        autoDialed = false
                        openDesktopNext = false
                        restoreDesktopOn = ""
                        streaming = nil
                    }
                    if let w = wantedPlace, waking[w.hostID] == nil { wantedPlace = nil } // its card says why
                    // One being woken is tried a few times before it answers.
                    if let w = wantedTerminal, waking[w.hostID] == nil {
                        wantedTerminal = nil
                        promptFailure(s, name: w.hostName, note: "无法打开「\(w.terminal.name)」。") { [weak self] in
                            guard let self, let c = self.computer(w.hostID) else { return }
                            self.open(terminal: w.terminal, on: c)
                        }
                    }
                }
                dropApps()
                snapshot = nil
                rttMs = nil
                if let p = pendingApp {
                    pendingApp = nil
                    promptFailure(s, name: p.link.hostName, note: "无法打开「\(p.link.appName)」。") { [weak self] in self?.open(app: p.link) }
                }
            case .idle:
                if !openDesktopNext { enteringDesktop = false } // else: only the old connection let go
                snapshot = nil
                rttMs = nil
            case .connecting:
                break
            }
            watchForStuck()
        case MobilecoreEventSnapshot:
            if let s = try? dec.decode(StateSnapshot.self, from: data) {
                if s.host.screenLocked, unlockStatus?.phase == .done || snapshot?.host.screenLocked != true && unlockStatus?.phase != .working {
                    unlockStatus = nil // a new lock (or locked still): forget how the last one went
                }
                noteAIStatus(s)
                let first = snapshot == nil
                if let was = snapshot?.host, was.screenLocked, !was.sessionDisconnected, !s.host.screenLocked, was.hostID == s.host.hostID { openLock() }
                snapshot = s
                if first { requestScreenStill() }
                loadUnlockSettings()
                SavedTerminals.saw(s)
                openPendingTerminal(in: s)
                openWantedTerminal(in: s)
                openWantedPlace(in: s)
                openPendingApp(in: s)
                if streaming?.isPendingDesktop == true, s.host.hostID == connection.host.hostID,
                   let d = preferredDisplay(s.displays) {
                    streaming = .desktop(d)
                }
                openDesktopIfNew(s)
                loadIcons(for: s)
                loadThumbnails(for: s)
            }
        case MobilecoreEventUnlock:
            if let u = try? dec.decode(UnlockStatus.self, from: data) {
                unlockStatus = u
                if u.phase == .done {
                    if streaming?.isPendingDesktop == true {
                        refreshState()
                        Task { @MainActor [weak self] in
                            try? await Task.sleep(for: .seconds(1))
                            guard let self, self.streaming?.isPendingDesktop == true else { return }
                            self.refreshState()
                        }
                    } else if desktopIssue != nil || openDesktopAfterUnlock {
                        openDesktopAfterUnlock = false
                        retryDesktop()
                    }
                }
                if u.phase == .failed {
                    openDesktopAfterUnlock = false
                    unlockFailures += 1
                }
                if u.wrongPassword { askPasswordAgain() }
                loadUnlockSettings()
            }
        case MobilecoreEventArranging:
            if let r = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
               let id = (r["window_id"] as? NSNumber)?.uint32Value, let on = r["on"] as? Bool {
                if on { arranging.insert(id) } else { arranging.remove(id) }
            }
        case MobilecoreEventWindowGone:
            if let r = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
               let id = (r["window_id"] as? NSNumber)?.uint32Value, let gone = r["gone"] as? Bool {
                if gone { goneWindows.insert(id) } else { goneWindows.remove(id) }
            }
        case MobilecoreEventAppList:
            struct List: Decodable { var apps: [InstalledApp] }
            if let l = try? dec.decode(List.self, from: data), l.apps != installedApps { installedApps = l.apps }
        case MobilecoreEventTermExit:
            core?.refreshState() // its tab and its screen say so now, not at the next refresh
        case MobilecoreEventNotice:
            if let r = try? dec.decode([String: String].self, from: data) {
                if r["code"] == "stream_start_failed" {
                    guard streaming != nil, connection.phase == .connected else { return }
                    let reason = r["message"] ?? ""
                    streamFailure = reason.isEmpty ? "电脑未能启动画面采集" : "画面启动失败 · " + reason
                    refreshState()
                } else {
                    alert = r["code"] == "launch_failed" ? "启动失败：\(r["message"] ?? "")" : r["message"]
                }
            }
        case MobilecoreEventAppIcon:
            if let r = try? dec.decode([String: String].self, from: data), let id = r["app_id"], let path = r["path"] {
                let hostID = connection.host.hostID
                Self.imageQueue.async { [weak self] in
                    guard let img = Self.decodeImage(at: path) else { return }
                    DispatchQueue.main.async {
                        guard let self, self.connection.host.hostID == hostID else { return }
                        self.icons[id] = img
                    }
                }
            }
        case MobilecoreEventThumbnail:
            if let r = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
               let id = (r["window_id"] as? NSNumber)?.uint32Value, let path = r["path"] as? String {
                let hostID = connection.host.hostID
                Self.imageQueue.async { [weak self] in
                    guard let img = Self.decodeImage(at: path) else { return }
                    DispatchQueue.main.async {
                        guard let self else { return }
                        if id == 0xFFFF_FFFF {
                            if !hostID.isEmpty { self.wallpapers[hostID] = img }
                        } else if id & 0x8000_0000 != 0 {
                            if !hostID.isEmpty { self.screenStills[hostID] = img }
                        } else if self.connection.host.hostID == hostID {
                            self.thumbnails[id] = img
                        }
                    }
                }
            }
        case MobilecoreEventFileProgress:
            noteUploadProgress(data)
        case MobilecoreEventClipboard:
            computerClipboard(data)
        case MobilecoreEventFileOffer:
            chat.offered(data, self)
        case MobilecoreEventStreamStats:
            // A still picture sends nothing: keep showing the last second that had frames.
            if let st = try? dec.decode(StreamStats.self, from: data) {
                if st.fps > 0 { streamStats = st }
                else if var last = streamStats {
                    last.responseMs = st.responseMs
                    last.mediaRTTMs = last.via == st.via ? st.mediaRTTMs : nil
                    if last != streamStats { streamStats = last }
                }
                if streamStill != (st.fps <= 0) { streamStill = st.fps <= 0 }
            }
        case MobilecoreEventTextFocus:
            if let t = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
               t["editable"] as? Bool == true, let id = (t["window_id"] as? NSNumber)?.uint32Value {
                textBoxClicked = (id, textBoxClicked.count + 1)
            }
        case MobilecoreEventPointerShape:
            if let info = try? JSONSerialization.jsonObject(with: data) as? [String: Any], info["hidden"] as? Bool == true {
                pointerVisible = false
                break
            }
            let p = PointerPicture(json: data)
            pointerVisible = p != nil
            if p != nil || pointerPicture != nil { pointerPicture = p }
        case MobilecoreEventRTT:
            if let r = try? dec.decode([String: Int].self, from: data) { rttMs = r["ms"] }
        case MobilecoreEventMagicDNS:
            if let hint = try? dec.decode([String: String].self, from: data),
               let name = hint["name"], !name.isEmpty,
               let i = saved.firstIndex(where: { $0.hostID == hint["hostID"] && $0.tailnetEndpoint == hint["endpoint"] }),
               saved[i].magicDNS != name {
                saved[i].magicDNS = name
                persistSaved()
            }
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

    func route(short: Bool = false) -> String {
        connection.routeLabel(short: short)
    }

    // MARK: - AI status

    /// Something that was working and now isn't finished while you weren't looking: remember it
    /// until you open it.
    private func noteAIStatus(_ s: StateSnapshot) {
        if aiHost != s.host.hostID { // another computer has the same window numbers
            (aiHost, unseen, lastAIStatus) = (s.host.hostID, [], [:])
        }
        var now: [String: AIStatus] = [:]
        for w in s.apps.flatMap(\.windows) { if let st = w.aiStatus { now["w:\(w.windowID)"] = st } }
        for t in s.sessions { if let st = t.aiStatus { now["t:\(t.sessionID)"] = st } }
        let open = streaming.map { "w:\($0.window.windowID)" }
        for (key, st) in now {
            if st == .working || st == .approval {
                unseen.remove(key)
            } else if lastAIStatus[key] == .working || lastAIStatus[key] == .approval, key != open, !terminalPath.contains(where: { "t:\($0.sessionID)" == key }) {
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

    /// ask: a computer that doesn't know this phone may ask its person to let it in. Only for one tapped.
    func connect(endpoints: String, name: String = "", hostID: String = "", auto: Bool = false, ask: Bool = false) {
        wantedName = ""
        stopReconnecting()
        if wantedTerminal?.hostID != hostID { wantedTerminal = nil }
        if wantedPlace?.hostID != hostID { wantedPlace = nil }
        if connection.phase == .connected, connection.host.hostID != hostID {
            streaming = nil
            snapshot = nil
            terminalPath = []
        }
        if !auto { restoreDesktopOn = "" } // another computer picked
        autoDialed = auto
        dialing = (hostID, name)
        pendingEndpoints = endpoints
        core?.setAskToConnect(ask)
        core?.setExpectedHost(hostID)
        dialKnown(endpoints, hostID: hostID)
    }

    private func dialKnown(_ endpoints: String, hostID: String) {
        let preferred = saved.first { $0.hostID == hostID }?.preferredEndpoint(in: endpoints) ?? ""
        core?.connectPreferred(endpoints, preferred: preferred)
    }

    /// Switching from one computer to another from the 窗口 or 终端 tab (or a remote window): you
    /// stay on the tab you're on.
    /// A computer tapped in the list: its whole desktop, connecting first when it isn't yet.
    func switchTo(_ c: Computer) {
        wantedTerminal = nil
        wantedPlace = nil
        // The one already connected (or connecting) isn't dialed again: after a failure or a
        // disconnect the last computer is still in `connection.host`, and tapping it must try again.
        let live = connection.phase == .connected || connection.isConnecting
        if live && c.id == connection.host.hostID && !dialingByItself {
            openDesktopNext = true
            if connection.phase == .connected {
                if let s = snapshot, s.host.hostID == c.id,
                   !s.displays.isEmpty || (s.host.hasGUI && (s.host.screenLocked || s.host.sessionDisconnected)) {
                    openDesktopIfNew(s)
                } else {
                    waitForDesktop(on: c.id)
                    refreshState()
                }
            }
            return
        }
        let way = ConnectWay.use(pickedWay(c.id), answers: c.reach != .offline, services: services(of: c).map(\.way))
        if !retainedHost(c.id) && way != .anyremote {
            open(c, by: way)
            return
        }
        streaming = nil
        terminalPath = []
        openDesktopNext = true
        connect(c, ask: true)
    }

    // MARK: - 连接方式

    func pickedWay(_ hostID: String) -> ConnectWay { ConnectWay(rawValue: prefs(hostID).way ?? "") ?? .auto }

    private func names(_ c: Computer) -> [String] { [c.name, c.nearby?.name, c.saved?.name].compactMap { $0 }.filter { !$0.isEmpty && $0 != "电脑" } }

    /// The computer's own screen sharing and SSH, as found on this network.
    private func services(of c: Computer) -> [FoundService] {
        let eps = endpoints(for: c).split(separator: ",").map(String.init)
        return foundServices.filter { $0.isOn(names: names(c), endpoints: eps) }
    }

    /// Screen sharing and SSH of computers without SnowRemote, not added yet.
    var foundServers: [FoundService] {
        let lists = computers
        let comps = (lists.mine + lists.nearbyOnly).map { (names: names($0), endpoints: endpoints(for: $0).split(separator: ",").map(String.init)) }
        return FoundService.strangers(foundServices, computers: comps, servers: sshHosts.map(\.addr))
    }

    /// Over the computer's own screen sharing or SSH: at once when it was added, else who signs in is asked first.
    private func open(_ c: Computer, by way: ConnectWay) {
        let eps = endpoints(for: c).split(separator: ",").map(String.init)
        let service = services(of: c).first { $0.way == way }
        let at = Set(eps.map(FoundService.address) + (service.map { [$0.host.lowercased()] + $0.addrs } ?? []))
        if let h = sshHosts.first(where: { $0.kind == way.rawValue && at.contains($0.addr.lowercased()) }) {
            serverShown = ServerLaunch(host: h)
        } else {
            serverDraft = Self.draft(way, name: c.name, addr: service?.host ?? eps.first.map(FoundService.address) ?? "", port: service?.port)
        }
    }

    func add(_ s: FoundService) { serverDraft = Self.draft(s.way, name: s.name, addr: s.host, port: s.port) }

    private static func draft(_ way: ConnectWay, name: String, addr: String, port: Int?) -> SSHHost {
        var h = SSHHost()
        h.name = name
        h.addr = addr
        h.kind = way.rawValue
        h.port = port ?? (way == .vnc ? 5900 : 22)
        h.auth = "password"
        return h
    }

    func connect(_ c: Computer, ask: Bool = false) {
        connect(endpoints: endpoints(for: c), name: c.name, hostID: c.id, ask: ask)
    }

    /// A computer at an address typed in, as on a ZeroTier or EasyTier network: nil, or what is wrong
    /// with it. The first time, the person at the computer is asked; from then on it is in the list.
    /// `named`: what to call it on this phone, once connected; "" its own name.
    func connect(address: String, named: String = "") -> String? {
        let ep = MobilecoreAddressEndpoint(address)
        if ep.isEmpty { return "地址格式无效，示例：10.147.17.20" }
        wantedTerminal = nil
        wantedPlace = nil
        streaming = nil
        terminalPath = []
        openDesktopNext = true
        connect(endpoints: ep, name: address.trimmingCharacters(in: .whitespaces), ask: true)
        wantedName = named.trimmingCharacters(in: .whitespacesAndNewlines)
        return nil
    }

    /// What to call the computer being connected to by its address, once it answers.
    private var wantedName = ""

    /// Set when the computer a try failed on turns up again, so its row stops showing the failure.
    @Published private(set) var failureCleared = false

    /// The try under way, or the last one, was the app's own (at launch, on coming back), not a tap.
    private var autoDialed = false

    /// Nobody asked for the try that failed, or it is being tried again right now: nothing to report.
    /// Tapping the computer tries again, and says why if it fails.
    /// A computer that answered and refused always says why: trying again won't change it.
    var quietFailure: Bool {
        // Not asked for then: tapped, the computer asks its person.
        if autoDialed, connection.errorCode == MobilecoreErrCodeNotOnAccount { return true }
        guard [MobilecoreErrCodeNetwork, MobilecoreErrCodeLost].contains(connection.errorCode) else { return false }
        return autoDialed || (1...6).contains(reconnectTries)
    }

    /// Connecting by itself (at launch, or again after a drop): a tap takes over, and may ask at the computer.
    var dialingByItself: Bool { connection.isConnecting && connection.approvalCode.isEmpty && (autoDialed || reconnectTries > 0) }

    /// Why the last of the tries under way failed, "" on the first.
    @Published private(set) var retryReason = ""

    /// Why the last try failed, when it was this computer it tried.
    func failure(_ c: Computer) -> ConnectFailure? {
        if quietFailure { return nil }
        let s = connection
        guard s.phase == .failed, !s.errorMessage.isEmpty, !failureCleared else { return nil }
        let tried = (!s.host.hostID.isEmpty && s.host.hostID == c.id) ||
            (!dialing.id.isEmpty && dialing.id == c.id) ||
            (!s.endpoint.isEmpty && endpoints(for: c).split(separator: ",").contains(Substring(s.endpoint)))
        return tried ? ConnectFailure(s, signedOut: !signedIn && !grouped, onTailscale: onTailscale) : nil
    }

    /// The last try's failure when it was at an address no computer in the list has.
    var unlistedFailure: ConnectFailure? {
        guard connection.phase == .failed, !connection.errorMessage.isEmpty, !failureCleared, !quietFailure,
              !(computers.mine + computers.nearbyOnly).contains(where: { failure($0) != nil }) else { return nil }
        return ConnectFailure(connection, signedOut: !signedIn && !grouped, onTailscale: onTailscale)
    }

    /// The phone reaches computers over Tailscale: this app's own node, or the last try went to a
    /// Tailscale address (100.64.0.0/10), as through the Tailscale app.
    var onTailscale: Bool { tailnet.running || Self.tailscaleAddress(connection.endpoint) }

    nonisolated static func tailscaleAddress(_ endpoint: String) -> Bool {
        var rest = Substring(endpoint)
        if let r = rest.range(of: "://") { rest = rest[r.upperBound...] }
        let host = rest.split(separator: "/").first?.split(separator: ":").first.map(String.init) ?? ""
        let parts = host.split(separator: ".").compactMap { Int($0) }
        return parts.count == 4 && parts[0] == 100 && (64...127).contains(parts[1])
    }

    private func computer(_ id: String) -> Computer? {
        (computers.mine + computers.nearbyOnly).first { $0.id == id }
    }

    private func promptFailure(_ s: ConnectionState, name: String, note: String, retry: @escaping () -> Void) {
        connectPrompt = ConnectPrompt(name: name, failure: ConnectFailure(s, signedOut: !signedIn && !grouped, onTailscale: onTailscale), note: note, retry: retry)
    }

    /// Tries the address of unlistedFailure again.
    func retryUnlisted() {
        connect(endpoints: connection.endpoint, name: dialing.name, hostID: dialing.id, ask: true)
    }

    /// On neither the AnyRemote account nor Tailscale: only computers on this network show.
    var signedOut: Bool { tailnetNeedsLogin && !signedIn && !grouped }

    /// Everywhere a computer might answer: nearby addresses first (LAN, then Tailscale), then the saved ones.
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
        openDesktopNext = false
        enteringDesktop = false
        pendingApp = nil // cancelled on the way to an app: the next computer doesn't open it
        wantedTerminal = nil
        wantedPlace = nil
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

    /// Tapped, and it didn't connect: said at once, not only in small letters on the card.
    private func sayFailure(_ s: ConnectionState) {
        // One being woken is tried again and again until it answers; the page an address is typed on says it itself.
        // One that was up and dropped is being got back.
        guard s.errorCode != MobilecoreErrCodeLost, !dialing.id.isEmpty, !quietFailure, !autoDialed, reconnectTries == 0, !s.errorMessage.isEmpty, waking[s.host.hostID.isEmpty ? dialing.id : s.host.hostID] == nil else { return }
        let f = ConnectFailure(s, signedOut: !signedIn && !grouped, onTailscale: onTailscale)
        let name = computerNames[s.host.hostID] ?? (!dialing.name.isEmpty ? dialing.name : s.host.hostname.isEmpty ? "电脑" : s.host.hostname)
        let id = s.host.hostID.isEmpty ? dialing.id : s.host.hostID
        if computer(id) != nil {
            promptFailure(s, name: name, note: "") { [weak self] in
                if let self, let c = self.computer(id) { self.switchTo(c) }
            }
        } else if f.offerDesktopUpdate && !s.endpoint.isEmpty {
            // The computer may have disappeared from discovery while approval was pending.
            promptFailure(s, name: name, note: "") { [weak self] in
                self?.connect(endpoints: s.endpoint, name: name, hostID: id, ask: true)
            }
        } else {
            alert = "连接失败 \(name)：\(f.reason)" + (f.tip.isEmpty ? "" : "\n" + f.tip)
        }
    }

    /// Connecting, or trying again by itself, has gone on for so long that the person can only wonder:
    /// there is no error to read then, so 反馈 is offered. Not while the computer asks its person.
    @Published private(set) var stuck = false
    private var stuckTask: Task<Void, Never>?
    private var stuckOn = ""

    private func watchForStuck() {
        let trying = active && connection.approvalCode.isEmpty && (connection.isConnecting || reconnectTries > 0)
        if !trying || stuckOn != dialing.id {
            stuckTask?.cancel()
            stuckTask = nil
            if stuck { stuck = false }
        }
        guard trying, stuckTask == nil else { return }
        stuckOn = dialing.id
        stuckTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(20))
            if !Task.isCancelled { self?.stuck = true }
        }
    }

    /// Not connected, and nothing is being tried: a picture still open waits for nothing.
    var gaveUp: Bool { connection.phase != .connected && !connection.isConnecting && reconnectHostID.isEmpty }

    /// A foreground check and the pauses between retries both belong to the old connection.
    var connectionProgressText: String {
        connection.checking || !reconnectHostID.isEmpty ? "正在重新连接…" : "正在连接…"
    }

    /// 重新连接 over a picture whose computer is gone.
    func reconnectPicked() {
        guard let c = computer(dialing.id.isEmpty ? connection.host.hostID : dialing.id) else {
            streaming = nil // back to the list, to pick one
            return
        }
        switchTo(c)
    }

    /// How the last connection went, to go with a 反馈 about it: no address or name in it.
    var connectReport: String { core?.connectReport() ?? "" }

    private func redial(_ hostID: String) {
        let all = computers.mine + computers.nearbyOnly
        // Known by no address, it is tried where it was just connected.
        if let c = all.first(where: { $0.id == hostID }) {
            let eps = endpoints(for: c)
            if !eps.isEmpty { pendingEndpoints = eps }
            dialing = (hostID, c.name)
        } else if let s = saved.first(where: { $0.hostID == hostID }) {
            if !s.endpoints.isEmpty { pendingEndpoints = s.endpoints }
            dialing = (hostID, s.name)
        }
        // Nowhere to try: said to be disconnected, not reconnecting for ever.
        guard !pendingEndpoints.isEmpty else {
            stopReconnecting()
            watchForStuck()
            return
        }
        core?.setAskToConnect(false)
        core?.setExpectedHost(hostID)
        dialKnown(pendingEndpoints, hostID: hostID)
    }

    private func stopReconnecting() {
        reconnectTask?.cancel()
        reconnectTask = nil
        reconnectTries = 0
        reconnectHostID = ""
        retryReason = ""
    }

    // MARK: - Straight to the desktop

    func retryDesktop() {
        guard connection.phase == .connected, streaming == nil else { return }
        openDesktopNext = true
        waitForDesktop(on: connection.host.hostID)
        refreshState()
    }

    // A connected card needs a display snapshot to open. Retry once, then
    // release the spinner even if the host never sends a decodable snapshot.
    private func waitForDesktop(on id: String) {
        desktopWait?.cancel()
        desktopWait = Task { [weak self] in
            for delay in [1, 4] {
                try? await Task.sleep(for: .seconds(delay))
                guard !Task.isCancelled, let self, self.openDesktopNext,
                      self.connection.phase == .connected, self.connection.host.hostID == id else { return }
                if delay == 1 {
                    self.refreshState()
                } else {
                    self.openDesktopNext = false
                    self.enteringDesktop = false
                    if let s = self.snapshot, s.host.hostID == id {
                        self.desktopIssue = s.host.desktopUnavailable
                    } else {
                        let host = self.connection.host
                        self.desktopIssue = host.desktopPermissionHelp != nil || host.screenLocked
                            ? host.desktopUnavailable : "已连接，但没有收到桌面信息。"
                    }
                }
            }
        }
    }

    /// Right after connecting to a computer, its whole desktop, not the list of its windows: unless
    /// something else (a window put back, an app asked for) is opening, or it has no display.
    private func openDesktopIfNew(_ s: StateSnapshot) {
        let restore = !restoreDesktopOn.isEmpty && restoreDesktopOn == s.host.hostID
        guard openDesktopNext || restore, connection.phase == .connected,
              s.host.hostID == connection.host.hostID else { return }
        let requested = openDesktopNext
        // A waking Mac may not have published its active displays yet.
        // Keep the request alive through the scheduled refresh.
        if requested, s.displays.isEmpty, desktopWait != nil, s.host.hasGUI,
           !s.host.screenLocked, s.host.desktopPermissionHelp == nil { return }
        openDesktopNext = false
        restoreDesktopOn = ""
        guard streaming == nil, pendingApp == nil else {
            enteringDesktop = false
            return
        }
        guard let d = preferredDisplay(s.displays) else {
            if s.host.hasGUI, s.host.screenLocked || s.host.sessionDisconnected {
                streaming = .pendingDesktop
                if s.host.canUnlock, unlockStatus?.phase != .working {
                    _ = core?.unlockWithSaved()
                }
                Task { @MainActor in
                    try? await Task.sleep(for: .seconds(0.7))
                    if !openDesktopNext { enteringDesktop = false }
                }
                return
            }
            enteringDesktop = false
            if requested { desktopIssue = s.host.desktopUnavailable }
            return
        }
        streaming = .desktop(d)
        Task { @MainActor in
            try? await Task.sleep(for: .seconds(0.7)) // the cover has slid up
            if !openDesktopNext { enteringDesktop = false }
        }
    }

    /// Just opened and not connected (never connected anywhere, or the last computer isn't there):
    /// connect by itself when exactly one of the person's computers is online, as there is nothing
    /// to choose.
    private func connectToOnlyComputer() {
        guard active, !autoPicked, reconnectTries == 0, streaming == nil, Date().timeIntervalSince(activeSince) < 20 else { return } // one in use is being got back
        switch connection.phase {
        case .connected, .connecting: return
        case .failed where connection.errorCode != MobilecoreErrCodeNetwork && connection.errorCode != MobilecoreErrCodeLost:
            return // refused: not a computer that isn't there
        default: break
        }
        let online = nearby.filter { $0.hasGUI }
        guard online.count == 1, let only = online.first else { return }
        autoPicked = true
        connect(endpoints: only.endpoint, name: only.name, hostID: only.hostID, auto: true)
    }

    // MARK: - The window last open

    private func saveLastOpen() {
        guard let t = streaming else {
            UserDefaults.standard.removeObject(forKey: "lastOpen")
            return
        }
        let host = connection.host
        guard !host.hostID.isEmpty else { return } // reconnecting: what was saved still holds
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
        if link.appID == "desktop" { // StreamTarget.desktop
            guard !connection.isConnecting, let c = saved.first(where: { $0.hostID == link.hostID }), !c.endpoints.isEmpty else { return }
            connect(endpoints: c.endpoints, name: c.name, hostID: c.hostID, auto: true)
            restoreDesktopOn = link.hostID
            return
        }
        open(app: link, restoring: true)
        restoringLastOpen = pendingApp != nil
    }

    func refreshState() {
        core?.refreshState()
        core?.measureLatency()
    }

    /// Times the way to the computer once (rttMs). It is done all the time only while a picture is
    /// watched: otherwise that would cost traffic for nothing.
    func measureLatency() { core?.measureLatency() }

    func launchApp(_ app: AppEntry) {
        core?.launchApp(app.id)
    }

    private func dropApps() {
        icons = [:]
        installedApps = []
        iconsAsked = []
        iconsPending = []
        iconBatchTask?.cancel()
        iconBatchTask = nil
        thumbnails = [:]
        pointerVisible = false
        pointerPicture = nil
    }

    func requestInstalledApps() {
        if snapshot?.host.appList == true { core?.requestAppList() }
    }

    /// The computer's desktop on the left (-1) or right (1), or all its windows (0).
    func switchSpace(_ way: Int) {
        core?.switchSpace(way)
    }

    /// Jumps directly to a 1-based virtual desktop index on the computer.
    func switchSpaceTo(_ index: Int) {
        core?.switchSpace(to: index)
    }

    /// Shows one window. One that isn't on screen (minimized, or on another desktop) comes to the
    /// front first, as the computer draws nothing new for it until then.
    func show(_ app: AppEntry, _ w: WindowInfo) {
        if w.minimized || w.otherSpace { focus(w) }
        streaming = StreamTarget(app: app, window: w)
    }

    /// An app's icon came into view: coalesced into one batch, from this phone else from the computer.
    func needIcon(_ id: String) {
        guard !id.isEmpty, connection.phase == .connected, icons[id] == nil,
              iconsAsked.insert(id).inserted, core != nil else { return }
        iconsPending.append(id)
        guard iconBatchTask == nil else { return }
        iconBatchTask = Task { @MainActor [weak self] in
            try? await Task.sleep(for: .milliseconds(35))
            guard let self else { return }
            self.iconBatchTask = nil
            let batch = self.iconsPending
            self.iconsPending = []
            guard !batch.isEmpty, self.connection.phase == .connected, let core = self.core else { return }
            let hostID = self.connection.host.hostID
            Self.imageQueue.async { [weak self] in
                var loaded: [String: UIImage] = [:]
                var missing: [String] = []
                for appID in batch {
                    if let img = Self.decodeImage(at: core.iconPath(appID)) {
                        loaded[appID] = img
                    } else {
                        missing.append(appID)
                    }
                }
                if !missing.isEmpty {
                    core.requestAppIcons(missing.joined(separator: ","))
                }
                guard !loaded.isEmpty else { return }
                DispatchQueue.main.async {
                    guard let self, self.connection.host.hostID == hostID else { return }
                    for (appID, img) in loaded where self.icons[appID] == nil {
                        self.icons[appID] = img
                    }
                }
            }
        }
    }

    /// An app's icon as saved from a computer that needn't be connected now.
    func savedIcon(host: String, app: String) async -> UIImage? {
        guard let core else { return nil }
        return await withCheckedContinuation { done in
            Self.imageQueue.async { done.resume(returning: Self.decodeImage(at: core.savedIconPath(host, appID: app))) }
        }
    }

    // MARK: - Unlocking

    func loadUnlockSettings() {
        unlockRevision += 1
        guard let json = core?.unlockSettingsJSON(),
              let s = try? JSONDecoder().decode(UnlockSettings.self, from: Data(json.utf8)) else { return }
        if s != unlockSettings { unlockSettings = s }
    }

    /// Asks for the password once the banner's shake has been seen: the sheet comes over it.
    private func askPasswordAgain() {
        // Over a remote screen the lock page has the password box itself (LockPage).
        if streaming != nil, snapshot?.host.screenLocked == true, snapshot?.host.canUnlock == true { return }
        Task { @MainActor in
            try? await Task.sleep(for: .seconds(LockMotion.shake + 0.1))
            if unlockStatus?.wrongPassword == true { unlockSheet = true }
        }
    }

    /// Shows the lock open for a moment, then lets it go.
    private func openLock() {
        lockOpening = true
        Task { @MainActor in
            try? await Task.sleep(for: .seconds(LockMotion.hold))
            withAnimation(LockMotion.fading) { lockOpening = false }
        }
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

    /// Every computer's unlock password, for 编辑 and 密码和密钥: the computers connected to before, and any other
    /// with a password saved. Saving one needs that computer connected (it seals the password itself).
    struct UnlockEntry: Identifiable, Equatable {
        var id: String // host ID
        var name: String
        var saved: Bool
        var auto: Bool
    }

    func unlockEntries() -> [UnlockEntry] {
        struct Saved: Decodable { var host_id: String; var hostname: String; var auto: Bool }
        let list = (try? JSONDecoder().decode([Saved].self, from: Data((core?.unlockPasswordsJSON() ?? "[]").utf8))) ?? []
        var byID: [String: UnlockEntry] = [:]
        func display(_ id: String, fallback: String) -> String {
            let custom = computerNames[id]?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if !custom.isEmpty { return custom }
            return fallback.isEmpty ? "电脑" : fallback
        }
        // 1. Every saved unlock credential in the vault (source of truth for saved passwords).
        for s in list where !s.host_id.isEmpty {
            byID[s.host_id] = UnlockEntry(id: s.host_id, name: display(s.host_id, fallback: s.hostname), saved: true, auto: s.auto)
        }
        // 2. Currently connected computer, in case unlockSettings reports saved before vault list refresh.
        if connection.phase == .connected, !connection.host.hostID.isEmpty {
            let hid = connection.host.hostID
            if var existing = byID[hid] {
                if unlockSettings.saved { existing.saved = true; existing.auto = unlockSettings.auto }
                byID[hid] = existing
            } else {
                byID[hid] = UnlockEntry(id: hid, name: display(hid, fallback: connection.host.hostname), saved: unlockSettings.saved, auto: unlockSettings.auto)
            }
        }
        // 3. All known computers (saved + account/local computers) so 编辑 always shows 开机密码.
        for c in saved where byID[c.hostID] == nil {
            byID[c.hostID] = UnlockEntry(id: c.hostID, name: display(c.hostID, fallback: c.name), saved: false, auto: false)
        }
        for c in computers.mine where byID[c.id] == nil {
            byID[c.id] = UnlockEntry(id: c.id, name: display(c.id, fallback: c.name), saved: false, auto: false)
        }
        return byID.values.sorted {
            if $0.saved != $1.saved { return $0.saved }
            return $0.name.localizedStandardCompare($1.name) == .orderedAscending
        }
    }

    /// The computers with an unlock password saved here.
    var unlockSaved: Set<String> { Set(unlockEntries().filter(\.saved).map(\.id)) }

    func setAutoUnlock(_ on: Bool, for hostID: String) {
        core?.setAutoUnlockFor(hostID, on: on)
        loadUnlockSettings()
    }

    func forgetUnlock(for hostID: String) {
        core?.forgetUnlock(for: hostID)
        loadUnlockSettings()
    }

    // MARK: - SSH servers

    func loadSSHHosts() {
        guard let json = core?.sshHostsJSON(), let data = json.data(using: .utf8),
              let list = try? JSONDecoder().decode([SSHHost].self, from: data) else { return }
        sshHosts = list
    }

    /// Adds or changes a server; the core's message (in Chinese) when it can't.
    func saveServer(_ h: SSHHost, privateKey: String = "", passphrase: String = "", saved: (SSHHost) -> Void = { _ in }) -> String? {
        guard let core else { return "核心未启动" }
        let obj: [String: Any] = ["id": h.id, "name": h.name, "addr": h.addr, "port": h.port, "user": h.user, "auth": h.auth, "kind": h.kind]
        guard let data = try? JSONSerialization.data(withJSONObject: obj), let json = String(data: data, encoding: .utf8) else {
            return "保存失败"
        }
        var err: NSError?
        let kept = core.saveSSHHost(withKey: json, privateKey: privateKey, passphrase: passphrase, error: &err)
        if let err { return err.localizedDescription }
        loadSSHHosts()
        if let k = try? JSONDecoder().decode(SSHHost.self, from: Data(kept.utf8)) { saved(k) }
        return nil
    }

    func removeSSHHost(_ h: SSHHost) {
        if h.isDesktop { Keychain.set(h.desktopPasswordKey, nil) }
        core?.removeSSHHost(h.id)
        loadSSHHosts()
    }

    /// This phone's key, as a line for a server's ~/.ssh/authorized_keys.
    var sshPublicKey: String { core?.sshPublicKey() ?? "" }

    /// Outcome of installing this device's public key onto the connected SSH server.
    struct SSHInstallKeyResult: Decodable {
        let ok: Bool
        let alreadyExists: Bool?
        let path: String?
        let message: String?

        enum CodingKeys: String, CodingKey {
            case ok
            case alreadyExists = "already_exists"
            case path
            case message
        }
    }

    /// Installs this device's SSH public key onto the currently connected SSH server.
    func installSSHPublicKey() async -> SSHInstallKeyResult {
        guard let core else {
            return SSHInstallKeyResult(ok: false, alreadyExists: nil, path: nil, message: say("未连接到服务器", "Not connected to server"))
        }
        return await withCheckedContinuation { cont in
            DispatchQueue.global(qos: .userInitiated).async {
                let raw = core.installSSHPublicKey()
                if let r = try? JSONDecoder().decode(SSHInstallKeyResult.self, from: Data(raw.utf8)) {
                    cont.resume(returning: r)
                } else {
                    cont.resume(returning: SSHInstallKeyResult(ok: false, alreadyExists: nil, path: nil, message: raw.isEmpty ? say("添加失败", "Failed to add public key") : raw))
                }
            }
        }
    }

    // MARK: - Terminals

    /// Starts a terminal on the computer (a shell, or an AI CLI by its app ID) and opens it.
    func createTerminal(preset: String, title: String) {
        guard let core else { return }
        pendingTerminal = (title, Set(snapshot?.sessions.map(\.sessionID) ?? []))
        tab = .workspace
        let size = TerminalFont.estimatedOpeningSize()
        core.createTerminal(preset, title: title, cols: size.cols, rows: size.rows)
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
    func open(app link: RemoteAppLink, restoring: Bool = false) {
        restoringLastOpen = restoring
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
            connect(c, ask: !restoring)
        } else {
            pendingApp = nil
            alert = "未找到\(link.hostName.isEmpty ? "该电脑" : link.hostName)，请先在「电脑」列表中连接"
        }
    }

    private func openPendingApp(in s: StateSnapshot) {
        guard let p = pendingApp else { return }
        if !p.link.hostID.isEmpty, s.host.hostID != p.link.hostID {
            if p.dialed { return } // the old computer's last news; the app's one is on its way
            pendingApp = nil
            open(app: p.link, restoring: restoringLastOpen) // connected to another computer: go to the app's one
            return
        }
        // Putting back what was open: an app closed since stays closed.
        if restoringLastOpen, s.apps.first(where: { $0.id == p.link.appID })?.windows.isEmpty ?? true {
            pendingApp = nil
            restoringLastOpen = false
            return
        }
        // An app that isn't open is only among the installed ones.
        let known = s.apps.first { $0.id == p.link.appID }
            ?? (p.launched || installedApps.contains { $0.id == p.link.appID } ? AppEntry(id: p.link.appID, name: p.link.appName) : nil)
        guard let app = known else {
            pendingApp = nil
            alert = "远端电脑未安装 \(p.link.appName)"
            return
        }
        let wins = app.windows.sorted { ($0.focused ? 0 : $0.minimized ? 2 : 1) < ($1.focused ? 0 : $1.minimized ? 2 : 1) }
        if let w = wins.first {
            pendingApp = nil
            if !restoringLastOpen { tab = .workspace } // at launch the app opens on 电脑
            restoringLastOpen = false
            show(app, w)
            return
        }
        if !p.launched {
            pendingApp?.launched = true
            launchApp(app)
            refreshSoon()
        } else if Date().timeIntervalSince(p.since) > 25 {
            pendingApp = nil
            alert = "\(p.link.appName) 未打开任何窗口"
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
            SavedTerminals.add(new.sessionID, in: s)
            terminalPath = [new]
        }
    }

    /// Goes back to a terminal from last time: connects to its computer (waking it when it sleeps) and
    /// opens it there, not the desktop.
    func open(terminal t: SavedTerminal, on c: Computer) {
        wantedPlace = nil
        wantedTerminal = (c.id, c.name, t)
        dialToOpen(c)
    }

    /// Something in a computer's ⋯: at once when it is connected, else once it is (waking it when it
    /// sleeps), so that ⋯ has the same in it either way.
    func open(_ place: ComputerPlace, on c: Computer) {
        if connection.phase == .connected, connection.host.hostID == c.id, snapshot != nil {
            go(to: place)
        } else if place == .desktop, !(c.reach == .offline && canWake(c)) {
            switchTo(c) // as tapping the card
        } else {
            wantedTerminal = nil
            wantedPlace = (c.id, place)
            dialToOpen(c)
        }
    }

    /// Something of the computer connected.
    func go(to place: ComputerPlace) {
        showComputers = false
        switch place {
        case .desktop:
            if let s = snapshot, let d = preferredDisplay(s.displays) { streaming = .desktop(d) }
            else { retryDesktop() }
        case .windows: tab = .workspace
        case .terminals: tab = .workspace
        case .newTerminal:
            tab = .workspace
            newTerminalSheet = true
        case .chat: chatSheet = true
        case .browse: filesSheet = true
        case .forwards: portForwardSheet = true
        }
    }

    private func openWantedPlace(in s: StateSnapshot) {
        // Another computer's: the last news of the one being left.
        guard let w = wantedPlace, w.hostID == s.host.hostID, connection.phase == .connected else { return }
        wantedPlace = nil
        go(to: w.place)
    }

    /// Connects for what is to be opened there, in place of its desktop.
    private func dialToOpen(_ c: Computer) {
        pendingApp = nil
        restoringLastOpen = false
        restoreDesktopOn = ""
        openDesktopNext = false
        enteringDesktop = false
        streaming = nil
        terminalPath = []
        if c.reach == .offline, canWake(c) {
            if waking[c.id] == nil { wake(c) }
        } else if !(connection.isConnecting && c.id == (connection.host.hostID.isEmpty ? dialing.id : connection.host.hostID)) {
            connect(c, ask: true)
        }
    }

    private func openWantedTerminal(in s: StateSnapshot) {
        // Another computer's: the last news of the one being left.
        guard let w = wantedTerminal, w.hostID == s.host.hostID else { return }
        wantedTerminal = nil
        tab = .workspace
        if let t = s.sessions.first(where: { $0.sessionID == w.terminal.id && $0.running }) {
            terminalPath = [t]
        } else {
            alert = "终端「\(w.terminal.name)」已结束，请新建终端会话。"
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

    func refreshSoon() {
        Task {
            try? await Task.sleep(for: .milliseconds(400))
            core?.refreshState()
        }
    }

    /// Shows the icons saved for this computer and asks it for the ones missing.
    private func loadIcons(for s: StateSnapshot) {
        PinnedApps.saw(s)
        guard let core else { return }
        let hostID = s.host.hostID
        let appsToCheck = s.apps.map(\.id).filter { icons[$0] == nil }
        guard !appsToCheck.isEmpty else { return }
        Self.imageQueue.async { [weak self] in
            var loaded: [String: UIImage] = [:]
            var missing: [String] = []
            for id in appsToCheck {
                let path = core.iconPath(id)
                if let img = Self.decodeImage(at: path) {
                    loaded[id] = img
                } else {
                    missing.append(id)
                }
            }
            if !missing.isEmpty {
                core.requestAppIcons(missing.joined(separator: ","))
            }
            guard !loaded.isEmpty else { return }
            DispatchQueue.main.async {
                guard let self, self.connection.host.hostID == hostID else { return }
                for (id, img) in loaded where self.icons[id] == nil {
                    self.icons[id] = img
                }
            }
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
        let hostID = s.host.hostID
        let ids = Set(Self.thumbnailWindows(s))
        if thumbnails.keys.contains(where: { !ids.contains($0) }) {
            thumbnails = thumbnails.filter { ids.contains($0.key) }
        }
        let toLoad = ids.filter { thumbnails[$0] == nil }
        guard !toLoad.isEmpty else { return }
        Self.imageQueue.async { [weak self] in
            var loaded: [UInt32: UIImage] = [:]
            for id in toLoad {
                let path = core.thumbnailPath(Int64(id))
                if let img = Self.decodeImage(at: path) {
                    loaded[id] = img
                }
            }
            guard !loaded.isEmpty else { return }
            DispatchQueue.main.async {
                guard let self, self.connection.host.hostID == hostID else { return }
                for (id, img) in loaded where self.thumbnails[id] == nil {
                    self.thumbnails[id] = img
                }
            }
        }
    }

    /// A computer's picture in the computers list: its desktop picture, or, when it sends none, its screen.
    func cardPicture(_ hostID: String) -> UIImage? {
        wallpapers[hostID] ?? screenStills[hostID]
    }

    /// The still of a computer's screen kept from last time, read once off the main thread.
    func loadScreenStill(_ hostID: String) {
        guard !hostID.isEmpty, let core else { return }
        let needStill = screenStills[hostID] == nil
        let needWall = wallpapers[hostID] == nil
        guard (needStill || needWall), !loadingStills.contains(hostID) else { return }
        loadingStills.insert(hostID)
        Self.imageQueue.async { [weak self] in
            let still = needStill ? Self.decodeImage(at: core.screenStillPath(hostID)) : nil
            let wall = needWall ? Self.decodeImage(at: core.wallpaperPath(hostID)) : nil
            DispatchQueue.main.async {
                guard let self else { return }
                self.loadingStills.remove(hostID)
                if let still, self.screenStills[hostID] == nil { self.screenStills[hostID] = still }
                if let wall, self.wallpapers[hostID] == nil { self.wallpapers[hostID] = wall }
            }
        }
    }

    /// Saves a VNC/RDP desktop frame as the server's card thumbnail, both in memory and on disk.
    func saveDesktopStill(_ hostID: String, image: UIImage) {
        guard !hostID.isEmpty, let core else { return }
        screenStills[hostID] = image
        let path = core.screenStillPath(hostID)
        Self.imageQueue.async {
            let maxW: CGFloat = 640
            let size = image.size
            let scaled: UIImage
            if size.width > maxW, size.height > 0 {
                let target = CGSize(width: maxW, height: (size.height * maxW / size.width).rounded())
                scaled = UIGraphicsImageRenderer(size: target).image { _ in
                    image.draw(in: CGRect(origin: .zero, size: target))
                }
            } else {
                scaled = image
            }
            if let data = scaled.jpegData(compressionQuality: 0.78) {
                let url = URL(fileURLWithPath: path)
                try? FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
                try? data.write(to: url, options: .atomic)
            }
        }
    }

    /// Asks the connected computer for a fresh still of its main screen and its desktop picture, for the
    /// computers list. The screen goes first: an older snowremoted hangs on the desktop picture.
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
        let before = saved.first { $0.hostID == s.host.hostID }
        var entry = SavedComputer(hostID: s.host.hostID, name: s.host.hostname.isEmpty ? "电脑" : s.host.hostname,
                                  endpoints: eps.joined(separator: ","), lastConnected: Date())
        entry.tailnetEndpoint = s.tailnetEndpoint.isEmpty ? before?.tailnetEndpoint : s.tailnetEndpoint
        entry.magicDNS = before?.magicDNS
        entry.directHint = before?.directHint
        entry.noteRoute(s)
        // How to wake it: what it says now, else what it said before (an older computer says nothing).
        entry.wake = s.host.wake.isEmpty ? before?.wake : s.host.wake
        entry.wakeReady = s.host.wake.isEmpty ? before?.wakeReady : s.host.wakeReady
        saved.removeAll { $0.hostID == entry.hostID }
        saved.append(entry)
        saved = Self.collapseReplaced(saved)
        persistSaved()
    }

    /// Drops remembered computers that a newer entry replaced: the same computer name at the same
    /// address under a new ID means the computer's identity was reset (or a test copy ran), and the
    /// old ID will never answer again. An old entry with no usable address left (only a loopback
    /// port, from the UU tunnels of old) goes the same way. Two different computers that share a name keep their own
    /// addresses, so both stay.
    static func collapseReplaced(_ list: [SavedComputer]) -> [SavedComputer] {
        func hostOnly(_ ep: Substring) -> String? {
            let s = ep.trimmingCharacters(in: .whitespaces)
            guard !s.isEmpty else { return nil }
            let host: String
            if s.hasPrefix("["), let end = s.firstIndex(of: "]") {
                host = String(s[s.index(after: s.startIndex)..<end])
            } else if let colon = s.lastIndex(of: ":"), s.firstIndex(of: ":") == colon {
                host = String(s[..<colon])
            } else {
                host = s
            }
            if host == "127.0.0.1" || host == "::1" || host.caseInsensitiveCompare("localhost") == .orderedSame {
                return nil
            }
            return host.lowercased()
        }
        func hosts(_ s: SavedComputer) -> Set<String> {
            Set(s.endpoints.split(separator: ",").compactMap(hostOnly))
        }
        func macs(_ s: SavedComputer) -> Set<String> {
            Set((s.wake ?? []).map { $0.mac.lowercased() }.filter { !$0.isEmpty })
        }
        var kept: [SavedComputer] = []
        for s in list.sorted(by: { $0.lastConnected > $1.lastConnected }) {
            let mine = hosts(s)
            let myMACs = macs(s)
            let replaced = kept.contains { newer in
                guard newer.name == s.name else { return false }
                if !myMACs.isEmpty && !myMACs.isDisjoint(with: macs(newer)) { return true }
                return mine.isEmpty || !mine.isDisjoint(with: hosts(newer))
            }
            if !replaced { kept.append(s) }
        }
        return kept
    }

    // MARK: - 远程唤醒

    /// Computers being woken, and since when: their rows say so for a while.
    @Published private(set) var waking: [String: Date] = [:]

    func canWake(_ c: Computer) -> Bool { !c.found && !(c.saved?.wake ?? []).isEmpty }

    /// Wakes a computer that sleeps or is off: this phone sends the packets on its own network, and a
    /// computer that is on sends them on its network; then it is tried a few times as it comes up.
    func wake(_ c: Computer) {
        guard let core, let targets = c.saved?.wake, !targets.isEmpty,
              let json = try? String(data: JSONEncoder().encode(targets), encoding: .utf8) else { return }
        let lists = computers
        let relays = (lists.mine + lists.nearbyOnly)
            .filter { $0.id != c.id && $0.found }
            .map { endpoints(for: $0) }
            .filter { !$0.isEmpty }
            .joined(separator: ";")
        waking[c.id] = Date()
        let id = c.id
        Task {
            let result: (String?, String?) = await Task.detached {
                var err: NSError?
                let out = core.wake(id, targetsJSON: json, relays: relays, error: &err)
                return (err == nil ? out : nil, err?.localizedDescription)
            }.value
            if let msg = result.1 {
                waking[id] = nil
                alert = "唤醒失败：\(msg)"
                return
            }
            // A Mac takes some seconds to wake, a PC that was off longer: try it as it comes up.
            for delay in [12, 20, 30, 40] {
                try? await Task.sleep(for: .seconds(delay))
                guard waking[id] != nil else { return }
                if connection.phase == .connected && connection.host.hostID == id { break }
                if connection.isConnecting { continue }
                if let now = (computers.mine + computers.nearbyOnly).first(where: { $0.id == id }) { connect(now) }
            }
            waking[id] = nil
            if wantedTerminal?.hostID == id, !connection.isConnecting { wantedTerminal = nil } // it never came up
            if wantedPlace?.hostID == id, !connection.isConnecting { wantedPlace = nil }
        }
    }

    func forget(_ c: Computer) {
        core?.disconnectRetained(c.id)
        forgetUnlock(for: c.id)
        SavedTerminals.forget(c.id)
        PinnedApps.forget(c.id)
        saved.removeAll { $0.hostID == c.id }
        persistSaved()
        lookAtSaved()
        nearby.removeAll { $0.hostID == c.id && $0.source == "group" }
        onTop.remove(c.id)
        seenNearby[c.id] = nil
        UserDefaults.standard.set(onTop.sorted(), forKey: "computersOnTop")
        UserDefaults.standard.set(try? JSONEncoder().encode(seenNearby), forKey: "seenNearby")
        computerOrder.removeAll { $0 == c.id }
        UserDefaults.standard.set(computerOrder, forKey: "computerOrder")
        // Its last failed try is no news once it's forgotten: no leftover error under the list.
        if connection.phase == .failed,
           (connection.host.hostID == c.id || dialing.id == c.id) {
            failureCleared = true
            dialing = ("", "")
            stopReconnecting()
            core?.disconnect()
        }
    }

    /// Gives a computer a name on this phone; "" goes back to the computer's own.
    func rename(_ c: Computer, to name: String) { rename(id: c.id, to: name) }

    func rename(id: String, to name: String) {
        let n = name.trimmingCharacters(in: .whitespacesAndNewlines)
        computerNames[id] = n.isEmpty ? nil : n
        UserDefaults.standard.set(computerNames, forKey: "computerNames")
    }

    private func persistSaved() {
        if let data = try? JSONEncoder().encode(saved) {
            UserDefaults.standard.set(data, forKey: "savedComputers")
        }
    }

    /// The settings of a computer's own, set in 编辑; what isn't set follows the app's.
    func prefs(_ hostID: String) -> ComputerPrefs { computerPrefs[hostID] ?? ComputerPrefs() }

    func setPrefs(_ hostID: String, _ p: ComputerPrefs) {
        guard !hostID.isEmpty else { return }
        computerPrefs[hostID] = p == ComputerPrefs() ? nil : p
        UserDefaults.standard.set(try? JSONEncoder().encode(computerPrefs), forKey: "computerPrefs")
        if hostID == connection.host.hostID { syncAudio() }
    }

    /// The computers' places in the list, by host ID. Only grows (and drops forgotten ones): connecting
    /// to a computer never moves it, and one back online is where it was (the list puts those on top).
    private var computerOrder = UserDefaults.standard.stringArray(forKey: "computerOrder") ?? []

    // ---- Groups: the user's own sections of the computer list (家里, 公司, …), kept on this phone ----

    /// The groups, in the order they are listed.
    @Published private(set) var computerGroups = UserDefaults.standard.stringArray(forKey: "computerGroups") ?? []
    /// Which group each computer is in, by host ID; one in none is in 我的设备.
    @Published private(set) var groupOf = UserDefaults.standard.dictionary(forKey: "computerGroupOf") as? [String: String] ?? [:]
    /// The sections folded shut, by group name ("" for 我的设备).
    @Published private var foldedGroups = Set(UserDefaults.standard.stringArray(forKey: "foldedGroups") ?? [])
    /// A group's name being asked for.
    @Published var groupPrompt: GroupPrompt?

    func groupOpen(_ g: String?) -> Bool { !foldedGroups.contains(g ?? "") }

    func setGroupOpen(_ g: String?, _ open: Bool) {
        if open { foldedGroups.remove(g ?? "") } else { foldedGroups.insert(g ?? "") }
        UserDefaults.standard.set(Array(foldedGroups), forKey: "foldedGroups")
    }

    /// A new group, last; the computers asked for go in it. A name already taken is that group.
    func addGroup(_ raw: String, moving ids: [String] = []) {
        let name = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !name.isEmpty else { return }
        if !computerGroups.contains(name) { computerGroups.append(name) }
        for id in ids { groupOf[id] = name }
        saveGroups()
    }

    func renameGroup(_ old: String, to raw: String) {
        let name = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !name.isEmpty, name != old, let i = computerGroups.firstIndex(of: old) else { return }
        if computerGroups.contains(name) {
            computerGroups.remove(at: i) // into the one of that name
        } else {
            computerGroups[i] = name
        }
        for (id, g) in groupOf where g == old { groupOf[id] = name }
        if foldedGroups.remove(old) != nil { foldedGroups.insert(name) }
        saveGroups()
    }

    /// The group goes; its computers go back to 我的设备.
    func deleteGroup(_ name: String) {
        computerGroups.removeAll { $0 == name }
        groupOf = groupOf.filter { $0.value != name }
        foldedGroups.remove(name)
        saveGroups()
    }

    /// 编辑's list let go: each computer's group, and their order.
    func arrange(_ placed: [(id: String, group: String?)]) {
        for p in placed { groupOf[p.id] = p.group }
        saveGroups()
        orderComputers(placed.map(\.id))
    }

    func move(_ ids: [String], toGroup g: String?) {
        for id in ids { groupOf[id] = g }
        saveGroups()
    }

    private func saveGroups() {
        UserDefaults.standard.set(computerGroups, forKey: "computerGroups")
        UserDefaults.standard.set(groupOf, forKey: "computerGroupOf")
        UserDefaults.standard.set(Array(foldedGroups), forKey: "foldedGroups")
    }

    /// The user ordered the list by hand: their order is kept as it is, online or not.
    @Published private(set) var orderedByHand = UserDefaults.standard.bool(forKey: "computerOrderByHand")

    /// The list's computers in the order the user dragged them to; the others keep their places after.
    func orderComputers(_ ids: [String]) {
        let shown = Set(ids)
        computerOrder = ids + computerOrder.filter { !shown.contains($0) }
        UserDefaults.standard.set(computerOrder, forKey: "computerOrder")
        orderedByHand = true
        UserDefaults.standard.set(true, forKey: "computerOrderByHand")
        objectWillChange.send()
    }

    /// Computers in their fixed places; ones never seen before go last, by name, and stay there.
    func inOrder(_ list: [Computer]) -> [Computer] {
        let known = Set(computerOrder)
        let new = list.filter { !known.contains($0.id) }.sorted {
            let c = $0.name.localizedStandardCompare($1.name)
            return c == .orderedSame ? $0.id < $1.id : c == .orderedAscending
        }
        if !new.isEmpty {
            computerOrder += new.map(\.id)
            UserDefaults.standard.set(computerOrder, forKey: "computerOrder")
        }
        let place = Dictionary(computerOrder.enumerated().map { ($1, $0) }, uniquingKeysWith: min)
        return list.sorted { place[$0.id, default: .max] < place[$1.id, default: .max] }
    }

    /// The computers listed on top: the ones online, as kept from last time, so that the list opens
    /// the way it was left. One found or connected goes up at once; one goes down only after it
    /// stayed away a while, and trying to connect moves nothing.
    @Published private(set) var onTop = Set(UserDefaults.standard.stringArray(forKey: "computersOnTop") ?? [])
    /// Since when those on top aren't there, and the next look at them.
    private var offlineSince: [String: Date] = [:]
    /// Looked for all that while and not there: only these are shown as offline.
    @Published private(set) var away: Set<String> = []
    private var onTopCheck: Task<Void, Never>?
    private static let offlineGrace: TimeInterval = 20
    /// Those on top as they were found nearby: at launch they hold their places until found again.
    private var seenNearby: [String: NearbyHost] = UserDefaults.standard.data(forKey: "seenNearby")
        .flatMap { try? JSONDecoder().decode([String: NearbyHost].self, from: $0) } ?? [:]

    private func updateOnTop() {
        var online = Set(nearby.map(\.hostID))
        if connection.phase == .connected, !connection.host.hostID.isEmpty { online.insert(connection.host.hostID) }
        var top = onTop.union(online)
        let now = Date()
        var next: Date?
        for id in online { offlineSince[id] = nil }
        var gone = away.subtracting(online)
        if active {
            let listed = saved.map(\.hostID) + linkedDevices.map(\.deviceID)
            for id in top.union(listed).subtracting(online) {
                let since = offlineSince[id] ?? now
                offlineSince[id] = since
                let due = since.addingTimeInterval(Self.offlineGrace)
                if due <= now {
                    top.remove(id)
                    gone.insert(id)
                } else {
                    next = min(next ?? due, due)
                }
            }
        }
        if gone != away { away = gone }
        if top != onTop {
            onTop = top
            UserDefaults.standard.set(top.sorted(), forKey: "computersOnTop")
        }
        var seen = seenNearby.filter { top.contains($0.key) }
        for n in nearby { seen[n.hostID] = n }
        if seen != seenNearby {
            seenNearby = seen
            UserDefaults.standard.set(try? JSONEncoder().encode(seen), forKey: "seenNearby")
        }
        onTopCheck?.cancel()
        onTopCheck = next.map { due in
            Task { [weak self] in
                try? await Task.sleep(for: .seconds(max(0.1, due.timeIntervalSinceNow + 0.1)))
                if !Task.isCancelled { self?.updateOnTop() }
            }
        }
    }

    /// Asks at the addresses remembered too, for the ones found no other way.
    private func lookAtSaved() {
        if let data = try? JSONEncoder().encode(saved) {
            core?.setSavedComputers(String(decoding: data, as: UTF8.self))
        }
    }

    /// What a device on the account is called here: a computer as in 电脑.
    func title(_ d: AccountDevice) -> String {
        if d.isSelf { return localDeviceName }
        guard !d.isPhone, !d.isSelf else { return d.deviceName }
        let all = computers
        return (all.mine + all.nearbyOnly).first { $0.id == d.deviceID }?.name ?? d.deviceName
    }

    func title(_ d: GroupDevice) -> String {
        if d.isSelf { return computerNames[d.deviceID] ?? localDeviceName }
        guard !d.isPhone, !d.isSelf else { return computerNames[d.deviceID] ?? d.deviceName }
        let all = computers
        return (all.mine + all.nearbyOnly).first { $0.id == d.deviceID }?.name ?? d.deviceName
    }

    /// The computers to list, each in its fixed place: remembered ones and the account's, and apart
    /// from them the ones only found nearby.
    var computers: (mine: [Computer], nearbyOnly: [Computer]) {
        var byID: [String: Computer] = [:]
        func missing(_ id: String) -> Computer.Reach { away.contains(id) ? .offline : .looking }
        for s in saved {
            byID[s.hostID] = Computer(id: s.hostID, name: computerName(now: nil, last: s.name, account: nil), reach: missing(s.hostID), onAccount: false, saved: s)
        }
        for d in linkedDevices where !d.isSelf && !d.isPhone {
            var c = byID[d.deviceID] ?? Computer(id: d.deviceID, name: d.deviceName, reach: missing(d.deviceID), onAccount: true)
            c.onAccount = true
            c.name = computerName(now: seenNearby[d.deviceID]?.name, last: c.saved?.name, account: d.deviceName)
            byID[d.deviceID] = c
        }
        var nearbyOnly: [Computer] = []
        for n in nearby {
            let reach: Computer.Reach = n.source == "group" ? .relay : n.source == "tailscale" ? .tailscale : .lan
            if var c = byID[n.hostID] {
                c.nearby = n
                c.reach = reach
                c.name = computerName(now: n.name, last: c.name, account: nil)
                byID[n.hostID] = c
            } else {
                nearbyOnly.append(Computer(id: n.hostID, name: computerName(now: n.name, last: nil, account: nil), reach: reach, onAccount: false, nearby: n))
            }
        }
        let found = Set(nearby.map(\.hostID))
        let foundNames = Set(nearbyOnly.map { $0.name.lowercased() })
        for n in seenNearby.values where onTop.contains(n.hostID) && byID[n.hostID] == nil && !found.contains(n.hostID) && n.hostID != deviceID {
            let name = computerName(now: n.name, last: nil, account: nil)
            if foundNames.contains(name.lowercased()) { continue }
            nearbyOnly.append(Computer(id: n.hostID, name: name, reach: missing(n.hostID), onAccount: false, nearby: n))
        }
        for (id, var c) in byID {
            if let n = computerNames[id] { c.name = n; byID[id] = c }
        }
        for i in nearbyOnly.indices {
            if let n = computerNames[nearbyOnly[i].id] { nearbyOnly[i].name = n }
        }
        // Yours take their places before strangers' found in the same moment.
        let mine = inOrder(Array(byID.values))
        return (mine, inOrder(nearbyOnly))
    }

    // MARK: - Account
    //
    // Username and password on the AnyRemote account service. The Go core signs with this phone's key and
    // keeps the account's device list, so computers on the same account connect without a code or a separate approval.

    static let accountService = "https://snowremote.com"

    /// The core hands over the sign-in whenever it changes (a refresh token works once): keep the newest.
    fileprivate func accountSessionChanged(_ data: Data) {
        guard let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            snowSessionEnded = true
            sessionAccountID = nil
            signedIn = false
            account = nil
            approvals = []
            return
        }
        snowSessionEnded = false
        sessionAccountID = obj["account_id"] as? String
        if let u = obj["username"] as? String, !u.isEmpty { accountUser = u }
        signedIn = true
    }

    /// Runs a core call off the main thread.
    private func accountCall<T: Sendable>(_ f: @escaping @Sendable (MobilecoreCore) throws -> T) async -> Result<T, Error> {
        guard let core else { return .failure(NSError(domain: "AnyRemote", code: 0, userInfo: [NSLocalizedDescriptionKey: "核心未启动"])) }
        return await Task.detached { Result { try f(core) } }.value
    }

    /// A call the screens wait on: the spinner while it runs, its error after. True when it worked.
    @discardableResult
    private func accountAction<T: Sendable>(_ f: @escaping @Sendable (MobilecoreCore) throws -> T, then: (T) -> Void = { _ in }) async -> Bool {
        guard !accountBusy else { return false }
        accountBusy = true
        accountError = nil
        let r = await accountCall(f)
        accountBusy = false
        switch r {
        case .success(let v):
            then(v)
            return true
        case .failure(let e):
            accountError = e.localizedDescription
            return false
        }
    }

    nonisolated private static func json<T: Decodable>(_ s: String, as: T.Type) throws -> T {
        try JSONDecoder().decode(T.self, from: Data(s.utf8))
    }

    private func signedInWith(_ st: AccountStatus) {
        account = st
        signedIn = true
        if !st.provider.isEmpty { lastSignInWay = st.provider }
        if !tailnet.running && !wireguardOn && !accountRemindTailscaleDismissed {
            Task { // wait for the sign-in sheet to finish dismissing before presenting the alert
                try? await Task.sleep(for: .seconds(0.8))
                if signedIn && !tailnet.running && !wireguardOn && !accountRemindTailscaleDismissed {
                    accountRemindTailscale = true
                }
            }
        }
        startAccountPolling()
    }

    func signIn(username: String, password: String, register: Bool) async -> Bool {
        let user = username.trimmingCharacters(in: .whitespacesAndNewlines)
        let service = Self.accountService
        return await accountAction({ core in
            var err: NSError?
            let s = register ? core.accountRegister(service, username: user, password: password, error: &err)
                : core.accountSign(in: service, username: user, password: password, error: &err)
            if let err { throw err }
            return try Self.json(s, as: AccountStatus.self)
        }) { st in
            signedInWith(st)
        }
    }

    /// Which web sign-ins the account service has on; none when it can't be asked.
    func fetchAccountProviders() async {
        if let at = providersAt, Date().timeIntervalSince(at) < 300 { return }
        let service = Self.accountService
        let r = await accountCall { core in
            var err: NSError?
            let s = core.accountProvidersJSON(service, error: &err)
            if let err { throw err }
            return (try Self.json(s, as: AccountProviders.self), s)
        }
        switch r {
        case .success(let (p, raw)):
            providersAt = Date()
            UserDefaults.standard.set(raw, forKey: Self.providersKey)
            accountProviders = p
            accountProvidersState = .loaded
        case .failure:
            // What was fetched before still holds; with nothing yet, the page offers 重试.
            if accountProvidersState != .loaded { accountProvidersState = .failed }
        }
    }

    /// 重试 on the sign-in page after the service couldn't be asked.
    func retryAccountProviders() async {
        if accountProvidersState == .failed { accountProvidersState = .loading }
        await fetchAccountProviders()
    }

    func receiveGoogleReturn(_ url: URL) -> Bool {
        webAuth.receiveGoogleReturn(url)
    }

    /// Signs in with GitHub or Google: the page in the web-auth sheet, then the core finishes it. Closing
    /// the sheet is no error.
    /// With link, the GitHub or Google account is added to the signed-in account instead.
    @discardableResult
    func signIn(with provider: OAuthProvider, link: Bool = false) async -> Bool {
        guard !accountBusy, oauthBusy == nil else { return false }
        if provider == .apple { return await signInWithApple(link: link) }
        if provider == .tailscale { tailnetLogin(); return true }
        let service = Self.accountService
        oauthBusy = provider
        accountError = nil
        defer { oauthBusy = nil }

        // The page to open and the scheme it comes back on.
        let begin = await accountCall { core -> (String, String) in
            var err: NSError?
            switch provider {
            case .github:
                let url = core.accountGitHubBegin(service, error: &err)
                if let err { throw err }
                return (url, "anyremote")
            case .discord:
                let url = core.accountDiscordBegin(service, error: &err)
                if let err { throw err }
                return (url, "anyremote")
            case .x, .vercel:
                let url = core.accountCodeBegin(service, provider: provider.rawValue, error: &err)
                if let err { throw err }
                return (url, "anyremote")
            case .passkey:
                return (core.accountPasskeyBegin(service, signup: false), "anyremote")
            case .apple:
                throw NSError(domain: "AnyRemote", code: 0, userInfo: [NSLocalizedDescriptionKey: "Apple 登录走系统面板"])
            case .tailscale:
                throw NSError(domain: "AnyRemote", code: 0, userInfo: [NSLocalizedDescriptionKey: "Tailscale 登录走内置节点"])
            case .google:
                let s = core.accountGoogleBegin(service, error: &err)
                if let err { throw err }
                struct Start: Decodable { var url: String; var callback_scheme: String }
                let st = try Self.json(s, as: Start.self)
                return (st.url, st.callback_scheme)
            }
        }
        let page: URL, scheme: String
        switch begin {
        case .success(let (u, sch)):
            guard let url = URL(string: u) else {
                accountError = "登录页面地址不对"
                return false
            }
            page = url
            scheme = sch
        case .failure(let e):
            accountError = e.localizedDescription
            return false
        }

        let callback: URL
        do {
            callback = try await webAuth.start(page, callbackScheme: scheme)
        } catch {
            core?.accountOAuthCancel()
            if !(error is WebAuth.Canceled) { accountError = error.localizedDescription }
            return false
        }

        let cb = callback.absoluteString
        return await accountAction({ core in
            var err: NSError?
            let s: String
            switch (provider, link) {
            case (.github, false): s = core.accountGitHubFinish(service, callbackURL: cb, error: &err)
            case (.google, false): s = core.accountGoogleFinish(service, callbackURL: cb, error: &err)
            case (.github, true): s = core.accountGitHubLink(cb, error: &err)
            case (.discord, false): s = core.accountDiscordFinish(service, callbackURL: cb, error: &err)
            case (.discord, true): s = core.accountDiscordLink(cb, error: &err)
            case (.x, false), (.vercel, false), (.passkey, false): s = core.accountCodeFinish(service, callbackURL: cb, error: &err)
            case (.x, true), (.vercel, true), (.passkey, true): s = core.accountCodeLink(cb, error: &err)
            case (.google, true): s = core.accountGoogleLinkFinish(cb, error: &err)
            case (.apple, _), (.tailscale, _): s = ""
            }
            if let err { throw err }
            return try Self.json(s, as: AccountStatus.self)
        }) { st in
            if link { linkedWith(st) } else { signedInWith(st) }
        }
    }

    /// Signs in with Apple through the system sheet (or, with link, adds the Apple ID to the account).
    private func signInWithApple(link: Bool) async -> Bool {
        guard let core else { return false }
        let service = Self.accountService
        oauthBusy = .apple
        accountError = nil
        defer { oauthBusy = nil }
        let got: (token: String, code: String)
        do {
            got = try await appleAuth.start(nonce: core.accountAppleNonce())
        } catch {
            core.accountOAuthCancel()
            if !(error is WebAuth.Canceled) { accountError = error.localizedDescription }
            return false
        }
        return await accountAction({ core in
            var err: NSError?
            let s = link ? core.accountAppleLink(got.token, authCode: got.code, error: &err)
                : core.accountAppleSign(in: service, identityToken: got.token, authCode: got.code, error: &err)
            if let err { throw err }
            return try Self.json(s, as: AccountStatus.self)
        }) { st in
            if link { linkedWith(st) } else { signedInWith(st) }
        }
    }

    /// Adds a passkey to the signed-in account: the account service's page in the web-auth sheet, which
    /// ends on anyremote://auth/passkey?linked=1. True when one was added.
    @discardableResult
    func addPasskey() async -> Bool {
        guard !accountBusy, oauthBusy == nil else { return false }
        oauthBusy = .passkey
        accountError = nil
        defer { oauthBusy = nil }
        let r = await accountCall { core -> String in
            var err: NSError?
            let u = core.accountPasskeyAddURL(&err)
            if let err { throw err }
            return u
        }
        guard case .success(let u) = r, let page = URL(string: u) else {
            if case .failure(let e) = r { accountError = e.localizedDescription }
            return false
        }
        do {
            let cb = try await webAuth.start(page, callbackScheme: "anyremote")
            guard cb.absoluteString.contains("linked=1") else { return false }
        } catch {
            if !(error is WebAuth.Canceled) { accountError = error.localizedDescription }
            return false
        }
        await refreshAccount(showError: true)
        return true
    }

    // MARK: Email sign-up

    /// The kind of the last account error, when the screen does something about it.
    @Published private(set) var accountErrorKind: AccountErrorKind?
    /// Set when anyremote://auth/email opens the app (the verification or new-password page's button):
    /// 设置 › 账号 opens, and its form switches to the email sign-in and clears this.
    @Published var emailLinkPending = false
    /// 设置 › 账号 is open by the app's doing (the email link), not a tap.
    @Published var showAccount = false

    func openedEmailLink() {
        guard !signedIn else { return }
        accountError = nil
        accountErrorKind = nil
        emailLinkPending = true
        tab = .me
        showAccount = true
    }

    private func noteErrorKind() {
        accountErrorKind = accountError.flatMap { AccountErrorKind(rawValue: MobilecoreAccountErrorKind($0)) }
    }

    /// Makes an account with an email and password and mails its verification link. True when it went.
    func emailRegister(email: String, password: String) async -> Bool {
        let service = Self.accountService
        let e = email.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        defer { noteErrorKind() }
        return await accountAction { core in
            var err: NSError?
            _ = core.accountEmailRegister(service, email: e, password: password, error: &err)
            if let err { throw err }
        }
    }

    /// Mails the verification link again.
    func emailResend(email: String) async -> Bool {
        let service = Self.accountService
        let e = email.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        defer { noteErrorKind() }
        return await accountAction { core in
            var err: NSError?
            _ = core.accountEmailResend(service, email: e, error: &err)
            if let err { throw err }
        }
    }

    /// Mails a link to the page where a new password is chosen.
    func emailForgot(email: String) async -> Bool {
        let service = Self.accountService
        let e = email.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        defer { noteErrorKind() }
        return await accountAction { core in try core.accountEmailForgot(service, email: e) }
    }

    /// Signs in with a verified email and its password; accountErrorKind says why it didn't.
    func emailSignIn(email: String, password: String) async -> Bool {
        let service = Self.accountService
        let e = email.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        defer { noteErrorKind() }
        return await accountAction({ core in
            var err: NSError?
            let s = core.accountEmailSign(in: service, email: e, password: password, error: &err)
            if let err { throw err }
            return try Self.json(s, as: AccountStatus.self)
        }) { st in
            accountUser = e
            signedInWith(st)
        }
    }

    /// Re-reads the account; while this phone waits to be let in, often, else now and then.
    func startAccountPolling() {
        accountPoll?.cancel()
        guard signedIn, active else { return }
        accountPoll = Task { [weak self] in
            while !Task.isCancelled {
                guard let self, self.signedIn, self.active else { return }
                await self.refreshAccount()
                try? await Task.sleep(for: .seconds(self.accountPending ? 4 : 30))
            }
        }
    }

    func refreshAccount(showError: Bool = false) async {
        guard signedIn else { return }
        let r = await accountCall { core in
            var err: NSError?
            let s = core.accountStatusJSON(&err)
            if let err { throw err }
            return try Self.json(s, as: AccountStatus.self)
        }
        switch r {
        case .success(let st):
            account = st
            if !st.provider.isEmpty, lastSignInWay != st.provider { lastSignInWay = st.provider }
            if let u = st.usernames.first {
                accountUser = u
            } else if let e = st.identities.compactMap({ $0.email }).first(where: { !$0.isEmpty }) {
                accountUser = e // signed up with GitHub or Google: no username
            }
            if st.active {
                let a = await accountCall { core in
                    var err: NSError?
                    let s = core.accountApprovalsJSON(&err)
                    if let err { throw err }
                    return try Self.json(s, as: [PendingApproval].self)
                }
                if case .success(let list) = a { approvals = list }
                let h = await accountCall { core in
                    var err: NSError?
                    let s = core.accountSignInsJSON(&err)
                    if let err { throw err }
                    return try Self.json(s, as: [SignInRecord].self)
                }
                if case .success(let list) = h { signIns = list }
            } else {
                approvals = []
                signIns = []
            }
        case .failure(let e):
            if showError { accountError = e.localizedDescription }
        }
    }

    func approve(_ a: PendingApproval) async {
        if await accountAction({ core in try core.accountApprove(a.id) }) {
            approvals.removeAll { $0.id == a.id }
            await refreshAccount()
        }
    }

    func deny(_ a: PendingApproval) async {
        await accountAction({ core in try core.accountDeny(a.id) }) { _ in approvals.removeAll { $0.id == a.id } }
    }

    func removeFromAccount(_ d: AccountDevice) async {
        if await accountAction({ core in try core.accountRemoveDevice(d.deviceID) }) { await refreshAccount() }
    }

    /// The name to show for the account: its nickname, else the username or address it signed in with.
    var accountName: String {
        if let n = account?.name.trimmingCharacters(in: .whitespaces), !n.isEmpty { return n }
        return accountUser
    }

    /// Fetches the account's picture when its URL changed.
    private func syncAvatar() {
        let url = signedIn ? (account?.avatarURL ?? "") : ""
        guard url != avatarFor else { return }
        avatarFor = url
        guard !url.isEmpty else {
            avatar = nil
            return
        }
        Task { [weak self] in
            guard let self else { return }
            let r = await self.accountCall { core in try core.accountAvatar(url) }
            if case .success(let data) = r, self.avatarFor == url, let img = UIImage(data: data) {
                self.avatar = img
            }
        }
    }

    /// Changes the account's nickname ("" clears it).
    func setAccountName(_ name: String) async -> Bool {
        let n = name.trimmingCharacters(in: .whitespacesAndNewlines)
        return await accountAction({ core in
            var err: NSError?
            let s = core.accountSetName(n, error: &err)
            if let err { throw err }
            return try Self.json(s, as: AccountStatus.self)
        }) { account = $0 }
    }

    /// Uploads a picture for the account (the core crops and shrinks it); nil removes it.
    func setAccountAvatar(_ data: Data?) async -> Bool {
        await accountAction({ core in
            var err: NSError?
            let s = data.map { core.accountSetAvatar($0, error: &err) } ?? core.accountRemoveAvatar(&err)
            if let err { throw err }
            return try Self.json(s, as: AccountStatus.self)
        }) { account = $0 }
    }

    /// Removes a way to sign in (the last one can't go).
    func unlink(_ identity: AccountIdentity) async {
        await accountAction({ core in
            var err: NSError?
            let s = core.accountUnlink(identity.id, error: &err)
            if let err { throw err }
            return try Self.json(s, as: AccountStatus.self)
        }) { account = $0 }
    }

    /// Gives an account made with GitHub or Google a username and password too.
    func linkPassword(username: String, password: String) async -> Bool {
        let u = username.trimmingCharacters(in: .whitespacesAndNewlines)
        return await accountAction({ core in
            var err: NSError?
            let s = core.accountLinkPassword(u, password: password, error: &err)
            if let err { throw err }
            return try Self.json(s, as: AccountStatus.self)
        }) { st in
            linkedWith(st)
            if st.merge == nil { accountUser = u }
        }
    }

    /// Takes a binding's answer: added, or another account's.
    private func linkedWith(_ st: AccountStatus) {
        account = st
        mergeOffer = st.merge
    }

    /// 合并: the other account's ways to sign in and its devices move to this one.
    func mergeAccount() async -> Bool {
        await accountAction({ core in
            var err: NSError?
            let s = core.accountMerge(&err)
            if let err { throw err }
            return try Self.json(s, as: AccountStatus.self)
        }) { account = $0 }
    }

    /// 注销账号: deletes the account for good; every device on it is signed out.
    func deleteAccount() async {
        guard await accountAction({ core in try core.accountDelete() }) else { return }
        accountPoll?.cancel()
        signedIn = false
        account = nil
        approvals = []
        accountUser = ""
        lastSignInWay = ""
    }

    func changePassword(old: String, new: String) async -> Bool {
        await accountAction { core in try core.accountChangePassword(old, newPassword: new) }
    }

    func signOut() async {
        accountPoll?.cancel()
        await accountAction { core in try core.accountSignOut() }
        signedIn = false
        account = nil
        approvals = []
    }

    var deviceID: String { core?.deviceID() ?? "" }
}

private final class PhoneSSHKeyVault: NSObject, MobilecoreSSHKeyVaultProtocol {
    func readKey(_ slot: String?) -> String {
        guard let slot, slot.hasPrefix("ssh.private.") else { return "" }
        return Keychain.get(slot) ?? ""
    }

    func writeKey(_ slot: String?, value: String?) -> Bool {
        guard let slot, slot.hasPrefix("ssh.private.") else { return false }
        return Keychain.set(slot, value, deviceOnly: true)
    }
}
