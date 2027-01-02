import Combine
import Mobilecore
import SwiftUI
import UIKit

// Remote desktops: VNC (macOS 屏幕共享, x11vnc, TigerVNC, 树莓派) and RDP (Windows) servers from the
// 服务器 list, shown whole (mobilecore/desktop.go). One is open at a time.

// The mobile core owns one desktop. A close must finish before opening the next one.
private let desktopQueue = DispatchQueue(label: "desktop.connection", qos: .userInitiated)

private struct DesktopResult: Decodable {
    var ok = false
    var code = ""
    var message = ""
    var sessionId: Int64 = 0
    var width = 0
    var height = 0

    init(code: String, message: String) { self.code = code; self.message = message }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        ok = try c.decodeIfPresent(Bool.self, forKey: .ok) ?? false
        code = try c.decodeIfPresent(String.self, forKey: .code) ?? ""
        message = try c.decodeIfPresent(String.self, forKey: .message) ?? ""
        sessionId = try c.decodeIfPresent(Int64.self, forKey: .sessionId) ?? 0
        width = try c.decodeIfPresent(Int.self, forKey: .width) ?? 0
        height = try c.decodeIfPresent(Int.self, forKey: .height) ?? 0
    }

    enum CodingKeys: String, CodingKey { case ok, code, message, width, height, sessionId }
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
            guard s.phase == .connected || s.phase == .connecting else { return }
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
    // Frames go straight to the layer. Keep the first even if it precedes the connection result.
    var frame: CGImage? { didSet { if let frame { onFrame?(frame) } } }
    var onFrame: ((CGImage) -> Void)?
    var onFirstFrame: ((CGImage) -> Void)?
    @Published var command = false
    var commandChanges: Published<Bool>.Publisher { $command }
    @Published var controlMode: ControlMode = ControlMode.loadRemoteDesktop() {
        didSet { controlMode.saveRemoteDesktop() }
    }
    var pointer: Bool { controlMode == .mouse }
    @Published var turned = false { didSet { scheduleDisplay() } }
    private(set) var orientationPref: Bool?

    @MainActor
    func turn(_ on: Bool) {
        orientationPref = on
        turned = on
        UserDefaults.standard.set(on, forKey: displayKey + "turned")
        SystemOrientation.apply(on)
    }
    @Published var mode: PortraitMode { didSet { scheduleDisplay() } }
    @Published var room: ScreenRoom { didSet { scheduleDisplay() } }
    @Published var size: ScreenSize { didSet { scheduleDisplay() } }
    @Published var displayStatus = ""
    private var shape = DesktopShape()
    private var displayTask: Task<Void, Never>?
    private var displayKey: String { "desktopDisplay.\(host.id)." }
    var setZoom: ((CGFloat) -> Void)?
    var onClickPoint: ((CGPoint) -> Void)?
    @Published var viewport: CGSize = .zero {
        didSet { if shape.take(viewport) { scheduleDisplay() } }
    }
    private(set) var cursor = CGPoint(x: 0.5, y: 0.5)
    private var wheel = ScrollRest()
    let host: SSHHost
    private let core: MobilecoreCore?
    fileprivate var attempt = 0
    private var sessionId: Int64 = 0
    @Published var askingPassword = false
    @Published var sendingPassword = false
    @Published var sendFailed = false

    init(host: SSHHost, core: MobilecoreCore?) {
        self.host = host
        self.core = core
        let key = "desktopDisplay.\(host.id)."
        let prefs = UserDefaults.standard
        mode = PortraitMode(rawValue: prefs.string(forKey: key + "mode") ?? "") ?? .fitWidth
        room = ScreenRoom(rawValue: prefs.string(forKey: key + "room") ?? "") ?? .large
        let parts = (prefs.string(forKey: key + "size") ?? "").split(separator: "x").map(String.init)
        size = (parts.count == 2 ? ScreenSize(parts[0], parts[1]) : nil) ?? .standard
        orientationPref = prefs.object(forKey: key + "turned") as? Bool
        turned = orientationPref ?? false
    }

    var requestedSize: (Int, Int) {
        var area = shape.size
        if area == .zero {
            area = UIScreen.main.bounds.size
            area.height = max(1, area.height - 100)
        }
        if StreamSession.turns(turned, in: area) { area = CGSize(width: area.height, height: area.width) }
        let target: (Int, Int)
        switch mode {
        case .fitWidth: return (0, 0)
        case .reflow: target = room.screen(for: area, scale: UIScreen.main.scale)
        case .custom: target = (size.width, size.height)
        }
        return (host.kind == "rdp" ? target.0 & ~3 : target.0, target.1)
    }

    func scheduleDisplay() {
        let prefs = UserDefaults.standard
        prefs.set(mode.rawValue, forKey: displayKey + "mode")
        prefs.set(room.rawValue, forKey: displayKey + "room")
        prefs.set(size.saved, forKey: displayKey + "size")
        if let orientationPref { prefs.set(orientationPref, forKey: displayKey + "turned") }
        displayTask?.cancel()
        guard let core, phase == .connected, sessionId != 0, shape.size != .zero else { return }
        let (w, h) = requestedSize
        let id = sessionId
        displayStatus = "pending"
        displayTask = Task { [weak self] in
            do { try await Task.sleep(for: .milliseconds(350)) } catch { return }
            let result = await withCheckedContinuation { continuation in
                DispatchQueue.global(qos: .userInitiated).async {
                    continuation.resume(returning: core.resizeDesktop(id, w: w, h: h))
                }
            }
            guard !Task.isCancelled, let self, self.sessionId == id, self.phase == .connected else { return }
            self.displayStatus = result
        }
    }

    func connect(password: String = "", remember: Bool = false) {
        guard let core else {
            phase = .failed(message: "核心未启动")
            return
        }
        displayTask?.cancel()
        attempt += 1
        let n = attempt
        phase = .connecting
        sessionId = 0
        command = false
        askingPassword = false
        sendingPassword = false
        sendFailed = false
        frame = nil
        cursor = CGPoint(x: 0.5, y: 0.5)
        wheel = ScrollRest()
        let sink = DesktopSinkBox(session: self, attempt: n)
        let id = host.id
        let (width, height) = requestedSize
        let passwordKey = host.desktopPasswordKey
        desktopQueue.async { [weak self] in
            let credential = password.isEmpty ? Keychain.get(passwordKey) ?? "" : password
            // An empty password still lets the core use credentials remembered by older builds.
            let json = core.openDesktopSized(id, password: credential, remember: false, sink: sink, width: width, height: height)
            let r = (try? JSONDecoder().decode(DesktopResult.self, from: Data(json.utf8))) ?? DesktopResult(code: "error", message: "连接失败")
            DispatchQueue.main.async {
                guard let self, n == self.attempt, self.phase == .connecting else { return }
                if r.ok {
                    if remember && !password.isEmpty {
                        if Keychain.set(passwordKey, password, deviceOnly: true) {
                            core.setSSHPassword(id, password: "")
                        } else {
                            self.passwordSaveFailed = true
                        }
                    }
                    self.sessionId = r.sessionId
                    self.phase = .connected
                    self.scheduleDisplay()
                } else if r.code == "need-password" || r.code == "auth" {
                    self.phase = .needPassword(error: r.code == "auth" ? r.message : nil)
                } else {
                    self.phase = .failed(message: r.message.isEmpty ? "连接失败" : r.message)
                }
            }
        }
    }

    func enterPassword(_ password: String, submit: Bool) {
        guard phase == .connected, frame != nil, sessionId != 0, !sendingPassword,
              !password.isEmpty, let core else { sendFailed = true; return }
        let id = sessionId, n = attempt
        sendingPassword = true
        desktopQueue.async { [weak self] in
            let sent = core.desktopEnterPassword(id, password: password, submit: submit)
            DispatchQueue.main.async {
                guard let self, self.attempt == n else { return }
                self.sendingPassword = false
                self.sendFailed = !sent && self.phase == .connected
            }
        }
    }

    private let physicalKeys = PhysicalKeyState()

    func handleHardwareKey(usage: UIKeyboardHIDUsage, isDown: Bool, typing: Bool, hasComposingText: Bool) -> Bool {
        guard phase == .connected else { return false }
        return physicalKeys.handle(
            usage: usage,
            isDown: isDown,
            typing: typing,
            hasComposingText: hasComposingText,
            onKeyHold: { [weak self] name, down, isRepeat in self?.keyHold(name, down: down, isRepeat: isRepeat) },
            onShortcut: { [weak self] name, mods in self?.key(name, modifiers: mods) }
        )
    }

    func releasePhysicalModifiers() {
        physicalKeys.releaseAll { [weak self] name, down, isRepeat in
            self?.keyHold(name, down: down, isRepeat: isRepeat)
        }
    }

    /// Sends a protocol.InputEvent, coordinates 0–1 of the screen.
    func send(_ ev: [String: Any]) {
        guard phase == .connected, !sendingPassword, !askingPassword, let core else { return }
        var e = ev
        if e["modifiers"] == nil, let kind = e["kind"] as? String,
           (kind == "mouse_down" || kind == "mouse_scroll"),
           !physicalKeys.activeModifiers.isEmpty {
            e["modifiers"] = host.desktopModifiers(physicalKeys.activeModifiers)
        }
        guard let data = try? JSONSerialization.data(withJSONObject: e),
              let s = String(data: data, encoding: .utf8) else { return }
        core.desktopInput(s)
    }

    func key(_ name: String, modifiers: [String] = []) {
        let mods = command ? StreamKey.held(modifiers) : modifiers
        if command { command = false }
        send(["kind": "key_shortcut", "key": name, "modifiers": host.desktopModifiers(mods)])
    }

    func keyHold(_ name: String, down: Bool, isRepeat: Bool = false) {
        send(["kind": down ? "key_down" : "key_up", "key": name, "repeat": isRepeat])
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
        if button == 0 { onClickPoint?(p) }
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
        releasePhysicalModifiers()
        displayTask?.cancel()
        attempt += 1
        let core = self.core
        desktopQueue.async { core?.closeDesktop() }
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
    @ObservedObject var session: RemoteDesktopSession
    let typing: Bool
    @AppStorage(JoystickAction.key) private var joystickActionRaw = JoystickAction.dual.rawValue

    func makeUIView(context: Context) -> RemoteScreenUIView {
        let v = RemoteScreenUIView()
        let s = session
        s.setZoom = { [weak v] in v?.setDesktopZoom($0) }
        s.onClickPoint = { [weak v] p in v?.noteClick(at: p) }
        v.panZoomedDesktop = true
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
        v.onHardwareKey = { usage, down in s.handleHardwareKey(usage: usage, isDown: down, typing: false, hasComposingText: false) }
        v.onReleaseHardwareKeys = { s.releasePhysicalModifiers() }
        return v
    }

    func updateUIView(_ v: RemoteScreenUIView, context: Context) {
        v.turned = session.turned
        let action = JoystickAction(rawValue: joystickActionRaw) ?? .dual
        let trackpad = session.pointer || (session.controlMode == .joystick && action.usesTrackpadScreen)
        let showCursor = session.pointer || session.controlMode == .joystick
        v.pointer = trackpad
        v.cursor = showCursor ? session.cursor : nil
        v.keyboardUp = typing
        v.syncHardwareKeyFocus()
    }
}

struct RemoteDesktopScreen: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @StateObject private var session: RemoteDesktopSession
    @Environment(\.scenePhase) private var scenePhase
    @State private var unlockPassword = ""
    @State private var typing = false
    @State private var remember: Bool
    private let launch: ServerLaunch?

    init(host: SSHHost, core: MobilecoreCore?, launch: ServerLaunch? = nil) {
        self.launch = launch
        _remember = State(initialValue: launch?.remember ?? true)
        _session = StateObject(wrappedValue: RemoteDesktopSession(host: host, core: core))
    }

    private var host: SSHHost { session.host }

    var body: some View {
        NavigationStack {
            if session.phase == .connected {
                StreamWorkspace {
                    ZStack {
                        DesktopSurface(session: session, typing: typing)
                        if session.controlMode == .joystick {
                            let aspect: CGFloat = {
                                guard let f = session.frame, f.height > 0 else { return 1 }
                                return CGFloat(f.width) / CGFloat(f.height)
                            }()
                            JoystickOverlay(
                                turned: StreamSession.turns(session.turned, in: session.viewport),
                                aspect: aspect,
                                cursor: { session.cursor },
                                onCursorMove: { p, dragging in
                                    session.mouse(dragging ? "mouse_drag" : "mouse_move", at: p)
                                },
                                onLeftClick: { session.click(at: session.cursor, button: 0) },
                                onRightClick: { session.click(at: session.cursor, button: 1) },
                                onDragBegin: { session.mouse("mouse_down", at: $0) },
                                onDragEnd: { session.mouse("mouse_up", at: $0) },
                                onScroll: { dy in session.scroll(at: session.cursor, dx: 0, dy: dy) },
                                onKeyDown: { k, rep in session.keyHold(k, down: true, isRepeat: rep) },
                                onKeyUp: { k in session.keyHold(k, down: false) }
                            )
                        }
                    }
                } controls: {
                    DesktopControls(session: session, typing: $typing, back: { dismiss() })
                        .background {
                            DirectTyping(session: session, active: $typing).frame(width: 1, height: 1).opacity(0.01)
                        }
                }
                .background(Color.black.ignoresSafeArea())
                .environment(\.colorScheme, .dark)
                .toolbar(.hidden, for: .navigationBar)
                .onAppear { SystemOrientation.apply(session.orientationPref) }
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
        .onDisappear {
            SystemOrientation.apply(nil)
        }
        .alert(say("输入锁屏密码", "Enter lock screen password"), isPresented: $session.askingPassword) {
            SecureField(say("密码", "Password"), text: $unlockPassword)
                .textInputAutocapitalization(.never).autocorrectionDisabled()
            Button(say("仅填入", "Fill only")) { sendUnlock(false) }.disabled(unlockPassword.isEmpty)
            Button(say("填入并回车", "Fill and press Enter")) { sendUnlock(true) }.disabled(unlockPassword.isEmpty)
            Button(say("取消", "Cancel"), role: .cancel) { unlockPassword = "" }
        } message: {
            Text(say("请先确认远端密码框已选中。密码仅发送一次，不会保存。",
                     "Focus the remote password field first. The password is sent once and never saved."))
        }
        .alert(say("密码发送失败", "Could not send password"), isPresented: $session.sendFailed) {
            Button(say("好", "OK"), role: .cancel) {}
        }
        .onChange(of: scenePhase) { _, phase in
            if phase != .active { session.askingPassword = false; unlockPassword = "" }
        }
        .alert("已连接，但密码未能保存到钥匙串", isPresented: $session.passwordSaveFailed) {
            Button("好", role: .cancel) {}
        }
        .onChange(of: session.phase) { _, phase in
            if phase != .connected {
                typing = false
                session.command = false
                session.askingPassword = false
                unlockPassword = ""
            }
        }
        .onAppear {
            session.onFirstFrame = { [weak model, id = host.id] img in
                model?.saveDesktopStill(id, image: UIImage(cgImage: img))
            }
            session.connect(password: launch?.takePassword() ?? "", remember: remember)
        }
        .onDisappear {
            if let img = session.frame {
                model.saveDesktopStill(host.id, image: UIImage(cgImage: img))
            }
            session.close()
        }
    }

    private func sendUnlock(_ submit: Bool) {
        defer { unlockPassword = "" }
        guard scenePhase == .active else { return }
        session.enterPassword(unlockPassword, submit: submit)
    }

    @ViewBuilder private var overlay: some View {
        switch session.phase {
        case .connecting:
            ProgressView("正在连接…")
        case let .failed(message):
            notice("无法连接 \(host.displayTitle)", message, button: "重试")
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
                DesktopPasswordField(prompt: say("请输入密码", "Enter password"), password: $password)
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
                Toggle(say("记住密码", "Remember password"), isOn: $remember)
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
