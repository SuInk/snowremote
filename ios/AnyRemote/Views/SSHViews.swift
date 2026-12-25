import Mobilecore
import SwiftTerm
import SwiftUI
import UIKit

// SSH servers: machines that don't run AnyRemote, reached with this phone's keys or a password
// (asked each time unless remembered; 设置 › 服务器密码和密钥). One SSH terminal is open at a time (mobilecore/ssh.go).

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

/// One server, and what its menu opens. The row presents them itself: on the section, 编辑 closed again at once.
private struct ServerRow: View {
    @EnvironmentObject private var model: AppModel
    let host: SSHHost
    let dots: Bool
    @State private var editing = false
    @State private var deleting = false
    @State private var opened = false

    private var menu: some View {
        ServerMenu(host: host, open: { opened = true }, edit: { editing = true }, delete: { deleting = true })
    }

    var body: some View {
        HStack(spacing: 0) {
            Button { opened = true } label: { SSHHostRow(host: host).contentShape(Rectangle()) }
                .buttonStyle(.plain)
            if dots { HeaderDots(name: host.displayTitle) { menu } }
        }
        .swipeActions {
            Button("删除", role: .destructive) { deleting = true }
            Button("编辑") { editing = true }.tint(.gray)
        }
        .contextMenu { menu }
        .sheet(isPresented: $editing) { SSHHostEditor(host: host) }
        .fullScreenCover(isPresented: $opened) {
            if host.isDesktop {
                RemoteDesktopScreen(host: host, core: model.core)
            } else {
                SSHTerminalScreen(host: host, core: model.core)
            }
        }
        .confirmationDialog("删除「\(host.displayTitle)」？", isPresented: $deleting, titleVisibility: .visible) {
            Button("删除服务器", role: .destructive) { model.removeSSHHost(host) }
        } message: {
            Text("服务器上的东西不受影响，以后可以再添加。")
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
    let original: SSHHost
    @State private var name: String
    @State private var addr: String
    @State private var port: String
    @State private var user: String
    @State private var auth: String
    @State private var kind: String
    @State private var error: String?

    init(host: SSHHost) {
        original = host
        _name = State(initialValue: host.name)
        _addr = State(initialValue: host.addr)
        _kind = State(initialValue: host.kind)
        _port = State(initialValue: host.port > 0 && host.port != Self.defaultPort(host.kind) ? String(host.port) : "")
        _user = State(initialValue: host.user)
        _auth = State(initialValue: host.auth == "password" ? "password" : "key")
    }

    private var isNew: Bool { original.id.isEmpty }

    static func defaultPort(_ kind: String) -> Int {
        switch kind {
        case "vnc": return 5900
        case "rdp": return 3389
        default: return 22
        }
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Picker("类型", selection: $kind) {
                        Text("SSH").tag("ssh")
                        Text("VNC").tag("vnc")
                        Text("RDP").tag("rdp")
                    }
                    .pickerStyle(.segmented)
                    .listRowBackground(Color.clear)
                    .listRowInsets(EdgeInsets())
                } footer: {
                    switch kind {
                    case "vnc": Text("看整个桌面：Mac 的「屏幕共享」、Linux 的 VNC、树莓派。")
                    case "rdp": Text("看整个桌面：Windows 远程桌面。")
                    default: Text("不用在服务器上装 AnyRemote，开着 SSH 就行。")
                    }
                }
                Section {
                    field("地址", "192.168.1.20 或 example.com", $addr)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    field("端口", String(Self.defaultPort(kind)), $port)
                        .keyboardType(.numberPad)
                    field("用户名", kind == "vnc" ? "连 Mac 时填" : "必填", $user)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .textContentType(.username)
                    field("名称", "可不填", $name)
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
                        Text("密码不会保存，每次连接时输入。")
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
            .navigationTitle(isNew ? "添加电脑" : "编辑")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(isNew ? "添加" : "保存") { save() }
                        .disabled(addr.trimmingCharacters(in: .whitespaces).isEmpty || (kind != "vnc" && user.trimmingCharacters(in: .whitespaces).isEmpty))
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

    private func save() {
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
        if let msg = model.saveSSHHost(h) {
            error = msg
        } else {
            dismiss()
        }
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
        case closed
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
    private var closedAttempt = 0
    private var leaving = false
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
            switch r.code {
            case "need-password":
                phase = .needPassword(message: r.message)
            case "unknown-host":
                phase = .unknownHost(fingerprint: r.fingerprint, message: r.message)
            case "host-changed":
                phase = .hostChanged(fingerprint: r.fingerprint, message: r.message)
            default:
                phase = .failed(code: r.code, message: r.message.isEmpty ? "连接失败" : r.message)
            }
            return
        }
        if closedAttempt == n { // the server hung up before the answer got here
            phase = .closed
            return
        }
        phase = .connected
        if let t = view?.getTerminal(), TerminalView.laidOut(cols: t.cols) { core?.sshResize(t.cols, rows: t.rows) }
        _ = view?.becomeFirstResponder()
    }

    /// The user gave up on a prompt: say why nothing is connected, with a way to try again.
    func cancelPrompt(_ message: String) {
        phase = .failed(code: "cancel", message: message)
    }

    func forgetKeyAndRetry() {
        core?.forgetSSHHostKey(host.id)
        connect()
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
        if phase == .connected { core?.closeSSH() }
    }

    fileprivate func output(_ bytes: [UInt8], attempt n: Int) {
        guard n == attempt else { return }
        view?.feed(byteArray: bytes[...])
        view?.showCaret()
    }

    fileprivate func closed(attempt n: Int) {
        closedAttempt = n
        guard n == attempt, !leaving, phase == .connected else { return }
        phase = .closed
    }
}

/// The core's sink for one OpenSSH: hands output and the closing to the session on the main thread.
private final class SSHSink: NSObject, MobilecoreTermSinkProtocol {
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

    func onClosed() {
        let n = attempt
        DispatchQueue.main.async { [weak session] in session?.closed(attempt: n) }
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
        if phase == .connected { core?.sshResize(newCols, rows: newRows) }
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
    @State private var password = ""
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
        .onChange(of: scenePhase) { _, p in if p == .background { voice.cancelRecording() } }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { _ in typing = true }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { _ in typing = false }
        .alert("输入密码", isPresented: passwordPrompt) {
            SecureField("密码", text: $password)
                .textContentType(.password)
            Button("取消", role: .cancel) {
                password = ""
                session.cancelPrompt("没有输入密码，没有连接")
            }
            Button("连接") {
                let p = password
                password = ""
                session.connect(password: p)
            }
            Button("连接并记住") {
                let p = password
                password = ""
                session.connect(password: p, remember: true)
            }
        } message: {
            if case let .needPassword(message) = session.phase { Text(message) }
        }
        .alert("核对服务器指纹", isPresented: unknownPrompt) {
            Button("取消", role: .cancel) { session.cancelPrompt("没有信任这台服务器，没有连接") }
            Button("信任并连接") {
                if case let .unknownHost(fp, _) = session.phase { session.connect(trust: fp) }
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
        case .connecting, .needPassword, .unknownHost, .hostChanged:
            VStack(spacing: 12) {
                ProgressView().tint(.white)
                Text("正在连接…").foregroundStyle(.white.opacity(0.8))
                Text(host.summaryText).font(.footnote).foregroundStyle(.white.opacity(0.5))
            }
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
        case .closed:
            VStack {
                Spacer()
                HStack(spacing: 12) {
                    Label("连接已断开", systemImage: "bolt.horizontal.circle")
                    Button("重新连接") { session.reconnect() }
                        .font(.body.weight(.semibold))
                }
                .padding(.horizontal, 16).padding(.vertical, 10)
                .background(.ultraThinMaterial, in: Capsule())
                .padding(.bottom, 40)
            }
            .environment(\.colorScheme, .dark)
        case .connected:
            EmptyView()
        }
    }

    private var passwordPrompt: Binding<Bool> {
        Binding(get: { if case .needPassword = session.phase { return true } else { return false } }, set: { _ in })
    }

    private var unknownPrompt: Binding<Bool> {
        Binding(get: { if case .unknownHost = session.phase { return true } else { return false } }, set: { _ in })
    }

    private var changedPrompt: Binding<Bool> {
        Binding(get: { if case .hostChanged = session.phase { return true } else { return false } }, set: { _ in })
    }
}
