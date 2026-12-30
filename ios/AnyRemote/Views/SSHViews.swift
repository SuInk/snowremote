import Mobilecore
import Network
import SwiftTerm
import SwiftUI
import UIKit

/// Network location of an RDP, VNC, or SSH server, inferred from its address.
enum ServerRoute: String, CaseIterable {
    case lan
    case tailscale
    case remote

    var label: String {
        switch self {
        case .lan: return say("局域网", "Local network")
        case .tailscale: return "Tailscale"
        case .remote: return say("远程", "Remote")
        }
    }

    static func of(_ rawAddr: String) -> ServerRoute {
        let host = rawAddr.trimmingCharacters(in: .whitespacesAndNewlines)
            .trimmingCharacters(in: CharacterSet(charactersIn: "[]"))
            .lowercased()
        if host.isEmpty { return .remote }
        if host.hasPrefix("fd7a:115c:a1e0:") || host.hasSuffix(".ts.net") { return .tailscale }
        if host == "localhost" || host == "::1" || host.hasSuffix(".local")
            || host.hasPrefix("fe80:") || host.hasPrefix("fc") || host.hasPrefix("fd") {
            return .lan
        }
        let parts = host.split(separator: ".").compactMap { Int($0) }
        if parts.count == 4, parts.allSatisfy({ (0...255).contains($0) }) {
            let (a, b) = (parts[0], parts[1])
            if a == 100 && (64...127).contains(b) { return .tailscale }
            if a == 10 || a == 127 || (a == 192 && b == 168)
                || (a == 172 && (16...31).contains(b)) || (a == 169 && b == 254) {
                return .lan
            }
        }
        return .remote
    }
}

enum ServerReach: Equatable {
    case looking
    case online
    case unknown
    case offline
}

/// Lightweight TCP reachability probe for RDP / VNC / SSH hosts in the devices list.
@MainActor
final class ServerProber: ObservableObject {
    @Published private var states: [String: ServerReach] = [:]
    private var generation = 0
    private static let queue = DispatchQueue(label: "net.0oq.anyremote.serverprobe", qos: .utility)

    /// Show a pending badge even before onAppear starts the first probe.
    func reach(of host: SSHHost) -> ServerReach {
        states[host.id] ?? .looking
    }

    func probe(_ hosts: [SSHHost], onTailscale: Bool) {
        generation += 1
        let gen = generation
        let ids = Set(hosts.map(\.id))
        var next = states.filter { ids.contains($0.key) }
        for host in hosts {
            let addr = host.addr.trimmingCharacters(in: .whitespacesAndNewlines)
            let portNum = host.port > 0 ? host.port : SSHHostEditor.defaultPort(host.kind)
            guard !addr.isEmpty, let nwPort = NWEndpoint.Port(rawValue: UInt16(clamping: portNum)) else {
                next[host.id] = .unknown
                continue
            }
            let route = ServerRoute.of(addr)
            let hostID = host.id
            Self.checkTCP(host: addr, port: nwPort, timeout: 0.6) { [weak self] ok in
                Task { @MainActor [weak self] in
                    guard let self, self.generation == gen else { return }
                    if ok {
                        self.states[hostID] = .online
                    } else if route == .tailscale && onTailscale {
                        // Embedded tsnet routes Tailscale inside mobilecore rather than iOS NWConnection.
                        self.states[hostID] = .unknown
                    } else {
                        self.states[hostID] = .offline
                    }
                }
            }
        }
        states = next
    }

    private nonisolated static func checkTCP(host: String, port: NWEndpoint.Port, timeout: TimeInterval, done: @escaping (Bool) -> Void) {
        let conn = NWConnection(host: NWEndpoint.Host(host), port: port, using: .tcp)
        var finished = false
        let finish: (Bool) -> Void = { ok in
            guard !finished else { return }
            finished = true
            conn.stateUpdateHandler = nil
            conn.cancel()
            done(ok)
        }
        conn.stateUpdateHandler = { state in
            switch state {
            case .ready:
                finish(true)
            case .failed, .cancelled:
                finish(false)
            default:
                break
            }
        }
        conn.start(queue: queue)
        queue.asyncAfter(deadline: .now() + timeout) {
            finish(false)
        }
    }
}

// SSH servers: machines that don't run SnowRemote, reached with this phone's keys or a password
// (asked each time unless remembered; 设置 › 密码和密钥). One SSH terminal is open at a time (mobilecore/ssh.go).

/// The 服务器 section of the computers list: the servers added, and a way to add one.
struct SSHServersSection: View {
    @EnvironmentObject private var model: AppModel
    @Binding var adding: Bool
    var query = ""
    var sort: ListSort = .manual
    @AppStorage(ManualOrder.key) private var orderRaw = ""

    private var shown: [SSHHost] {
        let list = model.sshHosts.filter { query.isEmpty || $0.matches(query) }
        switch sort {
        case .manual: return ManualOrder.apply(list, ManualOrder.decode(orderRaw)[ManualOrder.servers] ?? [], id: \.id)
        case .recent: return list.reversed()
        case .name: return list.sorted { $0.displayTitle.localizedStandardCompare($1.displayTitle) == .orderedAscending }
        }
    }

    var body: some View {
        // Only once a server is added: adding one is in the + menu.
        if !shown.isEmpty { section }
    }

    private var section: some View {
        Section {
            ForEach(shown) { ServerRow(host: $0, dots: query.isEmpty) }
        } header: {
            Text("服务器")
        }
    }
}

/// What the servers of a page open. The page presents it: from a row, or the section, the screen was
/// made anew each time the list refreshed, which ended the connection and lost the password being typed.
final class ServerScreens: ObservableObject {
    @Published var opened: SSHHost?
    @Published var editing: SSHHost?
    @Published var deleting: SSHHost?
}

/// For the page an SSHServersSection is on, outside its List.
private struct ServerPresenter: ViewModifier {
    @EnvironmentObject private var model: AppModel
    @StateObject private var screens = ServerScreens()

    func body(content: Content) -> some View {
        content
            .environmentObject(screens)
            // Keep the confirmation alive even if the swiped row is recycled or changes section.
            .alert("删除「\(screens.deleting?.displayTitle ?? "")」？", isPresented: Binding(
                get: { screens.deleting != nil },
                set: { if !$0, screens.deleting != nil { screens.deleting = nil } }
            ), presenting: screens.deleting) { host in
                Button("取消", role: .cancel) {}
                Button("删除", role: .destructive) { model.removeSSHHost(host) }
            } message: { _ in
                Text("服务器本身不受影响。")
            }
            .sheet(item: $screens.editing) { SSHHostEditor(host: $0) }
            .fullScreenCover(item: $screens.opened) { host in
                if host.isDesktop {
                    RemoteDesktopScreen(host: host, core: model.core)
                } else {
                    SSHTerminalScreen(host: host, core: model.core)
                }
            }
    }
}

/// A computer opened over its own screen sharing or SSH (ConnectWay), from whichever view is on top.
struct PickedServer: ViewModifier {
    @EnvironmentObject private var model: AppModel
    let active: Bool

    func body(content: Content) -> some View {
        content
            .sheet(item: Binding(get: { active ? model.serverDraft : nil }, set: { if active { model.serverDraft = $0 } })) { h in
                SSHHostEditor(host: h) { kept in
                    // Once this sheet is gone.
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.5) { model.serverShown = kept }
                }
            }
            .fullScreenCover(item: Binding(get: { active ? model.serverShown : nil }, set: { if active { model.serverShown = $0 } })) { h in
                if h.isDesktop { RemoteDesktopScreen(host: h, core: model.core) } else { SSHTerminalScreen(host: h, core: model.core) }
            }
    }
}

/// 附近: computers found without SnowRemote, but with screen sharing or SSH on.
struct FoundServersSection: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        let found = model.foundServers
        if !found.isEmpty {
            Section("附近") {
                ForEach(found) { s in
                    Button { model.add(s) } label: {
                        HStack(spacing: 14) {
                            Image(systemName: s.way == .vnc ? "display" : "terminal")
                                .font(.title3).foregroundStyle(Color.accentColor).frame(width: 36, height: 28)
                            VStack(alignment: .leading, spacing: 3) {
                                Text(s.name).font(.body.weight(.medium)).foregroundStyle(Color.primary).lineLimit(1)
                                Text(s.way == .vnc ? "屏幕共享" : "SSH").font(.subheadline).foregroundStyle(Color.secondary)
                            }
                            Spacer(minLength: 0)
                        }
                        .padding(.horizontal, 14)
                        .padding(.vertical, 12)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.bouncyCard)
                    .deviceCard()
                    .cardRow()
                }
            }
        }
    }
}

extension View {
    func presentsServers() -> some View { modifier(ServerPresenter()) }
}

/// One server, and what its menu opens, drawn as a computer card with its screen thumbnail.
struct ServerRow: View {
    @EnvironmentObject private var model: AppModel
    @EnvironmentObject private var screens: ServerScreens
    let host: SSHHost
    let dots: Bool
    var reach: ServerReach = .unknown

    private var menu: some View {
        ServerMenu(host: host, open: { screens.opened = host }, edit: { screens.editing = host }, delete: { screens.deleting = host })
    }

    var body: some View {
        Button {
            if !CardSwipe.justSwiped, !HoldGate.justHeld { screens.opened = host }
        } label: {
            HStack(spacing: 14) {
                ScreenThumb(image: host.isDesktop ? model.cardPicture(host.id) : nil,
                            badge: .server(reach, route: ServerRoute.of(host.addr)),
                            dim: reach == .offline, server: !host.isDesktop)
                VStack(alignment: .leading, spacing: 4) {
                    Text(host.displayTitle)
                        .font(.body.weight(.semibold))
                        .foregroundStyle(Color.primary)
                        .lineLimit(1)
                    Text(host.summaryText)
                        .font(.subheadline)
                        .foregroundStyle(Color.secondary)
                        .lineLimit(1)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.vertical, 4)
            }
            .padding(.trailing, dots ? cardMenuWidth : 14)
            .deviceCard()
        }
        .buttonStyle(.bouncyCard)
        .modifier(ServerRowMenu(dots: dots, name: host.displayTitle) { menu })
        .onAppear { if host.isDesktop { model.loadScreenStill(host.id) } }
        .cardSwipe(CardAction.manage(edit: { screens.editing = host }, delete: { screens.deleting = host }))
        .cardRow()
    }
}

private struct ServerRowMenu<Items: View>: ViewModifier {
    let dots: Bool
    let name: String
    @ViewBuilder var items: Items

    func body(content: Content) -> some View {
        if dots {
            content.cardMenu(name: name) { items }
        } else {
            content.holdMenu { items }
        }
    }
}

extension SSHHost {
    func matches(_ q: String) -> Bool { [displayTitle, addr].contains { $0.localizedCaseInsensitiveContains(q) } }
}

/// A server's ⋯, and what holding it opens.
private struct ServerMenu: View {
    @Environment(\.menuPick) private var pick
    let host: SSHHost
    let open: () -> Void
    let edit: () -> Void
    let delete: () -> Void

    var body: some View {
        if host.isDesktop {
            Button { pick(open) } label: { Label("桌面", systemImage: "display") }
        } else {
            Button { pick(open) } label: { Label("新建终端", systemImage: "plus.rectangle") }
        }
        Button { pick(edit) } label: { Label("编辑", systemImage: "pencil") }
        Divider()
        Button(role: .destructive) { pick(delete) } label: { Label("删除", systemImage: "trash") }
    }
}

private struct SSHHostRow: View {
    let host: SSHHost

    var body: some View {
        HStack(spacing: 14) {
            Image(systemName: host.isDesktop ? "display" : "terminal")
                .font(.title3)
                .foregroundStyle(Color.accentColor)
                .frame(width: 36, height: 28)
            VStack(alignment: .leading, spacing: 3) {
                Text(host.displayTitle)
                    .font(.body.weight(.medium)).foregroundStyle(Color.primary).lineLimit(1)
                Text(host.summaryText)
                    .font(.subheadline).foregroundStyle(Color.secondary).lineLimit(1)
            }
            Spacer(minLength: 0)
        }
    }
}

// MARK: - Add / edit

/// Adds a server, or changes one: where it is, who signs in, and how.
struct SSHHostEditor: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @State private var original: SSHHost
    var allowSnowRemote: Bool = false
    var title: String? = nil
    var saved: (SSHHost) -> Void = { _ in }
    @State private var name: String
    @State private var addr: String
    @State private var port: String
    @State private var user: String
    @State private var auth: String
    @State private var kind: String
    @State private var password = ""
    @State private var hasPassword = false
    @State private var error: String?
    @State private var triedSnowRemote = false
    /// The name of the key an ssh command pasted signs in with.
    @State private var keyFile = ""

    init(host: SSHHost, allowSnowRemote: Bool = false, title: String? = nil, saved: @escaping (SSHHost) -> Void = { _ in }) {
        _original = State(initialValue: host)
        self.allowSnowRemote = allowSnowRemote
        self.title = title
        self.saved = saved
        let initialKind = (allowSnowRemote && host.id.isEmpty) ? "snowremote" : host.kind
        _name = State(initialValue: host.name)
        _addr = State(initialValue: host.addr)
        _kind = State(initialValue: initialKind)
        _port = State(initialValue: host.port > 0 && host.port != Self.defaultPort(initialKind) ? String(host.port) : "")
        _user = State(initialValue: host.user)
        _auth = State(initialValue: host.auth == "password" ? "password" : "key")
    }

    private var isNew: Bool { original.id.isEmpty }

    private var sameLogin: Bool {
        original.kind == kind && original.addr == addr.trimmingCharacters(in: .whitespaces)
            && original.user == user.trimmingCharacters(in: .whitespaces)
            && original.port == (port.isEmpty ? Self.defaultPort(kind) : Int(port))
    }

    private var passwordHint: String {
        var lines = ["填写的密码将保存在本机钥匙串中。"]
        if kind == "rdp" { lines.append("请使用 Windows 账户密码，不能用 PIN 码。") }
        if hasPassword && !sameLogin { lines.append("登录信息已更改，保存后会清除原密码。") }
        return lines.joined(separator: "\n")
    }

    static func defaultPort(_ kind: String) -> Int {
        switch kind {
        case "vnc": return 5900
        case "rdp": return 3389
        default: return 22
        }
    }

    private var snowRemoteBusy: Bool {
        kind == "snowremote" && triedSnowRemote && model.connection.isConnecting
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Picker("类型", selection: $kind) {
                        if allowSnowRemote && isNew {
                            Text("SnowRemote").tag("snowremote")
                        }
                        Text("SSH").tag("ssh")
                        Text("VNC").tag("vnc")
                        Text("RDP").tag("rdp")
                    }
                    .pickerStyle(.segmented)
                    .listRowBackground(Color.clear)
                    .listRowInsets(EdgeInsets())
                } footer: {
                    switch kind {
                    case "snowremote": Text("输入已打开 SnowRemote 的电脑 IP 或域名（支持局域网、系统 Tailscale 100.x、MagicDNS 等）。")
                    case "vnc": Text("看整个桌面：Mac 的「屏幕共享」、Linux 的 VNC、树莓派。")
                    case "rdp": Text("看整个桌面：Windows 远程桌面。")
                    default: Text("不用在服务器上装 SnowRemote，开着 SSH 就行。")
                    }
                }
                Section {
                    field("地址", kind == "snowremote" ? "100.101.102.103 或 192.168.1.20" : "192.168.1.20 或 example.com", $addr)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .onChange(of: addr) { old, new in
                            error = nil
                            triedSnowRemote = false
                            if kind == "ssh", new.count > old.count + 3 { takeCommand() } // pasted, not typed
                        }
                    if kind != "snowremote" {
                        field("端口", String(Self.defaultPort(kind)), $port)
                            .keyboardType(.numberPad)
                        field("用户名", kind == "vnc" ? "连 Mac 时填" : "必填", $user)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .textContentType(.username)
                        if kind == "rdp" || kind == "vnc" {
                            DesktopPasswordField(prompt: hasPassword && sameLogin ? "留空保留已存密码" : "可在连接时输入",
                                                 password: $password)
                        }
                    }
                    field("名称", "可不填", $name)
                } footer: {
                    if kind == "snowremote" {
                        if snowRemoteBusy, !model.connection.approvalCode.isEmpty {
                            Text("核对两端连接码 \(model.connection.approvalCode)，在电脑上点「允许」。")
                        } else if snowRemoteBusy {
                            Text("正在连接电脑…")
                        } else if triedSnowRemote, model.connection.phase == .failed {
                            Text(model.connection.errorMessage).foregroundStyle(.red)
                        } else {
                            Text("连接成功后会自动记住该电脑。")
                        }
                    } else if kind == "ssh" {
                        if !keyFile.isEmpty {
                            Text("这条命令用密钥 \(keyFile) 登录，先在「凭证」里添加它。").foregroundStyle(.orange)
                        } else if isNew {
                            Text("可以直接粘贴整条 ssh 命令")
                        }
                    } else {
                        Text(passwordHint)
                    }
                }

                if kind == "ssh" {
                Section {
                    Picker("登录方式", selection: $auth) {
                        Text("本机密钥").tag("key")
                        Text("密码").tag("password")
                    }
                    .pickerStyle(.segmented)
                    .listRowBackground(Color.clear)
                    .listRowInsets(EdgeInsets())
                } header: {
                    Text("登录方式")
                } footer: {
                    if auth == "password" {
                        Text("连接时输入，可以选择记住。")
                    }
                }

                if auth == "key" {
                    Section {
                        SSHPublicKeyView(key: model.sshPublicKey)
                    } header: {
                        Text("这台手机的公钥")
                    } footer: {
                        Text("把这一行加到服务器的 ~/.ssh/authorized_keys 里")
                    }
                }
                }

                if let error {
                    Section {
                        Label(error, systemImage: "exclamationmark.triangle.fill")
                            .foregroundStyle(.red)
                    }
                }
            }
            .navigationTitle(title ?? (isNew ? (allowSnowRemote ? "手动添加" : "添加电脑") : "编辑"))
            .onAppear {
                guard !isNew else { return }
                hasPassword = (original.isDesktop && Keychain.contains(original.desktopPasswordKey))
                    || SSHSavedPassword.remembered(in: model.core).contains { $0.id == original.id }
            }
            .onChange(of: kind) { _, _ in
                password = ""
                error = nil
                triedSnowRemote = false
            }
            .onChange(of: model.connection.phase) { _, p in
                if kind == "snowremote", triedSnowRemote, p == .connected {
                    dismiss()
                }
            }
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    if snowRemoteBusy {
                        ProgressView()
                    } else {
                        Button(kind == "snowremote" ? "连接" : (isNew ? "添加" : "保存")) { save() }
                            .disabled(addr.trimmingCharacters(in: .whitespaces).isEmpty
                                || (kind != "snowremote" && kind != "vnc" && user.trimmingCharacters(in: .whitespaces).isEmpty))
                    }
                }
            }
        }
        .presentationDetents([.large])
    }

    private func field(_ title: String, _ hint: String, _ text: Binding<String>) -> some View {
        LabeledContent(title) {
            TextField(hint, text: text).multilineTextAlignment(.trailing).accessibilityLabel(title)
        }
    }

    /// Fills the form from an ssh command, or user@host:port, in the address.
    private func takeCommand() {
        guard kind == "ssh",
              let t = try? JSONDecoder().decode(SSHCommandTarget.self, from: Data(MobilecoreParseSSHCommand(addr).utf8))
        else { return }
        error = t.message.isEmpty ? nil : t.message
        guard t.ok else { return }
        addr = t.addr
        if t.port > 0 { port = t.port == Self.defaultPort(kind) ? "" : String(t.port) }
        if !t.user.isEmpty { user = t.user }
        keyFile = t.key_file
        if !keyFile.isEmpty { auth = "key" }
    }

    private func save() {
        error = nil
        if kind == "snowremote" {
            error = model.connect(address: addr, named: name)
            triedSnowRemote = (error == nil)
            return
        }
        takeCommand() // typed rather than pasted
        if error != nil { return }
        let p = port.trimmingCharacters(in: .whitespaces)
        var portNumber = Self.defaultPort(kind)
        if !p.isEmpty {
            guard let n = Int(p), (1...65535).contains(n) else {
                error = "端口要是 1 到 65535 之间的数字"
                return
            }
            portNumber = n
        }
        var h = original
        h.name = name.trimmingCharacters(in: .whitespaces)
        h.addr = addr.trimmingCharacters(in: .whitespaces)
        h.port = portNumber
        h.user = user.trimmingCharacters(in: .whitespaces)
        h.auth = kind == "ssh" ? auth : "password"
        h.kind = kind
        if let msg = model.saveSSHHost(h, saved: finishSaving) {
            error = msg
        }
    }

    private func finishSaving(_ kept: SSHHost) {
        let changed = !isNew && original.desktopPasswordKey != kept.desktopPasswordKey
        if changed && (original.isDesktop || kept.isDesktop) {
            if original.isDesktop { Keychain.set(original.desktopPasswordKey, nil) }
            if hasPassword { model.core?.setSSHPassword(kept.id, password: "") }
            hasPassword = false
        }
        if kept.isDesktop && !password.isEmpty {
            guard Keychain.set(kept.desktopPasswordKey, password, deviceOnly: true) else {
                original = kept // retry this record, even if the initial save assigned a new ID
                error = "电脑已保存，密码未能写入钥匙串。可重试或留空后在连接时输入。"
                return
            }
            if hasPassword { model.core?.setSSHPassword(kept.id, password: "") }
        }
        password = ""
        saved(kept)
        dismiss()
    }
}

/// This phone's public key, to select or copy.
struct SSHPublicKeyView: View {
    let key: String
    @State private var copied = false

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(key.isEmpty ? "公钥还没准备好" : key)
                .font(.system(.footnote, design: .monospaced))
                .foregroundStyle(key.isEmpty ? Color.secondary : Color.primary)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
            Button {
                UIPasteboard.general.string = key
                copied = true
                Task {
                    try? await Task.sleep(for: .seconds(2))
                    copied = false
                }
            } label: {
                Label(copied ? "已复制" : "复制", systemImage: copied ? "checkmark" : "doc.on.doc")
            }
            .buttonStyle(.borderless)
            .disabled(key.isEmpty)
        }
        .padding(.vertical, 4)
    }
}

// MARK: - The terminal

/// One SSH connection, from dialing to the server closing it. It is the terminal view's delegate:
/// what is typed goes to the server, and the view's size is the shell's.
final class SSHSession: NSObject, ObservableObject {
    enum Phase: Equatable {
        case connecting
        case needPassword(message: String)
        case unknownHost(fingerprint: String, message: String)
        case hostChanged(fingerprint: String, message: String)
        case failed(code: String, message: String)
        case connected
        /// The connection dropped and the core is making it again; the terminal stays.
        case reconnecting(attempt: Int)
        /// message is why it couldn't be made again, "" when the shell ended.
        case closed(message: String)
    }

    @Published var phase: Phase = .connecting {
        didSet { phase == .connected ? startStats() : stopStats() }
    }
    /// The server's usage, every few seconds while connected.
    @Published var stats: SSHStats?
    private var statsTask: Task<Void, Never>?
    let host: SSHHost
    private let core: MobilecoreCore?
    weak var view: TerminalView?
    /// Each OpenSSH gets its own number; output and closings of an older one are ignored.
    private var attempt = 0
    /// What the core said of this attempt's connection before openSSH returned.
    private var early: Phase?
    private var leaving = false
    /// The password just typed, until the fingerprint asked about after it is answered. Never kept.
    private var typed: (password: String, remember: Bool)?
    private var cols = 80
    private var rows = 24

    init(host: SSHHost, core: MobilecoreCore?) {
        self.host = host
        self.core = core
    }

    /// Dials the server off the main thread; password and trust as the user just gave them.
    func connect(password: String = "", trust: String = "", remember: Bool = false) {
        guard let core else {
            phase = .failed(code: "error", message: "核心未启动")
            return
        }
        attempt += 1
        let n = attempt
        if !password.isEmpty { typed = (password, remember) }
        early = nil
        phase = .connecting
        if let view { (cols, rows) = view.openingSize }
        let sink = SSHSink(session: self, attempt: n)
        let id = host.id, c = cols, r = rows
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            let json = core.openSSH(id, password: password, trust: trust, remember: remember, cols: c, rows: r, sink: sink)
            let res = (try? JSONDecoder().decode(SSHResult.self, from: Data(json.utf8)))
                ?? SSHResult(code: "error", message: "连接失败")
            DispatchQueue.main.async {
                if let self {
                    self.finish(res, attempt: n)
                } else if res.ok {
                    core.closeSSH() // the screen went away while dialing
                }
            }
        }
    }

    private func finish(_ r: SSHResult, attempt n: Int) {
        guard n == attempt else { return }
        if leaving {
            if r.ok { core?.closeSSH() }
            return
        }
        guard r.ok else {
            phase = Self.phase(for: r)
            switch phase {
            case .unknownHost, .hostChanged: break
            default: typed = nil
            }
            return
        }
        typed = nil
        phase = early ?? .connected
        early = nil
        guard phase == .connected else { return }
        if let t = view?.getTerminal(), TerminalView.laidOut(cols: t.cols) { core?.sshResize(t.cols, rows: t.rows) }
        _ = view?.becomeFirstResponder()
    }

    private static func phase(for r: SSHResult) -> Phase {
        switch r.code {
        case "need-password": return .needPassword(message: r.message)
        case "unknown-host": return .unknownHost(fingerprint: r.fingerprint, message: r.message)
        case "host-changed": return .hostChanged(fingerprint: r.fingerprint, message: r.message)
        default: return .failed(code: r.code, message: r.message.isEmpty ? "连接失败" : r.message)
        }
    }

    /// The terminal is open, if only waiting for its connection to come back.
    var live: Bool {
        switch phase {
        case .connected, .reconnecting: return true
        default: return false
        }
    }

    /// The app is back in front, or the user asks to reconnect now.
    func wake() {
        if live { core?.wakeSSH() }
    }

    /// Gives up on reconnecting.
    func stopReconnecting() { core?.closeSSH() }

    /// The user accepted the server's fingerprint: goes on with the password typed before it was asked.
    func trust(_ fingerprint: String) {
        connect(password: typed?.password ?? "", trust: fingerprint, remember: typed?.remember ?? false)
    }

    /// The user gave up on a prompt: say why nothing is connected, with a way to try again.
    func cancelPrompt(_ message: String) {
        typed = nil
        phase = .failed(code: "cancel", message: message)
    }

    func forgetKeyAndRetry() {
        core?.forgetSSHHostKey(host.id)
        connect(password: typed?.password ?? "", remember: typed?.remember ?? false)
    }

    func reconnect() {
        view?.feed(text: "\r\n")
        connect()
    }

    /// The first dial, once the screen is up.
    func start() {
        if attempt == 0 { connect() }
    }

    private func startStats() {
        guard statsTask == nil, let core else { return }
        statsTask = Task { [weak self] in
            while !Task.isCancelled {
                let json = await Task.detached { core.sshStatsJSON() }.value
                guard !Task.isCancelled else { return }
                if let st = try? JSONDecoder().decode(SSHStats.self, from: Data(json.utf8)) {
                    await MainActor.run { self?.stats = st }
                }
                try? await Task.sleep(for: .seconds(3))
            }
        }
    }

    private func stopStats() {
        statsTask?.cancel()
        statsTask = nil
    }

    /// Leaving the screen ends the connection.
    func close() {
        stopStats()
        leaving = true
        if live { core?.closeSSH() }
    }

    fileprivate func output(_ bytes: [UInt8], attempt n: Int) {
        guard n == attempt else { return }
        view?.feed(byteArray: bytes[...])
        view?.showCaret()
    }

    fileprivate func state(_ name: String, tries: Int, result: String, attempt n: Int) {
        guard n == attempt, !leaving else { return }
        let next: Phase
        switch name {
        case "open": next = .connected
        case "reconnecting": next = .reconnecting(attempt: tries)
        default:
            let r = try? JSONDecoder().decode(SSHResult.self, from: Data(result.utf8))
            // Out of reach: what the terminal printed stays readable. A sign-in or a fingerprint is asked about.
            if let r, r.code != "error" { next = Self.phase(for: r) } else { next = .closed(message: r?.message ?? "") }
        }
        switch phase {
        case .connecting: early = next
        case .connected, .reconnecting: phase = next
        default: break
        }
    }
}

/// The core's sink for one OpenSSH: hands output and the closing to the session on the main thread.
private final class SSHSink: NSObject, MobilecoreSSHSinkProtocol {
    weak var session: SSHSession?
    let attempt: Int

    init(session: SSHSession, attempt: Int) {
        self.session = session
        self.attempt = attempt
    }

    func onOutput(_ data: Data?) {
        guard let data, !data.isEmpty else { return }
        let bytes = [UInt8](data)
        let n = attempt
        DispatchQueue.main.async { [weak session] in session?.output(bytes, attempt: n) }
    }

    func onState(_ phase: String?, attempt tries: Int, result: String?) {
        let n = attempt
        DispatchQueue.main.async { [weak session] in
            session?.state(phase ?? "", tries: tries, result: result ?? "", attempt: n)
        }
    }
}

extension SSHSession: TerminalViewDelegate {
    func send(source: TerminalView, data: ArraySlice<UInt8>) {
        guard phase == .connected else { return }
        core?.sshWrite(Data(data))
    }

    func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) {
        guard TerminalView.laidOut(cols: newCols) else { return }
        cols = newCols
        rows = newRows
        if live { core?.sshResize(newCols, rows: newRows) }
    }

    func setTerminalTitle(source: TerminalView, title: String) {}
    func hostCurrentDirectoryUpdate(source: TerminalView, directory: String?) {}
    func scrolled(source: TerminalView, position: Double) {}

    func requestOpenLink(source: TerminalView, link: String, params: [String: String]) {
        // Terminal output is untrusted: only plain web links open, in Safari.
        if let url = URL(string: link), let scheme = url.scheme?.lowercased(), scheme == "https" || scheme == "http" {
            UIApplication.shared.open(url)
        }
    }

    func bell(source: TerminalView) {
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
    }

    func clipboardCopy(source: TerminalView, content: Data) {
        if let text = String(data: content, encoding: .utf8) { UIPasteboard.general.string = text }
    }

    func iTermContent(source: TerminalView, content: ArraySlice<UInt8>) {}
    func rangeChanged(source: TerminalView, startY: Int, endY: Int) {}
}

struct DesktopPasswordField: View {
    let prompt: String
    @Binding var password: String

    var body: some View {
        LabeledContent("密码") {
            SecureField(prompt, text: $password)
                .textContentType(.password)
                .multilineTextAlignment(.trailing)
                .accessibilityLabel("密码")
        }
    }
}

/// Asks a server's password on the server's own screen. Not in an alert: those lost what was typed, as
/// any change of the screen under one makes it anew.
struct ServerPasswordPrompt: View {
    let message: String
    let connect: (_ password: String, _ remember: Bool) -> Void
    @State private var password = ""
    @State private var remember = true
    @FocusState private var focused: Bool

    var body: some View {
        VStack(spacing: 24) {
            VStack(spacing: 14) {
                Image(systemName: "key.horizontal.fill")
                    .font(.system(size: 34))
                    .foregroundStyle(.tint)
                    .accessibilityHidden(true)
                Text(message).font(.headline).multilineTextAlignment(.center)
            }
            VStack(spacing: 0) {
                SecureField("密码", text: $password)
                    .textContentType(.password)
                    .focused($focused)
                    .submitLabel(.go)
                    .onSubmit(go)
                    .frame(minHeight: 50)
                Divider()
                Toggle("记住密码", isOn: $remember).frame(minHeight: 50)
            }
            .padding(.horizontal, 16)
            .background(Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 22, style: .continuous))
            Button(action: go) {
                Text("连接").font(.body.weight(.semibold)).frame(maxWidth: .infinity, minHeight: 36)
            }
            .glassProminentButtonStyle()
            .buttonBorderShape(.capsule)
            .disabled(password.isEmpty)
        }
        .frame(maxWidth: 360)
        .padding(.horizontal, 24)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color.black)
        .environment(\.colorScheme, .dark)
        .onAppear { focused = true }
    }

    private func go() {
        guard !password.isEmpty else { return }
        connect(password, remember)
    }
}

private struct SSHTerminalHost: UIViewRepresentable {
    let session: SSHSession
    let hold: Bool

    func makeUIView(context: Context) -> TerminalFrame {
        let tv = TerminalView.anyRemote(delegate: session)
        session.view = tv
        return TerminalFrame(tv)
    }

    func updateUIView(_ frame: TerminalFrame, context: Context) { frame.hold = hold }
}

/// A server's shell, full screen: connecting, the prompts OpenSSH asks for, then the terminal.
struct SSHTerminalScreen: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase
    @EnvironmentObject private var model: AppModel
    @StateObject private var session: SSHSession
    @StateObject private var voice = VoiceInput()
    /// The phone's keyboard is on screen.
    @State private var typing = false
    @State private var showKey = false

    init(host: SSHHost, core: MobilecoreCore?) {
        _session = StateObject(wrappedValue: SSHSession(host: host, core: core))
    }

    private var host: SSHHost { session.host }

    var body: some View {
        NavigationStack {
            SSHTerminalHost(session: session, hold: typing || voice.phase != .idle)
                .background(Color.black)
                .ignoresSafeArea(.container, edges: voice.phase == .idle ? .bottom : [])
                .safeAreaInset(edge: .top, spacing: 0) {
                    if session.phase == .connected, let st = session.stats {
                        SSHStatsStrip(stats: st)
                    }
                }
                .safeAreaInset(edge: .bottom, spacing: 0) {
                    if session.phase == .connected, voice.phase != .idle {
                        VoiceBar(voice: voice, target: .ssh)
                    }
                }
                .overlay { overlay }
                .navigationTitle(host.displayTitle)
                .navigationBarTitleDisplayMode(.inline)
                .toolbarBackground(.visible, for: .navigationBar)
                .toolbarColorScheme(.dark, for: .navigationBar)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button { dismiss() } label: { Image(systemName: "xmark") }
                            .accessibilityLabel("关闭")
                    }
                    if session.phase == .connected {
                        ToolbarItem(placement: .topBarTrailing) {
                            Button { voice.start(model) } label: { Image(systemName: "mic") }
                                .accessibilityLabel("听写")
                        }
                    }
                }
        }
        .background(Color.black)
        .onAppear {
            // After the first layout, so the shell starts at the screen's size.
            DispatchQueue.main.async { session.start() }
        }
        .onDisappear {
            voice.cancel()
            session.close()
        }
        .onChange(of: scenePhase) { _, p in
            if p == .background { voice.cancelRecording() }
            if p == .active { session.wake() }
        }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { _ in
            // The terminal's keyboard only: a change here while a question is asked would
            // make its alert anew.
            if session.live { typing = true }
        }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { _ in typing = false }
        .alert("核对服务器指纹", isPresented: unknownPrompt) {
            Button("取消", role: .cancel) { session.cancelPrompt("没有信任这台服务器，没有连接") }
            Button("信任并连接") {
                if case let .unknownHost(fp, _) = session.phase { session.trust(fp) }
            }
        } message: {
            if case let .unknownHost(fp, message) = session.phase {
                Text("\(message)\n\n\(fp)")
            }
        }
        .alert("服务器指纹变了", isPresented: changedPrompt) {
            Button("取消", role: .cancel) {
                if case let .hostChanged(_, message) = session.phase { session.cancelPrompt(message) }
            }
            Button("忘记旧指纹并重新连接", role: .destructive) { session.forgetKeyAndRetry() }
        } message: {
            if case let .hostChanged(fp, message) = session.phase {
                Text("\(message)\n\n现在的指纹：\n\(fp)")
            }
        }
        .sheet(isPresented: $showKey) {
            NavigationStack {
                Form {
                    Section {
                        SSHPublicKeyView(key: model.sshPublicKey)
                    } footer: {
                        Text("把这一行加到服务器的 ~/.ssh/authorized_keys 里")
                    }
                }
                .navigationTitle("这台手机的公钥")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("完成") { showKey = false }
                    }
                }
            }
            .presentationDetents([.medium, .large])
        }
    }

    @ViewBuilder
    private var overlay: some View {
        switch session.phase {
        case let .needPassword(message):
            ServerPasswordPrompt(message: message) { password, remember in
                session.connect(password: password, remember: remember)
            }
        case .connecting, .unknownHost, .hostChanged:
            ProgressView().controlSize(.large).tint(.white).accessibilityLabel("正在连接")
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Color.black)
        case let .failed(code, message):
            VStack(spacing: 16) {
                Image(systemName: code == "auth" ? "lock.trianglebadge.exclamationmark" : "exclamationmark.triangle")
                    .font(.system(size: 40))
                    .foregroundStyle(.orange)
                Text(code == "auth" ? "登录被拒绝" : "没有连上")
                    .font(.title3.weight(.semibold))
                    .foregroundStyle(.white)
                Text(message)
                    .font(.subheadline)
                    .foregroundStyle(.white.opacity(0.75))
                    .multilineTextAlignment(.center)
                    .textSelection(.enabled)
                Button {
                    session.connect()
                } label: {
                    Label("重试", systemImage: "arrow.clockwise").frame(minWidth: 140, minHeight: 34)
                }
                .glassProminentButtonStyle()
                if host.auth != "password" {
                    Button("查看本机公钥") { showKey = true }
                        .foregroundStyle(.white.opacity(0.85))
                }
            }
            .padding(.horizontal, 32)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Color.black)
            .environment(\.colorScheme, .dark)
        case .reconnecting:
            notice {
                HStack(spacing: 14) {
                    ProgressView().accessibilityLabel("正在重新连接")
                    Button("现在就连") { session.wake() }.font(.body.weight(.semibold))
                    Button("停止") { session.stopReconnecting() }
                }
            }
        case let .closed(message):
            notice {
                VStack(spacing: 6) {
                    HStack(spacing: 12) {
                        Label("连接已断开", systemImage: "bolt.horizontal.circle")
                        Button("重新连接") { session.reconnect() }
                            .font(.body.weight(.semibold))
                    }
                    if !message.isEmpty {
                        Text(message).font(.footnote).foregroundStyle(.secondary).multilineTextAlignment(.center)
                    }
                }
            }
        case .connected:
            EmptyView()
        }
    }

    /// A small panel at the bottom, with the terminal still readable above it.
    private func notice(@ViewBuilder _ content: () -> some View) -> some View {
        VStack {
            Spacer()
            content()
                .padding(.horizontal, 16).padding(.vertical, 10)
                .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 22))
                .padding(.horizontal, 16)
                .padding(.bottom, 40)
        }
        .environment(\.colorScheme, .dark)
    }

    private var unknownPrompt: Binding<Bool> {
        Binding(get: { if case .unknownHost = session.phase { return true } else { return false } }, set: { _ in })
    }

    private var changedPrompt: Binding<Bool> {
        Binding(get: { if case .hostChanged = session.phase { return true } else { return false } }, set: { _ in })
    }
}
