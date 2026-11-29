import SwiftTerm
import SwiftUI
import UIKit
import UURemoteKit

// MARK: - The computers list

/// The UU account's computers, in the computers list, once signed in (in 我的): each with whether
/// it's online; tapping one opens its desktop, its terminal button its terminals.
struct UURemoteSection: View {
    @ObservedObject var account: UURemoteAccount

    var body: some View {
        if account.isLoggedIn {
            Section {
                ForEach(account.desktopDevices, id: \.deviceID) { d in
                    UUDeviceRow(device: d)
                }
                if account.desktopDevices.isEmpty {
                    Text("这个 UU 账号下还没有电脑").foregroundStyle(Color.secondary)
                }
            } header: {
                Text("UU 远程")
            }
            .task { try? await account.refreshDevices() }
        }
    }
}

/// The UU account in 我的: signing in, or who is signed in and signing out.
struct UUAccountSection: View {
    @ObservedObject var account: UURemoteAccount
    @State private var confirmSignOut = false

    var body: some View {
        Section {
            if account.isLoggedIn {
                LabeledContent {
                    Text("\(account.desktopDevices.count) 台电脑")
                } label: {
                    Label(account.nickname.isEmpty ? "已登录" : account.nickname, systemImage: "person.crop.circle.badge.checkmark")
                }
                Button("退出 UU 远程", role: .destructive) { confirmSignOut = true }
            } else {
                NavigationLink {
                    UUSignInView(account: account)
                } label: {
                    Label("登录 UU 远程账号", systemImage: "person.badge.key")
                }
            }
        } header: {
            Text("UU 远程")
        } footer: {
            Text("装了网易 UU 远程的电脑，登录同一个 UU 账号后会出现在「电脑」里，可以控制它的桌面和终端。")
        }
        .confirmationDialog("退出后，「电脑」里不再显示 UU 远程的电脑。", isPresented: $confirmSignOut, titleVisibility: .visible) {
            Button("退出 UU 远程", role: .destructive) { account.logout() }
        }
    }
}

private struct UUDeviceRow: View {
    @EnvironmentObject private var uu: UURemoteService
    let device: UUDeviceInfo

    var body: some View {
        HStack(spacing: 14) {
            Button {
                uu.open(device)
            } label: {
                HStack(spacing: 14) {
                    Image(systemName: device.platform == 1 ? "pc" : "laptopcomputer")
                        .font(.title3)
                        .foregroundStyle(device.isOnline ? Color.accentColor : Color.secondary)
                        .frame(width: 32)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(device.displayName).foregroundStyle(Color.primary)
                        Text("\(UUDeviceInfo.platformName(device.platform)) · \(device.isOnline ? "在线" : "离线")")
                            .font(.subheadline).foregroundStyle(Color.secondary)
                    }
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.borderless)
            .disabled(!device.isOnline)
            NavigationLink {
                UUTerminalList(device: device)
            } label: {
                Image(systemName: "apple.terminal").font(.title3)
            }
            .buttonStyle(.borderless)
            .disabled(!device.isOnline)
            .accessibilityLabel("终端")
            .fixedSize()
        }
    }
}

// MARK: - Signing in

struct UUSignInView: View {
    @ObservedObject var account: UURemoteAccount
    @Environment(\.dismiss) private var dismiss
    @State private var byQR = false
    @State private var mobile = ""
    @State private var code = ""
    @State private var countdown = 0
    @State private var busy = false
    @State private var error: String?

    var body: some View {
        Form {
            Section {
                Picker("", selection: $byQR) {
                    Text("短信验证码").tag(false)
                    Text("扫码").tag(true)
                }
                .pickerStyle(.segmented)
                .listRowBackground(Color.clear)
                .listRowInsets(EdgeInsets())
            }
            if byQR { qr } else { sms }
        }
        .navigationTitle("登录 UU 远程")
        .navigationBarTitleDisplayMode(.inline)
        .onChange(of: account.isLoggedIn) { _, signedIn in if signedIn { dismiss() } }
        .onChange(of: byQR) { _, qr in
            if qr { Task { try? await account.startQRLogin() } }
        }
    }

    @ViewBuilder private var sms: some View {
        Section {
            HStack {
                Text("+86").foregroundStyle(Color.secondary)
                // A plain keyboard type: iOS keeps third-party keyboards out of phone and number pads.
                TextField("手机号", text: $mobile)
                    .keyboardType(.default).textContentType(.telephoneNumber)
                    .autocorrectionDisabled().textInputAutocapitalization(.never)
            }
            HStack {
                TextField("验证码", text: $code)
                    .keyboardType(.default).textContentType(.oneTimeCode)
                    .autocorrectionDisabled().textInputAutocapitalization(.never)
                Button(countdown > 0 ? "\(countdown) 秒" : "获取验证码") { sendCode() }
                    .disabled(countdown > 0 || mobile.count < 6 || busy)
                    .buttonStyle(.borderless)
            }
        } footer: {
            if let error { Text(error).foregroundStyle(.red) } else { Text("用 UU 远程账号绑定的手机号登录。") }
        }
        Section {
            Button {
                login()
            } label: {
                HStack { Spacer(); if busy { ProgressView() } else { Text("登录").bold() }; Spacer() }
            }
            .disabled(busy || mobile.filter(\.isNumber).count < 6 || code.trimmingCharacters(in: .whitespaces).isEmpty)
        }
    }

    @ViewBuilder private var qr: some View {
        Section {
            VStack(spacing: 12) {
                if let data = account.qrImageData, let img = UIImage(data: data) {
                    Image(uiImage: img).interpolation(.none).resizable().scaledToFit().frame(width: 220, height: 220)
                } else {
                    ProgressView().frame(width: 220, height: 220)
                }
                Text(qrHint).font(.subheadline).foregroundStyle(Color.secondary).multilineTextAlignment(.center)
                if account.qrLoginState == .expired {
                    Button("刷新二维码") { Task { try? await account.startQRLogin() } }
                }
            }
            .frame(maxWidth: .infinity)
            .padding(.vertical, 8)
        } footer: {
            Text("用另一台已登录 UU 远程的手机，在 UU 远程 App 里扫这个码确认登录。")
        }
    }

    private var qrHint: String {
        switch account.qrLoginState {
        case .idle, .generating: return "正在生成二维码…"
        case .waiting: return "等待扫码"
        case .scanned: return "已扫码，请在手机上确认"
        case .confirmed: return "登录成功"
        case .expired: return "二维码已过期"
        case .failed(let why): return why
        }
    }

    private func sendCode() {
        error = nil
        busy = true
        Task {
            do {
                try await account.sendSMSCode(countryCode: "86", mobile: mobile.filter(\.isNumber))
                busy = false // the code is on its way: signing in can go ahead while the resend waits
                countdown = 60
                while countdown > 0 {
                    try? await Task.sleep(for: .seconds(1))
                    countdown -= 1
                }
            } catch {
                self.error = "验证码没发出去：\(error.localizedDescription)"
                busy = false
            }
        }
    }

    private func login() {
        error = nil
        busy = true
        Task {
            do {
                try await account.loginBySMS(countryCode: "86", mobile: mobile.filter(\.isNumber), code: code.trimmingCharacters(in: .whitespaces))
                if !account.isLoggedIn { self.error = account.loginError ?? "登录没有成功，请重试" }
            } catch {
                self.error = "登录失败：\(error.localizedDescription)"
            }
            busy = false
        }
    }
}

// MARK: - A desktop

/// One UU computer's desktop, live, operated like AnyRemote's own windows: tap to click, long press
/// for the right button, drag, scroll, and the phone's keyboard straight into it.
@MainActor
final class UUDesktopSession: ObservableObject {
    let target: UUDesktopTarget
    let connection: UURemoteConnection
    @Published private(set) var status = "正在连接…"
    @Published private(set) var hasPicture = false
    @Published private(set) var failed: String?
    @Published private(set) var roundTrip: Int?
    var onPicture: ((Picture) -> Void)?
    // The newest frame on its way to the screen; guarded by lock (frames arrive off the main thread).
    nonisolated(unsafe) private var pending: Picture?
    nonisolated(unsafe) private var showing = false
    private nonisolated let lock = NSLock()

    init(target: UUDesktopTarget, connections: UURemoteConnections) {
        self.target = target
        connection = connections.desktop(for: target.target)
        connection.onEvent = { [weak self] event in
            Task { @MainActor in self?.handle(event) }
        }
        connection.onFrame = { [weak self] frame in self?.received(frame) }
    }

    func start() { connection.start() }
    func stop() { connection.stop() }

    private func handle(_ event: UURemoteEvent) {
        switch event {
        case .phase(let p):
            switch p {
            case .connecting(let why): status = why.isEmpty ? "正在连接…" : why
            case .connected: status = "已连接"; failed = nil
            case .locked: status = "电脑已锁屏"
            case .failed(let why): failed = why; status = "连接失败"
            case .closed: status = "已断开"
            }
        case .hint(let h): if !h.isEmpty, !hasPicture { status = h }
        case .roundTrip(let ms): roundTrip = ms
        default: break
        }
    }

    /// Frames come off the main thread: only the newest goes to the screen.
    private nonisolated func received(_ frame: UUVideoFrame) {
        let pic = Picture(surface: frame.surface, keep: frame)
        lock.lock()
        pending = pic
        let schedule = !showing
        showing = true
        lock.unlock()
        guard schedule else { return }
        DispatchQueue.main.async { [weak self] in
            MainActor.assumeIsolated {
                guard let self else { return }
                self.lock.lock()
                let p = self.pending
                self.pending = nil
                self.showing = false
                self.lock.unlock()
                if let p {
                    if !self.hasPicture { self.hasPicture = true }
                    self.onPicture?(p)
                }
            }
        }
    }

    // Input, relative to the screen in view (0–1).
    func click(_ p: CGPoint, button: UUMouseButton = .left) {
        connection.pressButton(button, isDown: true, x: p.x, y: p.y)
        connection.pressButton(button, isDown: false, x: p.x, y: p.y)
    }
    func press(_ p: CGPoint) { connection.pressButton(.left, isDown: true, x: p.x, y: p.y) }
    func move(_ p: CGPoint) { connection.movePointer(x: p.x, y: p.y) }
    func release(_ p: CGPoint) { connection.pressButton(.left, isDown: false, x: p.x, y: p.y) }
    /// dx, dy in the screen's points; the host takes wheel notches, about 40 points each.
    func scroll(_ p: CGPoint, dx: Double, dy: Double) { connection.scroll(dx: dx / 40, dy: dy / 40, x: p.x, y: p.y) }
    func type(_ text: String) { connection.typeText(text) }
    func key(_ k: UUKey) {
        let code = k.code(windows: connection.hostIsWindows)
        connection.key(code, isDown: true)
        connection.key(code, isDown: false)
    }
}

struct UUDesktopView: View {
    @Environment(\.dismiss) private var dismiss
    @StateObject private var session: UUDesktopSession
    @State private var typing = false
    @State private var mode: PortraitMode = .columns

    init(target: UUDesktopTarget, connections: UURemoteConnections) {
        _session = StateObject(wrappedValue: UUDesktopSession(target: target, connections: connections))
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 10) {
                Button { dismiss() } label: {
                    Image(systemName: "chevron.left").font(.system(size: 16, weight: .semibold)).frame(width: 36, height: 36)
                }
                .glassButtonStyle().buttonBorderShape(.circle).accessibilityLabel("返回")
                Spacer(minLength: 0)
                VStack(spacing: 0) {
                    Text(session.target.name).font(.subheadline.weight(.semibold))
                    Text(statusLine).font(.caption2).foregroundStyle(Color.secondary)
                }
                .lineLimit(1)
                Spacer(minLength: 0)
                Button {
                    mode = mode == .rotate ? .columns : .rotate
                } label: {
                    Image(systemName: mode == .rotate ? "rectangle.split.3x1" : "rotate.right")
                        .font(.system(size: 16, weight: .semibold)).frame(width: 36, height: 36)
                }
                .glassButtonStyle().buttonBorderShape(.circle)
                .accessibilityLabel(mode == .rotate ? "等高分栏" : "90° 满屏")
            }
            .padding(.horizontal, 12).padding(.vertical, 4)

            ZStack {
                UUScreen(session: session, mode: mode, keyboardUp: typing)
                if !session.hasPicture {
                    VStack(spacing: 12) {
                        if let failed = session.failed {
                            Image(systemName: "exclamationmark.triangle.fill").font(.largeTitle).foregroundStyle(.orange)
                            Text(failed).multilineTextAlignment(.center)
                        } else {
                            ProgressView().controlSize(.large)
                            Text(session.status)
                        }
                    }
                    .foregroundStyle(Color.white).padding(32)
                }
            }

            UUKeyBar(session: session, typing: $typing)
                .background {
                    UUTyping(session: session, active: $typing).frame(width: 1, height: 1).opacity(0.01)
                }
        }
        .background(Color.black)
        .statusBarHidden(true)
        .preferredColorScheme(.dark)
        .onAppear { session.start() }
        .onDisappear { session.stop() }
    }

    private var statusLine: String {
        var parts = ["UU 远程", session.hasPicture ? "已连接" : session.status]
        if let ms = session.roundTrip { parts.append("\(ms) ms") }
        return parts.joined(separator: " · ")
    }
}

/// The desktop's picture, with AnyRemote's touch handling (RemoteScreenUIView) turned into the UU
/// host's pointer, buttons and wheel.
private struct UUScreen: UIViewRepresentable {
    @ObservedObject var session: UUDesktopSession
    var mode: PortraitMode
    var keyboardUp: Bool

    func makeUIView(context: Context) -> RemoteScreenUIView {
        let v = RemoteScreenUIView()
        let s = session
        s.onPicture = { [weak v] pic in
            v?.windowPoints = CGSize(width: pic.size.width / 2, height: pic.size.height / 2)
            v?.show(pic)
        }
        v.onTap = { s.click($0) }
        v.onRightClick = { s.click($0, button: .right) }
        v.onDragBegin = { s.press($0) }
        v.onDragMove = { s.move($0) }
        v.onDragEnd = { s.release($0) }
        v.onScroll = { s.scroll($0, dx: $1, dy: $2) }
        return v
    }

    func updateUIView(_ v: RemoteScreenUIView, context: Context) {
        v.mode = mode
        v.keyboardUp = keyboardUp
    }
}

private struct UUKeyBar: View {
    @ObservedObject var session: UUDesktopSession
    @Binding var typing: Bool
    private let keys: [(String, UUKey)] = [
        ("esc", .escape), ("tab", .tab), ("⌫", .backspace), ("↩\u{FE0E}", .enter),
        ("←", .left), ("↑", .up), ("↓", .down), ("→", .right),
    ]

    var body: some View {
        HStack(spacing: 8) {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    ForEach(keys.indices, id: \.self) { i in
                        Button {
                            UIImpactFeedbackGenerator(style: .light).impactOccurred()
                            session.key(keys[i].1)
                        } label: {
                            Text(keys[i].0).font(.system(.subheadline, design: .rounded).weight(.semibold))
                                .frame(minWidth: 34, minHeight: 36)
                        }
                        .glassButtonStyle()
                    }
                }
            }
            Button { typing.toggle() } label: {
                Image(systemName: typing ? "keyboard.chevron.compact.down" : "keyboard").frame(width: 36, height: 36)
            }
            .glassButtonStyle()
            .accessibilityLabel(typing ? "收起键盘" : "打字")
            Button {
                UIImpactFeedbackGenerator(style: .medium).impactOccurred()
                session.key(.enter)
            } label: {
                Image(systemName: "arrow.up").font(.body.weight(.bold)).frame(width: 36, height: 36)
            }
            .glassProminentButtonStyle()
            .buttonBorderShape(.circle)
            .accessibilityLabel("发送（回车）")
        }
        .padding(.horizontal, 10).padding(.vertical, 6)
    }
}

/// The phone's keyboard typing straight into the UU computer (see KeyCatcher).
private struct UUTyping: UIViewRepresentable {
    let session: UUDesktopSession
    @Binding var active: Bool

    func makeUIView(context: Context) -> KeyCatcher {
        let v = KeyCatcher()
        v.onText = { [weak session] t in session?.type(t) }
        v.onKey = { [weak session] k in session?.key(UUKey(rawValue: k) ?? .enter) }
        v.onResign = { context.coordinator.active.wrappedValue = false }
        return v
    }

    func updateUIView(_ v: KeyCatcher, context: Context) {
        context.coordinator.active = $active
        if active, !v.isFirstResponder {
            DispatchQueue.main.async { v.becomeFirstResponder() }
        } else if !active, v.isFirstResponder {
            DispatchQueue.main.async { v.resignFirstResponder() }
        }
    }

    func makeCoordinator() -> Coordinator { Coordinator(active: $active) }

    final class Coordinator {
        var active: Binding<Bool>
        init(active: Binding<Bool>) { self.active = active }
    }
}

// MARK: - Terminals

/// A UU computer's terminal sessions (they keep running there after the phone leaves), and a new one.
struct UUTerminalList: View {
    @EnvironmentObject private var uu: UURemoteService
    let device: UUDeviceInfo
    @State private var sessions: [UUTerminalSession]?
    @State private var error: String?

    var body: some View {
        List {
            Section {
                NavigationLink {
                    UUTerminalScreen(device: device, sessionID: nil, title: "新终端")
                } label: {
                    Label("新建终端", systemImage: "plus")
                }
            }
            if let sessions, !sessions.isEmpty {
                Section("电脑上的终端") {
                    ForEach(sessions) { s in
                        NavigationLink {
                            UUTerminalScreen(device: device, sessionID: s.id, title: s.name.isEmpty ? s.shell : s.name)
                        } label: {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(s.name.isEmpty ? s.shell : s.name)
                                Text(s.isDetached ? "后台运行" : "有设备在用")
                                    .font(.subheadline).foregroundStyle(Color.secondary)
                            }
                        }
                    }
                }
            } else if sessions == nil, error == nil {
                ProgressView()
            }
            if let error {
                Label(error, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.orange)
            }
        }
        .navigationTitle(device.displayName)
        .task { await load() }
        .refreshable { await load() }
    }

    private func load() async {
        do {
            sessions = try await uu.connections.terminalSessions(on: UURemoteTarget(deviceID: device.deviceID))
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
    }
}

struct UUTerminalScreen: View {
    @EnvironmentObject private var uu: UURemoteService
    let device: UUDeviceInfo
    let sessionID: UInt32?
    let title: String

    var body: some View {
        UUTerminalHost(connections: uu.connections, target: UURemoteTarget(deviceID: device.deviceID), sessionID: sessionID)
            .background(Color.black)
            .ignoresSafeArea(.container, edges: .bottom)
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbarBackground(.visible, for: .navigationBar)
            .toolbarColorScheme(.dark, for: .navigationBar)
            .toolbar(.hidden, for: .tabBar)
    }
}

private struct UUTerminalHost: UIViewRepresentable {
    let connections: UURemoteConnections
    let target: UURemoteTarget
    let sessionID: UInt32?

    func makeCoordinator() -> Coordinator { Coordinator(connections: connections, target: target) }

    func makeUIView(context: Context) -> TerminalView {
        let tv = TerminalView(frame: .zero, font: UIFont.monospacedSystemFont(ofSize: 13, weight: .regular))
        tv.nativeBackgroundColor = .black
        tv.nativeForegroundColor = UIColor(white: 0.92, alpha: 1)
        tv.optionAsMetaKey = true
        tv.terminalDelegate = context.coordinator
        context.coordinator.view = tv
        let t = tv.getTerminal()
        context.coordinator.open(sessionID, cols: max(t.cols, 20), rows: max(t.rows, 5))
        DispatchQueue.main.async { _ = tv.becomeFirstResponder() }
        return tv
    }

    func updateUIView(_ tv: TerminalView, context: Context) {}

    static func dismantleUIView(_ tv: TerminalView, coordinator: Coordinator) {
        coordinator.leave()
    }

    @MainActor
    final class Coordinator: NSObject, TerminalViewDelegate {
        weak var view: TerminalView?
        let connections: UURemoteConnections
        let target: UURemoteTarget
        private var connection: UURemoteConnection?
        private var id: UInt32?
        private var left = false

        init(connections: UURemoteConnections, target: UURemoteTarget) {
            self.connections = connections
            self.target = target
        }

        func open(_ existing: UInt32?, cols: Int, rows: Int) {
            view?.feed(text: "正在连接…\r\n")
            Task {
                do {
                    let c = try await connections.acquire(target)
                    guard !left else { connections.release(c); return }
                    connection = c
                    id = c.openTerminal(sessionID: existing, cols: cols, rows: rows) { [weak self] frame in
                        Task { @MainActor in self?.received(frame) }
                    }
                } catch {
                    view?.feed(text: "\r\n无法打开终端：\(error.localizedDescription)\r\n")
                }
            }
        }

        private func received(_ frame: UUTerminalFrame) {
            switch frame.kind {
            case .stdout:
                let bytes = [UInt8](frame.payload)
                view?.feed(byteArray: bytes[...])
            case .exit:
                view?.feed(text: "\r\n[终端已结束]\r\n")
            case .error:
                view?.feed(text: "\r\n[\(String(data: frame.payload, encoding: .utf8) ?? "出错了")]\r\n")
            default:
                break
            }
        }

        /// Leaving keeps the session running on the computer, to come back to.
        func leave() {
            left = true
            if let c = connection, let id { c.detachTerminal(id) }
            if let c = connection { connections.release(c) }
            connection = nil
        }

        nonisolated func send(source: TerminalView, data: ArraySlice<UInt8>) {
            let d = Data(data)
            Task { @MainActor in
                if let id = self.id { self.connection?.sendTerminalInput(d, sessionID: id) }
            }
        }

        nonisolated func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) {
            Task { @MainActor in
                if let id = self.id { self.connection?.resizeTerminal(cols: newCols, rows: newRows, sessionID: id) }
            }
        }

        nonisolated func setTerminalTitle(source: TerminalView, title: String) {}
        nonisolated func hostCurrentDirectoryUpdate(source: TerminalView, directory: String?) {}
        nonisolated func scrolled(source: TerminalView, position: Double) {}
        nonisolated func requestOpenLink(source: TerminalView, link: String, params: [String: String]) {
            if let url = URL(string: link), let scheme = url.scheme?.lowercased(), scheme == "https" || scheme == "http" {
                Task { @MainActor in UIApplication.shared.open(url) }
            }
        }
        nonisolated func bell(source: TerminalView) {}
        nonisolated func clipboardCopy(source: TerminalView, content: Data) {
            if let text = String(data: content, encoding: .utf8) { Task { @MainActor in UIPasteboard.general.string = text } }
        }
        nonisolated func iTermContent(source: TerminalView, content: ArraySlice<UInt8>) {}
        nonisolated func rangeChanged(source: TerminalView, startY: Int, endY: Int) {}
    }
}
