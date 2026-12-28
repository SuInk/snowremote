import Combine
import Mobilecore
import SwiftUI
import UIKit

// Remote desktops: VNC (macOS 屏幕共享, x11vnc, TigerVNC, 树莓派) and RDP (Windows) servers from the
// 服务器 list, shown whole (mobilecore/desktop.go). One is open at a time.

private struct DesktopResult: Decodable {
    var ok = false
    var code = ""
    var message = ""
    var width = 0
    var height = 0
    var hasPassword = false

    init(code: String, message: String) { self.code = code; self.message = message }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        ok = try c.decodeIfPresent(Bool.self, forKey: .ok) ?? false
        code = try c.decodeIfPresent(String.self, forKey: .code) ?? ""
        message = try c.decodeIfPresent(String.self, forKey: .message) ?? ""
        width = try c.decodeIfPresent(Int.self, forKey: .width) ?? 0
        height = try c.decodeIfPresent(Int.self, forKey: .height) ?? 0
        hasPassword = try c.decodeIfPresent(Bool.self, forKey: .hasPassword) ?? false
    }

    enum CodingKeys: String, CodingKey { case ok, code, message, width, height, hasPassword }
}

/// Takes the core's pictures for one attempt; an older attempt's are dropped.
private final class DesktopSinkBox: NSObject, MobilecoreDesktopSinkProtocol {
    weak var session: RemoteDesktopSession?
    let attempt: Int

    init(session: RemoteDesktopSession, attempt: Int) {
        self.session = session
        self.attempt = attempt
    }

    func onDesktopFrame(_ width: Int, height: Int, seq: Int64, jpeg: Data?) {
        guard let jpeg, let img = UIImage(data: jpeg)?.cgImage else { return }
        DispatchQueue.main.async { [weak self] in
            guard let self, let s = self.session, s.attempt == self.attempt else { return }
            let first = s.frame == nil
            s.frame = img
            if first { s.onFirstFrame?(img) }
        }
    }

    func onDesktopClosed(_ message: String?) {
        DispatchQueue.main.async {
            guard let s = self.session, s.attempt == self.attempt else { return }
            guard s.phase == .connected || s.phase == .connecting else { return }
            s.phase = .closed(message: message ?? "")
        }
    }
}

@MainActor
final class RemoteDesktopSession: ObservableObject, TypingTarget {
    enum Phase: Equatable {
        case connecting
        case needPassword(error: String?)
        case failed(message: String)
        case connected
        case closed(message: String)
    }

    @Published var phase: Phase = .connecting
    @Published var passwordSaveFailed = false
    @Published var hasPassword = false
    @Published var autoUnlock: Bool
    @Published var passwordNotice: String?
    private var autoUnlockKey: String { "desktopAutoUnlock:\(host.id)" }
    // Frames go straight to the layer. Keep the first even if it precedes the connection result.
    var frame: CGImage? { didSet { if let frame { onFrame?(frame) } } }
    var onFrame: ((CGImage) -> Void)?
    var onFirstFrame: ((CGImage) -> Void)?
    @Published var command = false
    var commandChanges: Published<Bool>.Publisher { $command }
    @Published var pointer = false
    @Published var turned = false
    @Published var viewport: CGSize = .zero
    private(set) var cursor = CGPoint(x: 0.5, y: 0.5)
    private var wheel = ScrollRest()
    let host: SSHHost
    private let core: MobilecoreCore?
    fileprivate var attempt = 0

    init(host: SSHHost, core: MobilecoreCore?) {
        self.host = host
        self.core = core
        self.autoUnlock = UserDefaults.standard.bool(forKey: "desktopAutoUnlock:\(host.id)")
    }

    func setAutoUnlock(_ on: Bool) {
        autoUnlock = on
        UserDefaults.standard.set(on, forKey: autoUnlockKey)
    }

    @discardableResult
    func typePassword(submit: Bool = true) -> Bool {
        guard phase == .connected, let core else { return false }
        let ok = core.desktopTypePassword(submit)
        if ok {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            showNotice(submit ? "已输入密码并回车" : "已填入密码")
        }
        return ok
    }

    private func showNotice(_ text: String) {
        passwordNotice = text
        let shown = text
        DispatchQueue.main.asyncAfter(deadline: .now() + 2.0) { [weak self] in
            if self?.passwordNotice == shown { self?.passwordNotice = nil }
        }
    }

    func connect(password: String = "", remember: Bool = false) {
        guard let core else {
            phase = .failed(message: "核心未启动")
            return
        }
        attempt += 1
        let n = attempt
        phase = .connecting
        frame = nil
        cursor = CGPoint(x: 0.5, y: 0.5)
        wheel = ScrollRest()
        let sink = DesktopSinkBox(session: self, attempt: n)
        let id = host.id
        let passwordKey = host.desktopPasswordKey
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            let credential = password.isEmpty ? Keychain.get(passwordKey) ?? "" : password
            // An empty password still lets the core use credentials remembered by older builds.
            let json = core.openDesktop(id, password: credential, remember: false, sink: sink)
            let r = (try? JSONDecoder().decode(DesktopResult.self, from: Data(json.utf8))) ?? DesktopResult(code: "error", message: "连接失败")
            DispatchQueue.main.async {
                guard let self else {
                    if r.ok { core.closeDesktop() }
                    return
                }
                guard n == self.attempt, self.phase == .connecting else { return }
                if r.ok {
                    if remember && !password.isEmpty {
                        if Keychain.set(passwordKey, password, deviceOnly: true) {
                            core.setSSHPassword(id, password: "")
                        } else {
                            self.passwordSaveFailed = true
                        }
                    }
                    self.hasPassword = r.hasPassword
                    self.phase = .connected
                } else if r.code == "need-password" || r.code == "auth" {
                    self.phase = .needPassword(error: r.code == "auth" ? r.message : nil)
                } else {
                    self.phase = .failed(message: r.message.isEmpty ? "连接失败" : r.message)
                }
            }
        }
    }

    /// Sends a protocol.InputEvent, coordinates 0–1 of the screen.
    func send(_ ev: [String: Any]) {
        guard phase == .connected, let core,
              let data = try? JSONSerialization.data(withJSONObject: ev),
              let s = String(data: data, encoding: .utf8) else { return }
        core.desktopInput(s)
    }

    func key(_ name: String, modifiers: [String] = []) {
        let mods = command ? StreamKey.held(modifiers) : modifiers
        if command { command = false }
        send(["kind": "key_shortcut", "key": name, "modifiers": host.desktopModifiers(mods)])
    }

    func type(_ text: String, submit: Bool) {
        if command {
            command = false
            if !submit, let k = StreamKey.typed(text) { return key(k.name, modifiers: k.modifiers) }
        }
        send(["kind": "ime_text", "text": text, "submit": submit ? "enter" : ""])
    }

    func mouse(_ kind: String, at p: CGPoint, button: Int = 0) {
        cursor = p
        send(["kind": kind, "rx": p.x, "ry": p.y, "button": button])
    }

    func click(at p: CGPoint, button: Int = 0) {
        mouse("mouse_down", at: p, button: button)
        mouse("mouse_up", at: p, button: button)
    }

    func scroll(at p: CGPoint, dx: Double, dy: Double) {
        // The native surface reports content movement in points. These protocols take wheel notches.
        let (x, y) = wheel.take(-dx / 48, -dy / 48)
        guard x != 0 || y != 0 else { return }
        send(["kind": "mouse_scroll", "rx": p.x, "ry": p.y, "delta_x": x, "delta_y": y])
    }

    func close() {
        attempt += 1
        let core = self.core
        DispatchQueue.global(qos: .userInitiated).async { core?.closeDesktop() }
    }
}

extension SSHHost {
    // The VNC form asks for a username for macOS Screen Sharing. Password-only VNC
    // has no OS metadata, so use PC shortcuts unless the Mac login is configured.
    var desktopOS: String { kind == "rdp" ? "windows" : user.isEmpty ? "linux" : "darwin" }

    func desktopModifiers(_ modifiers: [String]) -> [String] {
        // StreamKey uses cmd for the platform shortcut modifier. VNC sends it literally as Super.
        modifiers.map { $0 == "cmd" && StreamKey.pc(desktopOS) ? "ctrl" : $0 }
    }
}

private struct DesktopSurface: UIViewRepresentable {
    let session: RemoteDesktopSession
    let typing: Bool

    func makeUIView(context: Context) -> RemoteScreenUIView {
        let v = RemoteScreenUIView()
        let s = session
        v.mode = .custom // fit the server's fixed-size desktop without requesting a resize
        v.accessibilityLabel = "远程桌面"
        v.isAccessibilityElement = true
        let show: (CGImage) -> Void = { [weak v] image in
            let frame = Picture(image)
            v?.windowPoints = frame.size
            v?.show(frame)
        }
        s.onFrame = show
        if let frame = s.frame { show(frame) }
        v.onTap = { s.click(at: $0) }
        v.onRightClick = { s.click(at: $0, button: 1) }
        v.onDragBegin = { s.mouse("mouse_down", at: $0) }
        v.onDragMove = { s.mouse("mouse_drag", at: $0) }
        v.onDragEnd = { s.mouse("mouse_up", at: $0) }
        v.onCursor = { s.mouse($1 ? "mouse_drag" : "mouse_move", at: $0) }
        v.onPointerTap = { s.click(at: s.cursor, button: $0) }
        v.onScroll = { s.scroll(at: $0, dx: $1, dy: $2) }
        v.onViewport = { size in DispatchQueue.main.async { s.viewport = size } }
        return v
    }

    func updateUIView(_ v: RemoteScreenUIView, context: Context) {
        v.turned = session.turned
        v.pointer = session.pointer
        v.cursor = session.pointer ? session.cursor : nil
        v.keyboardUp = typing
    }
}

struct RemoteDesktopScreen: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @StateObject private var session: RemoteDesktopSession
    @State private var typing = false
    @State private var remember = false
    @State private var showUnlockPrompt = false
    @State private var autoUnlockedThisAttempt = false

    init(host: SSHHost, core: MobilecoreCore?) {
        _session = StateObject(wrappedValue: RemoteDesktopSession(host: host, core: core))
    }

    private var host: SSHHost { session.host }

    var body: some View {
        NavigationStack {
            if session.phase == .connected {
                VStack(spacing: 0) {
                    ZStack(alignment: .top) {
                        DesktopSurface(session: session, typing: typing)
                        VStack(spacing: 8) {
                            if showUnlockPrompt, session.hasPassword {
                                HStack(spacing: 8) {
                                    Button {
                                        showUnlockPrompt = false
                                        session.typePassword(submit: true)
                                    } label: {
                                        Label("点击输入密码解锁", systemImage: "key.fill")
                                            .font(.subheadline.weight(.medium))
                                            .foregroundStyle(.white)
                                    }
                                    .buttonStyle(.plain)
                                    Button {
                                        withAnimation { showUnlockPrompt = false }
                                    } label: {
                                        Image(systemName: "xmark")
                                            .font(.caption.weight(.semibold))
                                            .foregroundStyle(.white.opacity(0.75))
                                            .frame(width: 24, height: 24)
                                            .contentShape(Rectangle())
                                    }
                                    .buttonStyle(.plain)
                                    .accessibilityLabel("关闭解锁提示")
                                }
                                .padding(.leading, 14)
                                .padding(.trailing, 8)
                                .padding(.vertical, 8)
                                .background(.ultraThinMaterial, in: Capsule())
                                .overlay(Capsule().strokeBorder(.white.opacity(0.18), lineWidth: 0.5))
                                .transition(.move(edge: .top).combined(with: .opacity))
                            }
                            if let notice = session.passwordNotice {
                                Text(notice)
                                    .font(.caption.weight(.medium))
                                    .foregroundStyle(.white)
                                    .padding(.horizontal, 12)
                                    .padding(.vertical, 6)
                                    .background(.ultraThinMaterial, in: Capsule())
                                    .transition(.opacity)
                            }
                        }
                        .padding(.top, 10)
                        .animation(.snappy, value: showUnlockPrompt)
                        .animation(.easeInOut(duration: 0.2), value: session.passwordNotice)
                    }
                    DesktopControls(session: session, typing: $typing, back: { dismiss() })
                        .background {
                            DirectTyping(session: session, active: $typing).frame(width: 1, height: 1).opacity(0.01)
                        }
                }
                .background(Color.black.ignoresSafeArea())
                .environment(\.colorScheme, .dark)
                .toolbar(.hidden, for: .navigationBar)
            } else {
                overlay
                    .navigationTitle(host.displayTitle)
                    .navigationBarTitleDisplayMode(.inline)
                    .toolbar {
                        ToolbarItem(placement: .cancellationAction) {
                            Button("取消") { dismiss() }
                        }
                    }
            }
        }
        .alert("已连接，但密码未能保存到钥匙串", isPresented: $session.passwordSaveFailed) {
            Button("好", role: .cancel) {}
        }
        .onChange(of: session.phase) { _, phase in
            if phase != .connected {
                typing = false
                session.command = false
                showUnlockPrompt = false
                autoUnlockedThisAttempt = false
            } else if host.kind == "vnc", session.hasPassword {
                if session.autoUnlock {
                    if !autoUnlockedThisAttempt {
                        autoUnlockedThisAttempt = true
                        DispatchQueue.main.asyncAfter(deadline: .now() + 0.5) {
                            if session.phase == .connected { session.typePassword(submit: true) }
                        }
                    }
                } else {
                    showUnlockPrompt = true
                    DispatchQueue.main.asyncAfter(deadline: .now() + 10.0) {
                        withAnimation { showUnlockPrompt = false }
                    }
                }
            }
        }
        .onAppear {
            session.onFirstFrame = { [weak model, id = host.id] img in
                model?.saveDesktopStill(id, image: UIImage(cgImage: img))
            }
            session.connect()
        }
        .onDisappear {
            if let img = session.frame {
                model.saveDesktopStill(host.id, image: UIImage(cgImage: img))
            }
            session.close()
        }
    }

    @ViewBuilder private var overlay: some View {
        switch session.phase {
        case .connecting:
            ProgressView("正在连接…")
        case let .failed(message):
            notice("没有连上 \(host.displayTitle)", message, button: "重试")
        case let .closed(message):
            notice("连接已断开", message, button: "重新连接")
        case let .needPassword(error):
            DesktopLoginForm(host: host, error: error, remember: $remember) { password in
                session.connect(password: password, remember: remember)
            }
        case .connected:
            EmptyView()
        }
    }

    private func notice(_ title: String, _ message: String, button: String) -> some View {
        VStack(spacing: 10) {
            Text(title).font(.headline)
            if !message.isEmpty { Text(message).font(.subheadline).foregroundStyle(.secondary).multilineTextAlignment(.center) }
            Button(button) { session.connect() }.buttonStyle(.borderedProminent)
        }
        .padding(20)
    }
}

/// Match the computer unlock form. Keep the save preference across retries,
/// but discard the password when leaving this form.
private struct DesktopLoginForm: View {
    let host: SSHHost
    let error: String?
    @Binding var remember: Bool
    let connect: (String) -> Void
    @State private var password = ""
    @FocusState private var focused: Bool

    var body: some View {
        Form {
            Section {
                if !host.user.isEmpty {
                    LabeledContent("用户名", value: host.user)
                }
                DesktopPasswordField(prompt: "请输入密码", password: $password)
                    .focused($focused)
                    .submitLabel(.go)
                    .onSubmit(submit)
            } header: {
                Text(host.kind == "rdp" ? "Windows 远程桌面" : "VNC 屏幕共享")
            } footer: {
                VStack(alignment: .leading, spacing: 4) {
                    if let error { Text(error).foregroundStyle(.red) }
                    if host.kind == "rdp" { Text("请使用 Windows 账户密码，不能用 PIN 码。") }
                }
            }

            Section {
                Toggle("记住密码", isOn: $remember)
            } footer: {
                Text("开启后，连接成功时将密码保存到本机钥匙串。")
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button("连接", action: submit).disabled(password.isEmpty)
            }
        }
        .onAppear { focused = true }
    }

    private func submit() {
        guard !password.isEmpty else { return }
        focused = false
        connect(password)
        password = ""
    }
}
