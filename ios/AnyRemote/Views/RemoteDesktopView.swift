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

    init(code: String, message: String) { self.code = code; self.message = message }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        ok = try c.decodeIfPresent(Bool.self, forKey: .ok) ?? false
        code = try c.decodeIfPresent(String.self, forKey: .code) ?? ""
        message = try c.decodeIfPresent(String.self, forKey: .message) ?? ""
        width = try c.decodeIfPresent(Int.self, forKey: .width) ?? 0
        height = try c.decodeIfPresent(Int.self, forKey: .height) ?? 0
    }

    enum CodingKeys: String, CodingKey { case ok, code, message, width, height }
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
        guard let jpeg, let img = UIImage(data: jpeg) else { return }
        DispatchQueue.main.async { [weak self] in
            guard let self, let s = self.session, s.attempt == self.attempt else { return }
            s.frame = img
        }
    }

    func onDesktopClosed(_ message: String?) {
        DispatchQueue.main.async { [weak self] in
            guard let self, let s = self.session, s.attempt == self.attempt, s.phase == .connected else { return }
            s.phase = .closed(message: message ?? "")
        }
    }
}

final class RemoteDesktopSession: ObservableObject {
    enum Phase: Equatable {
        case connecting
        case needPassword(message: String)
        case failed(message: String)
        case connected
        case closed(message: String)
    }

    @Published var phase: Phase = .connecting
    @Published var frame: UIImage?
    let host: SSHHost
    private let core: MobilecoreCore?
    fileprivate var attempt = 0

    init(host: SSHHost, core: MobilecoreCore?) {
        self.host = host
        self.core = core
    }

    func connect(password: String = "", remember: Bool = false) {
        guard let core else {
            phase = .failed(message: "核心未启动")
            return
        }
        attempt += 1
        let n = attempt
        phase = .connecting
        let sink = DesktopSinkBox(session: self, attempt: n)
        let id = host.id
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            let json = core.openDesktop(id, password: password, remember: remember, sink: sink)
            let r = (try? JSONDecoder().decode(DesktopResult.self, from: Data(json.utf8))) ?? DesktopResult(code: "error", message: "连接失败")
            DispatchQueue.main.async {
                guard let self else {
                    if r.ok { core.closeDesktop() }
                    return
                }
                guard n == self.attempt else { return }
                if r.ok {
                    self.phase = .connected
                } else if r.code == "need-password" || (r.code == "auth" && !password.isEmpty) {
                    self.phase = .needPassword(message: r.code == "auth" ? r.message + "，再输一次" : r.message)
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

    func close() {
        attempt += 1
        let core = self.core
        DispatchQueue.global(qos: .userInitiated).async { core?.closeDesktop() }
    }
}

/// A VNC or RDP server's whole screen on black: tap to click, hold for a right click, drag to drag,
/// and a row of keys with the keyboard for typing.
struct RemoteDesktopScreen: View {
    @Environment(\.dismiss) private var dismiss
    @StateObject private var session: RemoteDesktopSession
    @State private var password = ""
    @State private var typing = false
    @State private var text = ""
    @State private var clearing = false // emptying the field on Enter: not backspaces
    @State private var dragging = false
    @FocusState private var focused: Bool

    init(host: SSHHost, core: MobilecoreCore?) {
        _session = StateObject(wrappedValue: RemoteDesktopSession(host: host, core: core))
    }

    private var host: SSHHost { session.host }

    var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                GeometryReader { geo in
                    ZStack {
                        Color.black
                        if let img = session.frame {
                            Image(uiImage: img)
                                .resizable()
                                .aspectRatio(contentMode: .fit)
                                .accessibilityLabel("远程桌面")
                        }
                        overlay
                    }
                    .contentShape(Rectangle())
                    .gesture(
                        DragGesture(minimumDistance: 8)
                            .onChanged { v in
                                if !dragging {
                                    dragging = true
                                    send("mouse_down", at: v.startLocation, in: geo.size)
                                }
                                send("mouse_drag", at: v.location, in: geo.size)
                            }
                            .onEnded { v in
                                dragging = false
                                send("mouse_up", at: v.location, in: geo.size)
                            }
                    )
                    .simultaneousGesture(
                        SpatialTapGesture().onEnded { v in
                            send("mouse_down", at: v.location, in: geo.size)
                            send("mouse_up", at: v.location, in: geo.size)
                        }
                    )
                    .onLongPressGesture(minimumDuration: 0.5) {
                        // A right click where the pointer is (the last touch): SwiftUI's long press has no location.
                        session.send(["kind": "mouse_down", "button": 1])
                        session.send(["kind": "mouse_up", "button": 1])
                    }
                }
                if session.phase == .connected { keyBar }
            }
            .background(Color.black)
            .navigationTitle(host.label.isEmpty ? host.target : host.label)
            .navigationBarTitleDisplayMode(.inline)
            .toolbarBackground(.visible, for: .navigationBar)
            .toolbarColorScheme(.dark, for: .navigationBar)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button { dismiss() } label: { Image(systemName: "xmark") }
                        .accessibilityLabel("关闭")
                }
                if session.phase == .connected {
                    ToolbarItem(placement: .primaryAction) {
                        Button {
                            typing.toggle()
                            focused = typing
                        } label: { Image(systemName: "keyboard") }
                            .accessibilityLabel("键盘")
                    }
                }
            }
        }
        .onAppear { session.connect() }
        .onDisappear { session.close() }
        .alert("输入密码", isPresented: passwordPrompt) {
            SecureField("密码", text: $password).textContentType(.password)
            Button("取消", role: .cancel) { password = ""; dismiss() }
            Button("连接") { let p = password; password = ""; session.connect(password: p) }
            Button("连接并记住") { let p = password; password = ""; session.connect(password: p, remember: true) }
        } message: {
            if case let .needPassword(message) = session.phase { Text(message) }
        }
    }

    private var passwordPrompt: Binding<Bool> {
        Binding(get: { if case .needPassword = session.phase { return true } else { return false } }, set: { _ in })
    }

    @ViewBuilder private var overlay: some View {
        switch session.phase {
        case .connecting:
            VStack(spacing: 12) {
                ProgressView().tint(.white)
                Text("正在连接 \(host.target)…").foregroundStyle(.gray)
            }
        case let .failed(message):
            notice("没有连上 \(host.target)", message, button: "重试")
        case let .closed(message):
            notice("连接已断开", message, button: "重新连接")
        case .connected, .needPassword:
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
        .background(RoundedRectangle(cornerRadius: 16).fill(Color(white: 0.17)))
        .foregroundStyle(.white)
        .padding(20)
    }

    private var keyBar: some View {
        VStack(spacing: 0) {
            if typing {
                TextField("在这里打字", text: $text)
                    .focused($focused)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .submitLabel(.send)
                    .onChange(of: text) { old, v in
                        if clearing { clearing = false; return }
                        // What was added goes as text, what was taken away as backspaces; the field
                        // is only emptied on Enter, so the keyboard's own copy stays in step.
                        let same = old.commonPrefix(with: v).count
                        for _ in 0..<(old.count - same) { session.send(["kind": "key_down", "key": "backspace"]) }
                        if v.count > same { session.send(["kind": "ime_text", "text": String(v.dropFirst(same))]) }
                    }
                    .onSubmit {
                        session.send(["kind": "key_down", "key": "enter"])
                        if !text.isEmpty { clearing = true; text = "" }
                        focused = true
                    }
                    .padding(10)
                    .background(Color(white: 0.11))
                    .foregroundStyle(.white)
            }
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    key("Esc") { session.send(["kind": "key_down", "key": "escape"]) }
                    key("Tab") { session.send(["kind": "key_down", "key": "tab"]) }
                    key("⌫") { session.send(["kind": "key_down", "key": "backspace"]) }
                    key("↵") { session.send(["kind": "key_down", "key": "enter"]) }
                    key("←") { session.send(["kind": "key_down", "key": "left"]) }
                    key("↑") { session.send(["kind": "key_down", "key": "up"]) }
                    key("↓") { session.send(["kind": "key_down", "key": "down"]) }
                    key("→") { session.send(["kind": "key_down", "key": "right"]) }
                    key("滚上") { session.send(["kind": "mouse_scroll", "delta_y": -3]) }
                    key("滚下") { session.send(["kind": "mouse_scroll", "delta_y": 3]) }
                    key("Ctrl+Alt+Del") { session.send(["kind": "key_shortcut", "key": "delete", "modifiers": ["ctrl", "alt"]]) }
                }
                .padding(.horizontal, 8)
                .padding(.vertical, 6)
            }
        }
        .background(Color.black)
    }

    private func key(_ label: String, _ action: @escaping () -> Void) -> some View {
        Button(label, action: action)
            .buttonStyle(.bordered)
            .tint(.white)
    }

    /// Sends a pointer event at a point of the view, as 0–1 of the picture (fitted and centred).
    private func send(_ kind: String, at p: CGPoint, in size: CGSize) {
        guard let img = session.frame, img.size.width > 0, img.size.height > 0 else { return }
        let scale = min(size.width / img.size.width, size.height / img.size.height)
        let w = img.size.width * scale, h = img.size.height * scale
        let x0 = (size.width - w) / 2, y0 = (size.height - h) / 2
        let rx = min(max((p.x - x0) / w, 0), 1), ry = min(max((p.y - y0) / h, 0), 1)
        session.send(["kind": kind, "rx": rx, "ry": ry])
    }
}
