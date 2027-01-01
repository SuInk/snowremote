import Mobilecore
import Network
import SwiftTerm
import SwiftUI
import UIKit
import UniformTypeIdentifiers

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

/// Lives only for this presentation. Passwords never enter the Codable host or navigation history.
final class ServerLaunch: Identifiable {
    let host: SSHHost
    let remember: Bool
    private var password: String

    init(host: SSHHost, password: String = "", remember: Bool = true) {
        self.host = host
        self.password = password
        self.remember = remember
    }

    func takePassword() -> String {
        defer { password = "" }
        return password
    }
}

/// A computer opened over its own screen sharing or SSH (ConnectWay), from whichever view is on top.
struct PickedServer: ViewModifier {
    @EnvironmentObject private var model: AppModel
    let active: Bool

    func body(content: Content) -> some View {
        content
            .sheet(item: Binding(get: { active ? model.serverDraft : nil }, set: { if active { model.serverDraft = $0 } })) { h in
                SSHHostEditor(host: h, connectOnSave: true)
            }
            .fullScreenCover(item: Binding(get: { active ? model.serverShown : nil }, set: { if active { model.serverShown = $0 } })) { launch in
                if launch.host.isDesktop {
                    RemoteDesktopScreen(host: launch.host, core: model.core, launch: launch)
                } else {
                    SSHTerminalScreen(host: launch.host, core: model.core, launch: launch)
                }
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
    let connectOnSave: Bool
    @State private var remember = true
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
    @State private var privateKey = ""
    @State private var passphrase = ""

    init(host: SSHHost, allowSnowRemote: Bool = false, title: String? = nil, connectOnSave: Bool = false) {
        _original = State(initialValue: host)
        self.allowSnowRemote = allowSnowRemote
        self.title = title
        self.connectOnSave = connectOnSave
        let initialKind = (allowSnowRemote && host.id.isEmpty) ? "snowremote" : host.kind
        _name = State(initialValue: host.name)
        _addr = State(initialValue: host.addr)
        _kind = State(initialValue: initialKind)
        _port = State(initialValue: host.port > 0 && host.port != Self.defaultPort(initialKind) ? String(host.port) : "")
        _user = State(initialValue: host.user)
        _auth = State(initialValue: host.id.isEmpty ? "password" : host.auth)
    }

    private var isNew: Bool { original.id.isEmpty }

    private var sameLogin: Bool {
        original.kind == kind && original.addr == addr.trimmingCharacters(in: .whitespaces)
            && original.user == user.trimmingCharacters(in: .whitespaces)
            && original.port == (port.isEmpty ? Self.defaultPort(kind) : Int(port))
    }

    private var passwordHint: String {
        var lines: [String] = []
        if kind == "rdp" { lines.append(say("请使用 Windows 账户密码，不能用 PIN 码。", "Use your Windows account password, not your PIN.")) }
        if hasPassword && !sameLogin { lines.append(say("登录信息已更改，保存后会清除原密码。", "Saving these changes removes the previous password.")) }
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
                    case "vnc": Text(say("远程桌面：支持 macOS「屏幕共享」、Linux VNC 及树莓派。", "Connect to macOS Screen Sharing or a VNC server."))
                    case "rdp": Text(say("远程桌面：支持 Windows 远程桌面（默认端口 3389）。", "Connect to Windows Remote Desktop (default port 3389)."))
                    default: Text(say("无需在目标主机安装 SnowRemote，开启 SSH 服务即可连接。", "Enable SSH on the remote computer to connect."))
                    }
                }
                Section {
                    if kind == "ssh" {
                        Picker(say("认证方式", "Authentication"), selection: $auth) {
                            Text(say("本机密钥", "Local key")).tag("key")
                            Text(say("密码", "Password")).tag("password")
                            Text(say("私钥", "Private key")).tag("private")
                        }
                        .pickerStyle(.menu)
                    }
                    field(say("地址", "Address"), kind == "snowremote" ? "100.101.102.103 或 192.168.1.20" : "192.168.1.20 或 example.com", $addr)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .onChange(of: addr) { old, new in
                            error = nil
                            triedSnowRemote = false
                            if kind == "ssh", new.count > old.count + 3 { takeCommand() } // pasted, not typed
                        }
                    if kind != "snowremote" {
                        field(say("端口", "Port"), String(Self.defaultPort(kind)), $port)
                            .keyboardType(.numberPad)
                        field(say("用户名", "Username"), kind == "vnc" ? say("连接 Mac 必填", "Required for Mac") : say("必填", "Required"), $user)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .textContentType(.username)
                        if kind != "ssh" {
                            passwordFields
                        }
                    }
                    if kind != "ssh" {
                        nameField
                    }
                } footer: {
                    if kind == "snowremote" {
                        if snowRemoteBusy, !model.connection.approvalCode.isEmpty {
                            Text("核对两端连接码 \(model.connection.approvalCode)，在电脑上点「允许」。")
                        } else if snowRemoteBusy {
                            Text("正在连接电脑…")
                        } else if triedSnowRemote, model.connection.phase == .failed {
                            AddressConnectionFailure()
                        } else {
                            Text("连接成功后会自动记住该电脑。")
                        }
                    } else if kind == "ssh" {
                        if !keyFile.isEmpty && auth == "private" && privateKey.isEmpty {
                            Text(say("请导入命令指定的私钥 \(keyFile)。", "Import the specified private key \(keyFile).")).foregroundStyle(.orange)
                        } else if isNew {
                            Text(say("可以直接粘贴整条 ssh 命令", "You can paste an SSH command here."))
                        }
                    } else {
                        Text(passwordHint)
                    }
                }

                if kind == "ssh" {
                    if auth == "key" {
                        Section {
                            SSHPublicKeyView(key: model.sshPublicKey, compact: true)
                        } header: {
                            Text(say("本机公钥", "Local public key"))
                        } footer: {
                            Text(say("将公钥添加到服务器的 ~/.ssh/authorized_keys", "Add this key to ~/.ssh/authorized_keys on the server."))
                        }
                    } else if auth == "private" {
                        ServerPrivateKeyFields(key: $privateKey, passphrase: $passphrase,
                                               existing: original.auth == "private" && sameLogin, error: $error)
                    } else {
                        Section {
                            passwordFields
                        } header: {
                            Text(say("登录密码", "Login password"))
                        } footer: {
                            Text(remember ? say("登录成功后在本机保存密码。", "Saved on this device after sign-in.") : say("本次输入的密码不会保存。", "This password won’t be saved."))
                        }
                    }
                    Section {
                        nameField
                    }
                }

                if let error {
                    Section {
                        Label(error, systemImage: "exclamationmark.triangle.fill")
                            .foregroundStyle(.red)
                    }
                }
            }
            .navigationTitle(title ?? (isNew ? (allowSnowRemote ? say("手动添加", "Add manually") : say("添加电脑", "Add computer")) : say("编辑", "Edit")))
            .onAppear {
                guard !isNew else { return }
                hasPassword = (original.isDesktop && Keychain.contains(original.desktopPasswordKey))
                    || SSHSavedPassword.remembered(in: model.core).contains { $0.id == original.id }
            }
            .onChange(of: auth) { _, _ in
                password = ""
                privateKey = ""
                passphrase = ""
                error = nil
            }
            .onChange(of: kind) { _, _ in
                privateKey = ""
                passphrase = ""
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
                    Button(say("取消", "Cancel")) { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    if snowRemoteBusy {
                        ProgressView()
                    } else {
                        Button(saveTitle) { save() }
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
        if !keyFile.isEmpty { auth = "private" }
    }

    private var nameField: some View {
        field(say("名称", "Name"), say("选填", "Optional"), $name)
    }

    @ViewBuilder private var passwordFields: some View {
        DesktopPasswordField(prompt: hasPassword && sameLogin ? say("留空保留已存密码", "Keep saved password") : say("可在连接时输入", "Enter now or later"),
                             password: $password)
        Toggle(say("记住密码", "Remember password"), isOn: $remember)
    }

    private var saveTitle: String {
        if kind == "snowremote" { return say("连接", "Connect") }
        if !password.isEmpty || !privateKey.isEmpty { return say("保存并连接", "Save & connect") }
        return isNew ? say("添加", "Add") : say("保存", "Save")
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
                error = "端口号须为 1–65535 之间的数字"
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
        if let msg = model.saveServer(h, privateKey: h.auth == "private" ? privateKey : "",
                                       passphrase: h.auth == "private" ? passphrase : "", saved: finishSaving) {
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
        let secret = kept.auth == "password" || kept.isDesktop ? password : ""
        let suppliedKey = kept.auth == "private" && !privateKey.isEmpty
        if remember, !secret.isEmpty, !kept.isDesktop {
            model.core?.setSSHPassword(kept.id, password: secret)
        }
        password = ""
        privateKey = ""
        passphrase = ""
        let targetModel = model
        dismiss()
        if connectOnSave || !secret.isEmpty || suppliedKey {
            let launch = ServerLaunch(host: kept, password: secret, remember: remember)
            // Present as soon as UIKit finishes dismissing the editor sheet & keyboard.
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.18) {
                Self.presentServerWhenReady(launch, model: targetModel)
            }
        }
    }

    @MainActor
    private static func presentServerWhenReady(_ launch: ServerLaunch, model: AppModel, retries: Int = 15) {
        let transitioning = UIApplication.shared.connectedScenes
            .compactMap { $0 as? UIWindowScene }
            .flatMap(\.windows)
            .contains { window in
                var vc = window.rootViewController
                while let presented = vc?.presentedViewController {
                    if presented.isBeingDismissed || presented.isBeingPresented { return true }
                    vc = presented
                }
                return false
            }
        if transitioning, retries > 0 {
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.1) {
                presentServerWhenReady(launch, model: model, retries: retries - 1)
            }
        } else {
            model.serverShown = launch
        }
    }
}

private struct ServerPrivateKeyFields: View {
    @Binding var key: String
    @Binding var passphrase: String
    let existing: Bool
    @Binding var error: String?
    @State private var picking = false

    var body: some View {
        Section {
            HStack {
                Button { accept(UIPasteboard.general.string) } label: {
                    Label(say("粘贴私钥", "Paste key"), systemImage: "doc.on.clipboard")
                }
                Spacer()
                Button { picking = true } label: {
                    Label(say("从文件导入", "Import file"), systemImage: "folder")
                }
            }
            .buttonStyle(.borderless)
            if !key.isEmpty {
                HStack {
                    Label(say("已填写私钥", "Key supplied"), systemImage: "key")
                    Spacer()
                    Button(say("清除", "Clear")) { key = ""; passphrase = ""; error = nil }
                }
            }
            SecureField(say("私钥口令（选填）", "Passphrase (optional)"), text: $passphrase)
                .disabled(key.isEmpty)
        } header: {
            Text(say("私钥", "Private key"))
        } footer: {
            Text(existing && key.isEmpty
                 ? say("留空保留此服务器的私钥。", "Leave empty to keep the saved private key.")
                 : say("支持 OpenSSH 和 PEM。私钥保存在本机钥匙串中，仅用于此服务器。", "OpenSSH or PEM. Saved in this device’s Keychain for this server only."))
        }
        .fileImporter(isPresented: $picking, allowedContentTypes: [.data, .text]) { result in
            guard case let .success(url) = result else { return }
            let open = url.startAccessingSecurityScopedResource()
            defer { if open { url.stopAccessingSecurityScopedResource() } }
            guard let file = try? FileHandle(forReadingFrom: url) else { accept(nil); return }
            defer { try? file.close() }
            let data = try? file.read(upToCount: 65537)
            accept(data.flatMap { String(data: $0, encoding: .utf8) })
        }
    }

    private func accept(_ text: String?) {
        key = ""
        passphrase = ""
        guard let text, text.utf8.count <= 65536, text.trimmingCharacters(in: .whitespacesAndNewlines).hasPrefix("-----BEGIN ") else {
            error = say("请提供完整的 OpenSSH 或 PEM 私钥（最多 64 KB）。", "Choose an OpenSSH or PEM private key up to 64 KB.")
            return
        }
        key = text
        error = nil
    }
}

/// This phone's public key, to select or copy.
struct SSHPublicKeyView: View {
    let key: String
    var compact = false
    @State private var copied = false

    var body: some View {
        if compact && !key.isEmpty {
            let parts = key.split(whereSeparator: { $0.isWhitespace })
            HStack {
                Text(String(parts.first ?? "").replacingOccurrences(of: "ssh-", with: "").uppercased())
                    .font(.subheadline.weight(.medium))
                Spacer()
                copyButton
            }
            Text(parts.prefix(2).joined(separator: " "))
                .font(.system(.footnote, design: .monospaced))
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .truncationMode(.middle)
        } else {
            VStack(alignment: .leading, spacing: 10) {
                Text(key.isEmpty ? say("正在生成公钥…", "Generating public key…") : key)
                    .font(.system(.footnote, design: .monospaced))
                    .foregroundStyle(key.isEmpty ? Color.secondary : Color.primary)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                copyButton
            }
            .padding(.vertical, 4)
        }
    }

    private var copyButton: some View {
        Button {
            UIPasteboard.general.string = key
            copied = true
            Task {
                try? await Task.sleep(for: .seconds(2))
                copied = false
            }
        } label: {
            Label(copied ? say("已复制", "Copied") : (compact ? say("复制公钥", "Copy public key") : say("复制", "Copy")), systemImage: copied ? "checkmark" : "doc.on.doc")
        }
        .buttonStyle(.borderless)
        .disabled(key.isEmpty)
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
    @Published private(set) var host: SSHHost
    private let core: MobilecoreCore?
    weak var view: TerminalView?
    /// Sticky Ctrl modifier for the next key typed.
    @Published var control = false {
        didSet { if view?.controlModifier != control { view?.controlModifier = control } }
    }
    /// Sticky Alt/Meta (ESC-prefix) modifier for the next key typed.
    @Published var alt = false
    /// Whether taps in the terminal report mouse coordinates to TUIs (tmux, htop, vim).
    @Published var mouse = true {
        didSet { view?.allowMouseReporting = mouse }
    }
    /// Remote shell's OSC window title or working directory when reported.
    @Published private(set) var shellTitle = ""
    @Published private(set) var cols = 80
    @Published private(set) var rows = 24
    /// Each OpenSSH gets its own number; output and closings of an older one are ignored.
    private var attempt = 0
    /// What the core said of this attempt's connection before openSSH returned.
    private var early: Phase?
    private var leaving = false
    /// The password just typed, until the fingerprint asked about after it is answered. Never kept.
    private var typed: (password: String, remember: Bool)?

    init(host: SSHHost, core: MobilecoreCore?) {
        self.host = host
        self.core = core
    }

    /// Switches to another saved SSH server in place without dismissing the full-screen terminal.
    func switchHost(_ next: SSHHost) {
        guard next.id != host.id, !next.isDesktop else { return }
        stopStats()
        stats = nil
        shellTitle = ""
        control = false
        alt = false
        typed = nil
        host = next
        view?.feed(text: "\u{1b}c")
        connect()
    }

    func keyboard(_ up: Bool) {
        if up { _ = view?.becomeFirstResponder() } else { _ = view?.resignFirstResponder() }
    }

    func sendKey(_ seq: String) {
        var payload = seq
        if alt, !payload.hasPrefix("\u{1b}") {
            payload = "\u{1b}" + payload
        }
        control = false
        alt = false
        view?.send(txt: payload)
    }

    /// Typed as on the keyboard so sticky Ctrl or Alt modifiers apply.
    func typeText(_ s: String) {
        if alt {
            alt = false
            control = false
            view?.send(txt: "\u{1b}" + s)
            return
        }
        view?.insertText(s)
    }

    func arrow(_ code: String) {
        guard let view else { return }
        if alt {
            alt = false
            control = false
            view.send(txt: "\u{1b}[1;3" + code)
            return
        }
        if control {
            control = false
            view.send(txt: "\u{1b}[1;5" + code)
            return
        }
        let prefix = view.getTerminal().applicationCursor ? "\u{1b}O" : "\u{1b}["
        sendKey(prefix + code)
    }

    func paste() {
        control = false
        alt = false
        view?.paste(nil)
    }

    func runSnippet(_ command: String, execute: Bool = true) {
        guard phase == .connected else { return }
        control = false
        alt = false
        let payload = execute ? command + "\r" : command
        core?.sshWrite(Data(payload.utf8))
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
    func start(launch: ServerLaunch? = nil) {
        if attempt == 0 { connect(password: launch?.takePassword() ?? "", remember: launch?.remember ?? true) }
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
        if alt, data.first != 0x1b {
            var prefixed: [UInt8] = [0x1b]
            prefixed.append(contentsOf: data)
            DispatchQueue.main.async { [weak self] in self?.alt = false }
            core?.sshWrite(Data(prefixed))
            return
        }
        core?.sshWrite(Data(data))
    }

    func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) {
        guard TerminalView.laidOut(cols: newCols) else { return }
        if cols != newCols { cols = newCols }
        if rows != newRows { rows = newRows }
        if live { core?.sshResize(newCols, rows: newRows) }
    }

    func setTerminalTitle(source: TerminalView, title: String) {
        let trimmed = title.trimmingCharacters(in: .whitespacesAndNewlines)
        DispatchQueue.main.async { [weak self] in
            if self?.shellTitle != trimmed { self?.shellTitle = trimmed }
        }
    }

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
        LabeledContent(say("密码", "Password")) {
            SecureField(prompt, text: $password)
                .textContentType(.password)
                .multilineTextAlignment(.trailing)
                .accessibilityLabel(say("密码", "Password"))
        }
    }
}

/// Asks a server's password on the server's own screen. Not in an alert: those lost what was typed, as
/// any change of the screen under one makes it anew.
struct ServerPasswordPrompt: View {
    let message: String
    @Binding var remember: Bool
    let connect: (_ password: String, _ remember: Bool) -> Void
    @State private var password = ""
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
                SecureField(say("密码", "Password"), text: $password)
                    .textContentType(.password)
                    .focused($focused)
                    .submitLabel(.go)
                    .onSubmit(go)
                    .frame(minHeight: 50)
                Divider()
                Toggle(say("记住密码", "Remember password"), isOn: $remember).frame(minHeight: 50)
            }
            .padding(.horizontal, 16)
            .background(Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 22, style: .continuous))
            Button(action: go) {
                Text(say("连接", "Connect")).font(.body.weight(.semibold)).frame(maxWidth: .infinity, minHeight: 36)
            }
            .glassProminentButtonStyle()
            .buttonBorderShape(.capsule)
            .disabled(password.isEmpty)
        }
        .frame(maxWidth: 360)
        .padding(.horizontal, 24)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(TerminalTheme.background)
        .environment(\.colorScheme, .dark)
        .onAppear { focused = true }
    }

    private func go() {
        guard !password.isEmpty else { return }
        connect(password, remember)
    }
}

/// Verifies a server's SSH host key fingerprint directly inside the terminal screen rather than via
/// UIAlertController, which UIKit can silently drop if fullScreenCover or the keyboard is mid-transition
/// on the very first login (leaving an infinite spinner).
struct ServerHostKeyPrompt: View {
    let changed: Bool
    let fingerprint: String
    let message: String
    let confirm: () -> Void
    let cancel: () -> Void
    @State private var copied = false

    var body: some View {
        VStack(spacing: 22) {
            VStack(spacing: 12) {
                Image(systemName: changed ? "exclamationmark.shield.fill" : "checkmark.shield.fill")
                    .font(.system(size: 38))
                    .foregroundStyle(changed ? Color.red : Color.accentColor)
                    .accessibilityHidden(true)
                Text(changed ? say("服务器指纹已变更", "Host Fingerprint Changed") : say("核对服务器指纹", "Verify Server Fingerprint"))
                    .font(.title3.weight(.semibold))
                    .foregroundStyle(.white)
                Text(message)
                    .font(.subheadline)
                    .foregroundStyle(.white.opacity(0.76))
                    .multilineTextAlignment(.center)
            }

            VStack(alignment: .leading, spacing: 8) {
                HStack {
                    Text(changed ? say("当前指纹", "Current fingerprint") : say("SHA-256 指纹", "SHA-256 fingerprint"))
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(.white.opacity(0.58))
                    Spacer()
                    Button {
                        UIPasteboard.general.string = fingerprint
                        copied = true
                        Task {
                            try? await Task.sleep(for: .seconds(1.5))
                            copied = false
                        }
                    } label: {
                        Label(copied ? say("已复制", "Copied") : say("复制", "Copy"), systemImage: copied ? "checkmark" : "doc.on.doc")
                            .font(.caption.weight(.semibold))
                    }
                    .buttonStyle(.plain)
                    .foregroundStyle(Color.accentColor)
                }
                Text(fingerprint)
                    .font(.system(.footnote, design: .monospaced))
                    .foregroundStyle(.white.opacity(0.95))
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(14)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Color.white.opacity(0.08), in: RoundedRectangle(cornerRadius: 16, style: .continuous))

            VStack(spacing: 10) {
                Button(action: confirm) {
                    Text(changed ? say("移除旧指纹并重连", "Forget Old Key & Reconnect") : say("信任并连接", "Trust & Connect"))
                        .font(.body.weight(.semibold))
                        .frame(maxWidth: .infinity, minHeight: 38)
                }
                .glassProminentButtonStyle()
                .tint(changed ? .red : .accentColor)
                .buttonBorderShape(.capsule)

                Button(action: cancel) {
                    Text(say("取消", "Cancel"))
                        .font(.subheadline.weight(.medium))
                        .foregroundStyle(.white.opacity(0.75))
                        .frame(maxWidth: .infinity, minHeight: 34)
                }
                .buttonStyle(.plain)
            }
        }
        .frame(maxWidth: 360)
        .padding(.horizontal, 24)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(TerminalTheme.background)
        .environment(\.colorScheme, .dark)
    }
}

private struct SSHTerminalHost: UIViewRepresentable {
    let session: SSHSession
    let font: TerminalFont
    let hold: Bool
    let back: () -> Void

    func makeCoordinator() -> Coordinator { Coordinator(session: session, back: back) }

    func makeUIView(context: Context) -> TerminalFrame {
        let c = context.coordinator
        let tv = TerminalView.anyRemote(delegate: session)
        tv.inputAccessoryView = nil // SnowRemote renders its own unified key bar & bottom dock
        tv.allowMouseReporting = session.mouse
        if tv.font.pointSize != CGFloat(font.rawValue) { tv.font = font.font }
        session.view = tv
        c.watchControl(on: tv)
        let edge = UIScreenEdgePanGestureRecognizer(target: c, action: #selector(Coordinator.swipedBack))
        edge.edges = .left
        tv.addGestureRecognizer(edge)
        tv.panGestureRecognizer.require(toFail: edge)
        return TerminalFrame(tv)
    }

    func updateUIView(_ frame: TerminalFrame, context: Context) {
        frame.hold = hold
        if frame.terminal.font.pointSize != CGFloat(font.rawValue) {
            frame.terminal.font = font.font
        }
    }

    final class Coordinator: NSObject {
        private weak var session: SSHSession?
        private let back: () -> Void
        private var watching: NSObjectProtocol?

        init(session: SSHSession, back: @escaping () -> Void) {
            self.session = session
            self.back = back
        }

        deinit { if let watching { NotificationCenter.default.removeObserver(watching) } }

        func watchControl(on tv: TerminalView) {
            watching = NotificationCenter.default.addObserver(forName: .terminalViewControlModifierReset, object: tv, queue: .main) { [weak session] _ in
                if session?.control == true { session?.control = false }
            }
        }

        @objc func swipedBack(_ g: UIScreenEdgePanGestureRecognizer) {
            if g.state == .ended, g.translation(in: g.view).x > 60 { back() }
        }
    }
}

private enum SSHBottomPanel: Equatable {
    case more
    case quick
    case stats
    case servers
}

/// A server's shell, full screen: compact dark top bar, optional live stats strip, full-bleed terminal,
/// SnowRemote capsule bottom dock when browsing, and a unified SSH key bar above the keyboard when typing.
struct SSHTerminalScreen: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase
    @EnvironmentObject private var model: AppModel
    @StateObject private var session: SSHSession
    @StateObject private var voice = VoiceInput()
    @AppStorage(TerminalFont.key) private var fontSize = TerminalFont.medium.rawValue
    @AppStorage("sshShowStatsStrip") private var showStatsStrip = true
    @AppStorage(SSHSnippets.key) private var snippetsRaw = ""

    /// The phone's keyboard is on screen.
    @State private var typing = false
    @State private var showKey = false
    @State private var installingKey = false
    @State private var installKeyResult: AppModel.SSHInstallKeyResult?
    @State private var panel: SSHBottomPanel?
    @State private var addingSnippet = false
    @State private var snippetTitle = ""
    @State private var snippetCommand = ""
    @State private var copiedAddr = false

    private let launch: ServerLaunch?
    @State private var remember: Bool

    init(host: SSHHost, core: MobilecoreCore?, launch: ServerLaunch? = nil) {
        self.launch = launch
        _remember = State(initialValue: launch?.remember ?? true)
        _session = StateObject(wrappedValue: SSHSession(host: host, core: core))
    }

    private var host: SSHHost { session.host }
    private var sshServers: [SSHHost] { model.sshHosts.filter { !$0.isDesktop } }
    private var snippets: [SSHSnippet] { SSHSnippets.decode(snippetsRaw) }

    private func tick() { UIImpactFeedbackGenerator(style: .light).impactOccurred() }

    private func leave() {
        session.keyboard(false)
        dismiss()
    }

    private func togglePanel(_ target: SSHBottomPanel) {
        tick()
        withAnimation(Bounce.panel) {
            panel = (panel == target) ? nil : target
        }
    }

    var body: some View {
        VStack(spacing: 0) {
            topBar
            Rectangle().fill(Color.white.opacity(0.08)).frame(height: 0.5)
            if showStatsStrip, session.phase == .connected, let st = session.stats, st.hasLiveMetrics {
                SSHStatsStrip(stats: st) {
                    if typing { session.keyboard(false) }
                    togglePanel(.stats)
                }
            }
            ZStack(alignment: .bottom) {
                SSHTerminalHost(
                    session: session,
                    font: TerminalFont.from(fontSize),
                    hold: typing || voice.phase != .idle || panel != nil,
                    back: leave
                )
                .padding(.horizontal, 8)
                .padding(.top, 2)
                .background(TerminalTheme.background)

                if panel != nil {
                    Color.black.opacity(0.28)
                        .contentShape(Rectangle())
                        .onTapGesture { withAnimation(.easeOut(duration: 0.15)) { panel = nil } }
                        .accessibilityHidden(true)
                        .transition(.opacity)
                }

                if let activePanel = panel {
                    floatingPanel(activePanel)
                        .padding(.horizontal, 8)
                        .padding(.bottom, 8)
                        .transition(.panel)
                }

                overlay
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)

            bottomBar
        }
        .background(TerminalTheme.background.ignoresSafeArea())
        .environment(\.colorScheme, .dark)
        .preferredColorScheme(.dark)
        .onAppear {
            // After the first layout, so the shell starts at the screen's size.
            DispatchQueue.main.async { session.start(launch: launch) }
        }
        .onDisappear {
            voice.cancel()
            session.close()
        }
        .onChange(of: typing) { _, up in
            if up, panel != nil { panel = nil }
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
        .alert(say("添加快捷命令", "New Quick Command"), isPresented: $addingSnippet) {
            TextField(say("名称（选填）", "Label (optional)"), text: $snippetTitle)
            TextField(say("命令，如 docker compose ps", "Command, e.g. docker compose ps"), text: $snippetCommand)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
            Button(say("取消", "Cancel"), role: .cancel) {
                snippetTitle = ""
                snippetCommand = ""
            }
            Button(say("保存", "Save")) {
                snippetsRaw = SSHSnippets.add(title: snippetTitle, command: snippetCommand, in: snippetsRaw)
                snippetTitle = ""
                snippetCommand = ""
            }
            .disabled(snippetCommand.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
        }
        .sheet(isPresented: $showKey, onDismiss: {
            installingKey = false
            installKeyResult = nil
        }) {
            NavigationStack {
                Form {
                    Section {
                        SSHPublicKeyView(key: model.sshPublicKey)
                    } footer: {
                        Text(say(
                            "将以上公钥添加到服务器的 ~/.ssh/authorized_keys（OpenWrt 为 /etc/dropbear/authorized_keys）。",
                            "Add this public key to ~/.ssh/authorized_keys on your server (/etc/dropbear/authorized_keys on OpenWrt)."
                        ))
                    }
                    if session.phase == .connected {
                        Section {
                            Button {
                                guard !installingKey else { return }
                                installingKey = true
                                installKeyResult = nil
                                Task {
                                    let res = await model.installSSHPublicKey()
                                    await MainActor.run {
                                        installingKey = false
                                        installKeyResult = res
                                    }
                                }
                            } label: {
                                HStack(spacing: 8) {
                                    if installingKey {
                                        ProgressView()
                                    } else {
                                        Image(systemName: installKeyResult?.ok == true ? "checkmark.circle.fill" : "plus.circle.fill")
                                            .foregroundStyle(installKeyResult?.ok == true ? Color.green : Color.accentColor)
                                    }
                                    Text(installingKey
                                         ? say("正在添加到服务器…", "Adding to server…")
                                         : say("自动添加到当前服务器", "Auto-add to This Server"))
                                }
                            }
                            .disabled(installingKey || model.sshPublicKey.isEmpty)
                        } footer: {
                            if let res = installKeyResult {
                                if res.ok {
                                    let path = res.path ?? "~/.ssh/authorized_keys"
                                    Text(res.alreadyExists == true
                                         ? say("服务器上已存在本机公钥（\(path)）", "Public key is already installed on the server (\(path)).")
                                         : say("已添加到 \(path)，下次可改用密钥免密登录。", "Added to \(path). You can sign in with this key next time."))
                                        .foregroundStyle(.green)
                                } else {
                                    Text(res.message ?? say("添加失败", "Failed to add public key"))
                                        .foregroundStyle(.red)
                                }
                            }
                        }
                    }
                }
                .navigationTitle(say("本机公钥", "Device Public Key"))
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) {
                        Button(say("完成", "Done")) { showKey = false }
                    }
                }
            }
            .presentationDetents([.medium, .large])
        }
    }

    // MARK: - Top Bar

    private var statusDotColor: SwiftUI.Color {
        switch session.phase {
        case .connected: return Color(red: 0.19, green: 0.82, blue: 0.35)
        case .connecting, .reconnecting, .needPassword, .unknownHost, .hostChanged: return .orange
        case .failed, .closed: return .red.opacity(0.85)
        }
    }

    private var subtitleText: String {
        switch session.phase {
        case .connecting: return say("正在连接…", "Connecting…")
        case .reconnecting(let n): return say("正在重连（第 \(max(1, n)) 次）…", "Reconnecting (#\(max(1, n)))…")
        case .closed: return say("连接已断开", "Disconnected")
        case .failed: return say("连接失败", "Connection failed")
        case .needPassword: return say("等待输入密码", "Password required")
        case .unknownHost, .hostChanged: return say("等待核对指纹", "Verify fingerprint")
        case .connected:
            if !session.shellTitle.isEmpty { return session.shellTitle }
            return host.target.isEmpty ? host.summaryText : host.target
        }
    }

    private var topBar: some View {
        HStack(spacing: 6) {
            Button {
                tick()
                leave()
            } label: {
                Image(systemName: "chevron.left")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(.white.opacity(0.88))
                    .frame(width: 36, height: 36)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(say("返回", "Back"))

            serverHeaderButton

            Spacer(minLength: 4)

            if session.phase == .connected, let st = session.stats, st.hasLiveMetrics, (!showStatsStrip || typing) {
                Button {
                    tick()
                    if typing {
                        showStatsStrip.toggle()
                    } else {
                        togglePanel(.stats)
                    }
                } label: {
                    HStack(spacing: 4) {
                        Circle()
                            .fill(SSHStats.meterColor(st.cpuFraction ?? 0))
                            .frame(width: 5, height: 5)
                        Text(st.cpuFraction.map { String(format: "%.0f%%", $0 * 100) } ?? "—")
                            .font(.system(size: 11, weight: .semibold).monospacedDigit())
                    }
                    .foregroundStyle(.white.opacity(0.85))
                    .padding(.horizontal, 8)
                    .frame(height: 26)
                    .background(Color.white.opacity(0.09), in: Capsule())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(say("服务器状态", "Server Status"))
            }

            topMoreMenu
        }
        .padding(.horizontal, 6)
        .frame(height: 44)
        .background(TerminalTheme.background)
    }

    @ViewBuilder
    private var serverHeaderButton: some View {
        let label = HStack(spacing: 7) {
            Circle()
                .fill(statusDotColor)
                .frame(width: 7, height: 7)
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: 4) {
                    Text(host.displayTitle)
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(.white)
                        .lineLimit(1)
                    if sshServers.count > 1 {
                        Image(systemName: "chevron.down")
                            .font(.system(size: 10, weight: .bold))
                            .foregroundStyle(.white.opacity(0.5))
                    }
                }
                Text(subtitleText)
                    .font(.system(size: 11))
                    .foregroundStyle(.white.opacity(0.56))
                    .lineLimit(1)
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 4)
        .background(Color.white.opacity(sshServers.count > 1 ? 0.06 : 0), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
        .contentShape(Rectangle())

        if sshServers.count > 1 {
            if typing {
                Menu {
                    ForEach(sshServers) { s in
                        Button {
                            session.switchHost(s)
                        } label: {
                            if s.id == host.id {
                                Label(s.displayTitle, systemImage: "checkmark")
                            } else {
                                Text("\(s.displayTitle) (\(s.summaryText))")
                            }
                        }
                    }
                } label: {
                    label
                }
                .accessibilityLabel(say("切换服务器", "Switch server"))
            } else {
                Button {
                    togglePanel(.servers)
                } label: {
                    label
                }
                .buttonStyle(.plain)
                .accessibilityLabel(say("切换服务器", "Switch server"))
            }
        } else {
            label
        }
    }

    private var topMoreMenu: some View {
        Menu {
            Button { session.paste() } label: {
                Label(say("粘贴", "Paste"), systemImage: "doc.on.clipboard")
            }
            .disabled(session.phase != .connected)

            Button { session.sendKey("\u{0c}") } label: {
                Label(say("清屏 (^L)", "Clear (^L)"), systemImage: "sparkles")
            }
            .disabled(session.phase != .connected)

            Toggle(isOn: $session.mouse) {
                Label(say("触摸点击", "Touch mouse"), systemImage: "hand.draw")
            }

            Toggle(isOn: $showStatsStrip) {
                Label(say("顶部状态条", "Top status strip"), systemImage: "chart.bar")
            }

            Menu {
                if session.cols > 0 {
                    Text(say("当前每行 \(session.cols) 列", "\(session.cols) columns"))
                }
                ForEach(TerminalFont.allCases) { f in
                    Button { fontSize = f.rawValue } label: {
                        if TerminalFont.from(fontSize) == f {
                            Label(f.title, systemImage: "checkmark")
                        } else {
                            Text(f.title)
                        }
                    }
                }
            } label: {
                Label(say("字号", "Font size"), systemImage: "textformat.size")
            }

            Divider()

            Button {
                UIPasteboard.general.string = host.target.isEmpty ? host.addr : host.target
            } label: {
                Label(say("复制服务器地址", "Copy host address"), systemImage: "link")
            }

            Button { showKey = true } label: {
                Label(say("查看本机公钥", "Device public key"), systemImage: "key.horizontal")
            }

            Button { session.reconnect() } label: {
                Label(say("重新连接", "Reconnect"), systemImage: "arrow.clockwise")
            }

            Divider()

            Button(role: .destructive) { leave() } label: {
                Label(say("断开并退出", "Disconnect"), systemImage: "xmark.circle")
            }
        } label: {
            Image(systemName: "ellipsis")
                .font(.system(size: 16, weight: .semibold))
                .foregroundStyle(.white.opacity(0.85))
                .frame(width: 34, height: 36)
                .contentShape(Rectangle())
        }
        .accessibilityLabel(say("SSH 选项", "SSH options"))
    }

    // MARK: - Bottom Bar (Capsule Dock when browsing, Key Bar when typing)

    @ViewBuilder
    private var bottomBar: some View {
        if session.phase == .connected, voice.phase != .idle {
            VoiceBar(voice: voice, target: .ssh)
        } else if session.live {
            if typing {
                sshKeyRow
            } else {
                sshCapsuleDock
            }
        }
    }

    /// SnowRemote's signature capsule bottom bar (matching StreamView & RemoteDesktopScreen).
    private var sshCapsuleDock: some View {
        HStack(spacing: 0) {
            dockButton(symbol: "chevron.left", title: say("返回", "Back")) {
                leave()
            }
            dockButton(symbol: "square.grid.2x2", title: say("更多", "More"), on: panel == .more) {
                togglePanel(.more)
            }
            dockButton(symbol: "terminal", title: say("快捷", "Quick"), on: panel == .quick) {
                togglePanel(.quick)
            }
            dockButton(symbol: "chart.bar", title: say("状态", "Stats"), on: panel == .stats) {
                togglePanel(.stats)
            }
            dockButton(symbol: "mic", title: say("听写", "Dictate")) {
                panel = nil
                voice.start(model)
            }
            dockButton(symbol: "keyboard", title: say("键盘", "Keyboard")) {
                panel = nil
                session.keyboard(true)
            }
        }
        .foregroundStyle(.white)
        .padding(.horizontal, 6)
        .frame(height: streamRowHeight)
        .environment(\.inGlassBar, true)
        .barGlass(Capsule())
        .padding(.horizontal, 8)
        .padding(.vertical, 6)
    }

    private func dockButton(symbol: String, title: String, on: Bool = false, action: @escaping () -> Void) -> some View {
        Button {
            tick()
            action()
        } label: {
            VStack(spacing: -3) {
                BarIcon(symbol: symbol, on: on)
                Text(title)
                    .font(.system(size: 9.5, weight: .medium))
                    .foregroundStyle(on ? Color.accentColor : Color.white.opacity(0.75))
                    .lineLimit(1)
                    .fixedSize()
            }
            .frame(maxWidth: .infinity)
            .contentShape(Rectangle())
        }
        .glassButtonStyle()
        .accessibilityLabel(title)
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    /// Unified SSH special-key bar shown flush above the keyboard while typing.
    private var sshKeyRow: some View {
        VStack(spacing: 0) {
            Rectangle().fill(Color.white.opacity(0.08)).frame(height: 0.5)
            HStack(spacing: 0) {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 5) {
                        keyCap("Esc") { session.sendKey("\u{1b}") }
                        keyCap("Tab") { session.sendKey("\t") }
                        keyCap("Ctrl", on: session.control) { session.control.toggle() }
                        keyCap("Alt", on: session.alt) { session.alt.toggle() }
                        arrowCap("arrow.left", say("左", "Left"), "D")
                        arrowCap("arrow.up", say("上", "Up"), "A")
                        arrowCap("arrow.down", say("下", "Down"), "B")
                        arrowCap("arrow.right", say("右", "Right"), "C")
                        keyCap("↩\u{FE0E}", says: say("回车", "Enter")) { session.sendKey("\r") }
                        keyCap("^C", says: "Control C") { session.sendKey("\u{03}") }
                        keyCap("^D", says: "Control D") { session.sendKey("\u{04}") }
                        ForEach(["|", "/", "-", "~", ":", "_", "$"], id: \.self) { c in
                            keyCap(c) { session.typeText(c) }
                        }
                        keyCap("Home") { session.sendKey("\u{1b}[H") }
                        keyCap("End") { session.sendKey("\u{1b}[F") }
                        keyCap("PgUp") { session.sendKey("\u{1b}[5~") }
                        keyCap("PgDn") { session.sendKey("\u{1b}[6~") }
                        ForEach(Array(TerminalRemote.functionKeys.enumerated()), id: \.offset) { i, seq in
                            keyCap("F\(i + 1)") { session.sendKey(seq) }
                        }
                    }
                    .padding(.horizontal, 8)
                }

                Rectangle().fill(Color.white.opacity(0.08)).frame(width: 0.5, height: 22)

                Menu {
                    Button { session.paste() } label: {
                        Label(say("粘贴剪贴板", "Paste"), systemImage: "doc.on.clipboard")
                    }
                    if !snippets.isEmpty {
                        Section(say("快捷命令", "Quick Commands")) {
                            ForEach(snippets) { item in
                                Button { session.runSnippet(item.command, execute: true) } label: {
                                    Text(item.title)
                                }
                            }
                        }
                    }
                    Divider()
                    Button { addingSnippet = true } label: {
                        Label(say("添加快捷命令…", "New quick command…"), systemImage: "plus")
                    }
                } label: {
                    Image(systemName: "bolt.fill")
                        .font(.system(size: 14, weight: .medium))
                        .foregroundStyle(.white.opacity(0.88))
                        .frame(width: 38, height: 42)
                        .contentShape(Rectangle())
                }
                .accessibilityLabel(say("快捷命令与粘贴", "Quick commands & paste"))

                pinnedKey("mic.fill", say("听写", "Dictate")) {
                    voice.start(model)
                }
                pinnedKey("keyboard.chevron.compact.down", say("收起键盘", "Hide keyboard")) {
                    session.keyboard(false)
                }
            }
            .frame(height: 42)
            .background(TerminalTheme.chrome)
        }
    }

    private func keyCap(_ label: String, on: Bool = false, says: String? = nil, action: @escaping () -> Void) -> some View {
        Button {
            tick()
            action()
        } label: {
            Text(label)
                .font(.system(size: 13, weight: .medium, design: .rounded))
                .foregroundStyle(.white.opacity(0.92))
                .padding(.horizontal, 6)
                .frame(minWidth: 34)
                .frame(height: 30)
                .background(
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .fill(on ? Color.accentColor : Color.white.opacity(0.09))
                )
                .overlay(
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .strokeBorder(Color.white.opacity(on ? 0 : 0.08), lineWidth: 0.5)
                )
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(says ?? label)
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    private func arrowCap(_ symbol: String, _ name: String, _ code: String) -> some View {
        Button { session.arrow(code) } label: {
            Image(systemName: symbol)
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(.white.opacity(0.92))
                .frame(width: 34, height: 30)
                .background(
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .fill(Color.white.opacity(0.09))
                )
                .overlay(
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .strokeBorder(Color.white.opacity(0.08), lineWidth: 0.5)
                )
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .buttonRepeatBehavior(.enabled)
        .accessibilityLabel(name)
    }

    private func pinnedKey(_ symbol: String, _ name: String, action: @escaping () -> Void) -> some View {
        Button {
            tick()
            action()
        } label: {
            Image(systemName: symbol)
                .font(.system(size: 15, weight: .medium))
                .foregroundStyle(.white.opacity(0.88))
                .frame(width: 38, height: 42)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(name)
    }

    // MARK: - Floating Panels Above the Capsule Dock

    @ViewBuilder
    private func floatingPanel(_ what: SSHBottomPanel) -> some View {
        Group {
            switch what {
            case .more: morePanel
            case .quick: quickPanel
            case .stats:
                SSHStatsPanel(stats: session.stats, showTopStrip: $showStatsStrip) {
                    withAnimation(.easeOut(duration: 0.15)) { panel = nil }
                }
            case .servers: serversPanel
            }
        }
        .foregroundStyle(.white)
        .padding(14)
        .frame(maxWidth: 560)
        .barGlass(RoundedRectangle(cornerRadius: 24, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 24, style: .continuous)
                .strokeBorder(Color.white.opacity(0.12), lineWidth: 0.5)
        )
    }

    private var morePanel: some View {
        let columns = Array(repeating: GridItem(.flexible(), spacing: 8), count: 4)
        return VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text(say("终端工具", "Terminal Tools")).font(.headline)
                Spacer()
                PanelCloseButton { withAnimation(.easeOut(duration: 0.15)) { panel = nil } }
            }

            LazyVGrid(columns: columns, spacing: 8) {
                panelTile("doc.on.clipboard", say("粘贴", "Paste")) {
                    panel = nil
                    session.paste()
                }
                if sshServers.count > 1 {
                    panelTile("server.rack", say("切换主机", "Servers")) {
                        withAnimation(Bounce.panel) { panel = .servers }
                    }
                }
                panelTile("sparkles", say("清屏", "Clear")) {
                    panel = nil
                    session.sendKey("\u{0c}")
                }
                panelTile("arrow.clockwise", say("重连", "Reconnect")) {
                    panel = nil
                    session.reconnect()
                }
                panelTile("hand.draw", say("触摸点击", "Touch mouse"), on: session.mouse) {
                    session.mouse.toggle()
                }
                panelTile("chart.bar", say("状态条", "Top strip"), on: showStatsStrip) {
                    showStatsStrip.toggle()
                }
                panelTile("key.horizontal", say("本机公钥", "Public key")) {
                    panel = nil
                    showKey = true
                }
                panelTile(copiedAddr ? "checkmark" : "link", copiedAddr ? say("已复制", "Copied") : say("复制地址", "Copy host"), on: copiedAddr) {
                    UIPasteboard.general.string = host.target.isEmpty ? host.addr : host.target
                    copiedAddr = true
                    Task {
                        try? await Task.sleep(for: .seconds(1.5))
                        copiedAddr = false
                    }
                }
            }

            VStack(alignment: .leading, spacing: 6) {
                HStack {
                    Text(say("字号", "Font size"))
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(.white.opacity(0.65))
                    Spacer()
                    if session.cols > 0 {
                        Text(say("每行 \(session.cols) 列 × \(session.rows) 行", "\(session.cols) × \(session.rows)"))
                            .font(.caption2.monospacedDigit())
                            .foregroundStyle(.white.opacity(0.55))
                    }
                }
                HStack(spacing: 8) {
                    ForEach(TerminalFont.allCases) { f in
                        let selected = TerminalFont.from(fontSize) == f
                        Button {
                            tick()
                            fontSize = f.rawValue
                        } label: {
                            Text("\(f.rawValue)pt")
                                .font(.footnote.weight(selected ? .semibold : .medium).monospacedDigit())
                                .frame(maxWidth: .infinity)
                                .frame(height: 34)
                                .background(
                                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                                        .fill(selected ? Color.accentColor : Color.white.opacity(0.1))
                                )
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
        }
    }

    private var quickPanel: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text(say("快捷按键与命令", "Quick Keys & Snippets")).font(.headline)
                Spacer()
                Button {
                    addingSnippet = true
                } label: {
                    Label(say("新建", "Add"), systemImage: "plus")
                        .font(.caption.weight(.semibold))
                        .padding(.horizontal, 10)
                        .padding(.vertical, 6)
                        .background(Color.white.opacity(0.12), in: Capsule())
                }
                .buttonStyle(.plain)
                PanelCloseButton { withAnimation(.easeOut(duration: 0.15)) { panel = nil } }
            }

            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    quickChip("Esc") { session.sendKey("\u{1b}") }
                    quickChip("Tab") { session.sendKey("\t") }
                    quickChip("^C") { session.sendKey("\u{03}") }
                    quickChip("^D") { session.sendKey("\u{04}") }
                    quickChip("^Z") { session.sendKey("\u{1a}") }
                    quickChip("^R") { session.sendKey("\u{12}") }
                    quickChip("tmux ^B") { session.sendKey("\u{02}") }
                    quickChip("↑") { session.arrow("A") }
                    quickChip("↓") { session.arrow("B") }
                    quickChip("PgUp") { session.sendKey("\u{1b}[5~") }
                    quickChip("PgDn") { session.sendKey("\u{1b}[6~") }
                }
            }

            ScrollView {
                VStack(spacing: 6) {
                    ForEach(snippets) { item in
                        HStack(spacing: 8) {
                            Button {
                                tick()
                                panel = nil
                                session.runSnippet(item.command, execute: true)
                            } label: {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(item.title)
                                        .font(.subheadline.weight(.semibold))
                                        .foregroundStyle(.white)
                                        .lineLimit(1)
                                    Text(item.command)
                                        .font(.system(.caption2, design: .monospaced))
                                        .foregroundStyle(.white.opacity(0.58))
                                        .lineLimit(1)
                                }
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)

                            Button {
                                tick()
                                panel = nil
                                session.runSnippet(item.command, execute: false)
                                session.keyboard(true)
                            } label: {
                                Text(say("填入", "Insert"))
                                    .font(.caption2.weight(.semibold))
                                    .padding(.horizontal, 8)
                                    .padding(.vertical, 5)
                                    .background(Color.white.opacity(0.12), in: Capsule())
                            }
                            .buttonStyle(.plain)

                            Button {
                                tick()
                                snippetsRaw = SSHSnippets.remove(id: item.id, in: snippetsRaw)
                            } label: {
                                Image(systemName: "trash")
                                    .font(.caption)
                                    .foregroundStyle(.white.opacity(0.45))
                                    .frame(width: 28, height: 28)
                            }
                            .buttonStyle(.plain)
                            .accessibilityLabel(say("删除 \(item.title)", "Delete \(item.title)"))
                        }
                        .padding(.horizontal, 12)
                        .padding(.vertical, 8)
                        .background(Color.white.opacity(0.07), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                    }
                }
            }
            .frame(maxHeight: 220)
        }
    }

    private var serversPanel: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text(say("切换 SSH 服务器", "Switch SSH Server")).font(.headline)
                Spacer()
                PanelCloseButton { withAnimation(.easeOut(duration: 0.15)) { panel = nil } }
            }
            ScrollView {
                VStack(spacing: 6) {
                    ForEach(sshServers) { s in
                        let current = s.id == host.id
                        Button {
                            tick()
                            panel = nil
                            session.switchHost(s)
                        } label: {
                            HStack(spacing: 12) {
                                Image(systemName: "terminal")
                                    .font(.system(size: 16, weight: .semibold))
                                    .foregroundStyle(current ? Color.accentColor : .white.opacity(0.8))
                                    .frame(width: 28)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(s.displayTitle)
                                        .font(.subheadline.weight(.semibold))
                                        .lineLimit(1)
                                    Text(s.target.isEmpty ? s.summaryText : s.target)
                                        .font(.caption)
                                        .foregroundStyle(.white.opacity(0.58))
                                        .lineLimit(1)
                                }
                                Spacer(minLength: 4)
                                if current {
                                    Image(systemName: "checkmark.circle.fill")
                                        .foregroundStyle(Color.accentColor)
                                }
                            }
                            .padding(.horizontal, 12)
                            .padding(.vertical, 10)
                            .background(Color.white.opacity(current ? 0.16 : 0.07), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
            .frame(maxHeight: 240)
        }
    }

    private func panelTile(_ symbol: String, _ title: String, on: Bool = false, action: @escaping () -> Void) -> some View {
        Button {
            tick()
            action()
        } label: {
            PanelTile(symbol: symbol, name: title, on: on)
                .background(
                    RoundedRectangle(cornerRadius: 16, style: .continuous)
                        .fill(on ? Color.accentColor : Color.white.opacity(0.09))
                )
        }
        .buttonStyle(.bouncy)
    }

    private func quickChip(_ title: String, action: @escaping () -> Void) -> some View {
        Button {
            tick()
            action()
        } label: {
            Text(title)
                .font(.system(size: 13, weight: .semibold, design: .rounded))
                .padding(.horizontal, 11)
                .frame(height: 32)
                .background(Color.white.opacity(0.11), in: Capsule())
        }
        .buttonStyle(.plain)
    }

    // MARK: - Connection State Overlays

    @ViewBuilder
    private var overlay: some View {
        switch session.phase {
        case let .needPassword(message):
            ServerPasswordPrompt(message: message, remember: $remember) { password, remember in
                session.connect(password: password, remember: remember)
            }
        case let .unknownHost(fp, message):
            ServerHostKeyPrompt(changed: false, fingerprint: fp, message: message) {
                session.trust(fp)
            } cancel: {
                session.cancelPrompt(say("未信任该服务器，已取消连接", "Connection cancelled: host fingerprint not trusted"))
            }
        case let .hostChanged(fp, message):
            ServerHostKeyPrompt(changed: true, fingerprint: fp, message: message) {
                session.forgetKeyAndRetry()
            } cancel: {
                session.cancelPrompt(message)
            }
        case .connecting:
            ProgressView().controlSize(.large).tint(.white).accessibilityLabel(say("正在连接", "Connecting"))
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(TerminalTheme.background)
        case let .failed(code, message):
            VStack(spacing: 16) {
                Image(systemName: code == "auth" ? "lock.trianglebadge.exclamationmark" : "exclamationmark.triangle")
                    .font(.system(size: 40))
                    .foregroundStyle(.orange)
                Text(code == "auth" ? say("认证失败", "Authentication Failed") : say("连接失败", "Connection Failed"))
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
                    Label(say("重试", "Retry"), systemImage: "arrow.clockwise").frame(minWidth: 140, minHeight: 34)
                }
                .glassProminentButtonStyle()
                if host.auth == "key" {
                    Button(say("查看本机公钥", "View Device Public Key")) { showKey = true }
                        .foregroundStyle(.white.opacity(0.85))
                }
            }
            .padding(.horizontal, 32)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(TerminalTheme.background)
            .environment(\.colorScheme, .dark)
        case .reconnecting:
            notice {
                HStack(spacing: 14) {
                    ProgressView().accessibilityLabel(say("正在重新连接", "Reconnecting"))
                    Button(say("立即重连", "Reconnect Now")) { session.wake() }.font(.body.weight(.semibold))
                    Button(say("停止", "Stop")) { session.stopReconnecting() }
                }
            }
        case let .closed(message):
            notice {
                VStack(spacing: 6) {
                    HStack(spacing: 12) {
                        Label(say("连接已断开", "Disconnected"), systemImage: "bolt.horizontal.circle")
                        Button(say("重新连接", "Reconnect")) { session.reconnect() }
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
                .padding(.bottom, 16)
        }
        .environment(\.colorScheme, .dark)
    }
}
