import SwiftUI

/// A computer window, full screen, to watch and operate.
struct StreamView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase
    @StateObject private var session: StreamSession
    @State private var typing = false

    init(target: StreamTarget, model: AppModel) {
        _session = StateObject(wrappedValue: StreamSession(target: target, model: model))
    }

    var body: some View {
        VStack(spacing: 0) {
            // Top: back, which window (tap to switch), and how it shows.
            HStack(spacing: 10) {
                backButton
                Spacer(minLength: 0)
                WindowSwitcher(current: session.target, status: connectionText)
                Spacer(minLength: 0)
                modeMenu
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 4)
            ZStack {
                RemoteScreen(session: session)
                if !session.hasPicture {
                    waiting
                }
            }
            if session.mode == .handheld {
                TrackpadPanel(session: session)
                    .frame(maxHeight: 330)
            }
            // Bottom: typing and the keys a phone keyboard lacks. While typing, the bar rides on the
            // keyboard and every key goes straight to the computer.
            ShortcutBar(session: session, typing: $typing)
            .background { DirectTyping(session: session, active: $typing).frame(width: 1, height: 1).opacity(0.01) }
        }
        .background(Color.black)
        .statusBarHidden(true)
        .sheet(isPresented: $model.unlockSheet) { UnlockSheet() }
        .preferredColorScheme(.dark)
        .onAppear { session.start() }
        .onDisappear { session.stop() }
        .onChange(of: typing) { _, up in session.keyboardUp = up }
        .onChange(of: model.textBoxClicked.count) { _, _ in
            // Tapped into a text box on the computer: bring up the keyboard to type into it.
            if model.textBoxClicked.window == session.target.window.windowID { typing = true }
        }
        .onChange(of: model.connection.phase) { old, new in
            if new == .connected, old != .connected { session.resume() }
        }
        .onChange(of: model.snapshot?.host.screenLocked ?? false) { wasLocked, locked in
            if wasLocked, !locked { session.resume() } // unlocked: the picture starts again
        }
        .onChange(of: scenePhase) { _, phase in
            // Leaving the app gives the computer its window back; coming back takes it again.
            switch phase {
            case .background: session.stop()
            case .active: if !session.running { session.start() }
            default: break
            }
        }
    }

    private var backButton: some View {
        Button {
            dismiss()
        } label: {
            Image(systemName: "chevron.left").font(.system(size: 16, weight: .semibold)).frame(width: 36, height: 36)
        }
        .glassButtonStyle()
        .buttonBorderShape(.circle)
        .accessibilityLabel(session.mode == .reflow ? "返回并还原窗口" : "返回")
    }

    /// How the window shows and its quality; the window and connection head the menu.
    private var modeMenu: some View {
        Menu {
            Section("显示方式") {
                Picker("显示方式", selection: $session.mode) {
                    ForEach(PortraitMode.allCases) { m in
                        Label { Text(m.title); Text(m.detail) } icon: { Image(systemName: m.symbol) }.tag(m)
                    }
                }
            }
            Picker("画质", selection: $session.quality) {
                ForEach(StreamQuality.allCases) { q in Text(q.title).tag(q) }
            }
            .pickerStyle(.menu)
        } label: {
            Image(systemName: session.mode.symbol)
                .font(.system(size: 16, weight: .semibold))
                .frame(width: 36, height: 36)
        }
        .glassButtonStyle()
        .buttonBorderShape(.circle)
        .accessibilityLabel("显示方式：\(session.mode.title)")
    }

    private var connectionText: String {
        switch model.connection.phase {
        case .connected:
            var parts = [model.connection.p2p ? "P2P" : (model.connection.isRelay ? "经网关" : "局域网")]
            if let st = model.streamStats, st.fps > 0 {
                // The picture: how long a frame takes to arrive (and decode here), how many come,
                // and how big each is — enough to tell what makes it lag.
                parts.append("画面 \(Int(st.deliveryMs + session.decodeMs)) ms")
                parts.append("\(Int(st.fps.rounded())) fps")
                parts.append(st.kbPerFrame < 10 ? String(format: "%.1f KB", st.kbPerFrame) : "\(Int(st.kbPerFrame)) KB")
            } else if let ms = model.rttMs {
                parts.append("\(ms) ms")
            }
            return parts.joined(separator: " · ")
        case .connecting: return "正在重新连接…"
        default: return "连接已断开"
        }
    }

    @ViewBuilder
    private var waiting: some View {
        let host = model.snapshot?.host
        VStack(spacing: 12) {
            if let host, host.screenLocked {
                LockBanner(dark: true)
                    .padding(20)
                    .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 24, style: .continuous))
            } else if let host, !host.screenRecordingGranted {
                Image(systemName: "exclamationmark.shield.fill").font(.largeTitle).foregroundStyle(.orange)
                Text("电脑没有开启屏幕录制权限")
                Text("在电脑的「系统设置 › 隐私与安全性 › 屏幕录制」里打开 AnyRemote")
                    .font(.footnote).foregroundStyle(Color.secondary).multilineTextAlignment(.center)
            } else {
                ProgressView().controlSize(.large)
                Text("正在接收画面…")
            }
        }
        .foregroundStyle(Color.white)
        .padding(32)
    }
}

/// The way to start typing, and the keys a phone keyboard lacks.
private struct ShortcutBar: View {
    @ObservedObject var session: StreamSession
    @Binding var typing: Bool

    private let keys: [(String, String, [String])] = [
        ("esc", "escape", []), ("tab", "tab", []), ("⌫", "backspace", []), ("↩\u{FE0E}", "enter", []),
        ("←", "left", []), ("↑", "up", []), ("↓", "down", []), ("→", "right", []),
        ("⌘↩\u{FE0E}", "enter", ["cmd"]), ("⌘K", "k", ["cmd"]), ("⌘C", "c", ["cmd"]), ("⌘V", "v", ["cmd"]),
        ("⌘Z", "z", ["cmd"]), ("⌘A", "a", ["cmd"]), ("^C", "c", ["ctrl"]),
    ]

    var body: some View {
        HStack(spacing: 8) {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    ForEach(keys.indices, id: \.self) { i in
                        let k = keys[i]
                        Button {
                            UIImpactFeedbackGenerator(style: .light).impactOccurred()
                            session.key(k.1, modifiers: k.2)
                        } label: {
                            Text(k.0).font(.system(.subheadline, design: .rounded).weight(.semibold))
                                .frame(minWidth: 34, minHeight: 36)
                        }
                        .glassButtonStyle()
                    }
                }
            }
            Button {
                typing.toggle()
            } label: {
                Image(systemName: typing ? "keyboard.chevron.compact.down" : "keyboard").frame(width: 36, height: 36)
            }
            .glassButtonStyle()
            .accessibilityLabel(typing ? "收起键盘" : "打字")
            Button {
                UIImpactFeedbackGenerator(style: .medium).impactOccurred()
                session.key("enter")
            } label: {
                Image(systemName: "arrow.up").font(.body.weight(.bold)).frame(width: 36, height: 36)
            }
            .glassProminentButtonStyle()
            .buttonBorderShape(.circle)
            .accessibilityLabel("发送（回车）")
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
    }
}

/// The other open windows on the computer, to switch to without going back to the list.
private struct WindowSwitcher: View {
    @EnvironmentObject private var model: AppModel
    let current: StreamTarget
    let status: String

    var body: some View {
        Menu {
            ForEach(model.snapshot?.apps.filter { !$0.windows.isEmpty } ?? []) { app in
                Section(app.name) {
                    ForEach(Array(app.windows.enumerated()), id: \.element.windowID) { i, w in
                        Button {
                            guard w.windowID != current.window.windowID else { return }
                            model.streaming = StreamTarget(app: app, window: w)
                        } label: {
                            if w.windowID == current.window.windowID {
                                Label(title(app, w, i), systemImage: "checkmark")
                            } else if let img = model.icons[app.id] {
                                Label { Text(title(app, w, i)) } icon: { Image(uiImage: img) }
                            } else {
                                Text(title(app, w, i))
                            }
                        }
                    }
                }
            }
        } label: {
            HStack(spacing: 8) {
                if let img = model.icons[current.app.id] {
                    Image(uiImage: img).resizable().interpolation(.high).frame(width: 22, height: 22)
                }
                VStack(alignment: .leading, spacing: 0) {
                    Text(current.app.name).font(.subheadline.weight(.semibold))
                    Text(status).font(.caption2).foregroundStyle(Color.secondary)
                }
                .lineLimit(1)
                Image(systemName: "chevron.down").font(.caption.weight(.bold)).foregroundStyle(Color.secondary)
            }
            .padding(.horizontal, 6)
            .frame(height: 36)
        }
        .glassButtonStyle()
        .buttonBorderShape(.capsule)
        .accessibilityLabel("切换窗口")
    }

    private func title(_ app: AppEntry, _ w: WindowInfo, _ i: Int) -> String {
        var t = !w.title.isEmpty && w.title != app.name ? w.title : (app.windows.count > 1 ? "窗口 \(i + 1)" : app.name)
        if let st = w.aiStatus { t += " · " + st.text }
        return t
    }
}

/// The phone's own keyboard, typing straight into the computer's window: no text box of its own.
/// Letters go as they're typed; Chinese and other input methods go once a word is chosen; delete
/// and return are the computer's.
private struct DirectTyping: UIViewRepresentable {
    let session: StreamSession
    @Binding var active: Bool

    func makeUIView(context: Context) -> KeyCatcher {
        let v = KeyCatcher()
        v.onText = { [weak session] t in session?.type(t, submit: false) }
        v.onKey = { [weak session] k in session?.key(k) }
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

/// A text field nobody sees: it hands each finished piece of text on and stays empty.
final class KeyCatcher: UITextField, UITextFieldDelegate {
    var onText: ((String) -> Void)?
    var onKey: ((String) -> Void)?
    var onResign: (() -> Void)?

    override init(frame: CGRect) {
        super.init(frame: frame)
        delegate = self
        autocorrectionType = .no
        autocapitalizationType = .none
        spellCheckingType = .no
        smartQuotesType = .no
        smartDashesType = .no
        smartInsertDeleteType = .no
        keyboardAppearance = .dark
        returnKeyType = .default
        tintColor = .clear
        textColor = .clear
        addTarget(self, action: #selector(changed), for: .editingChanged)
    }

    required init?(coder: NSCoder) { fatalError() }

    @objc private func changed() {
        // An input method still choosing (pinyin, say) has marked text: wait for the choice.
        guard markedTextRange == nil, let t = text, !t.isEmpty else { return }
        text = ""
        onText?(t)
    }

    override func deleteBackward() {
        if markedTextRange != nil || !(text ?? "").isEmpty {
            super.deleteBackward()
        } else {
            onKey?("backspace")
        }
    }

    func textFieldShouldReturn(_ textField: UITextField) -> Bool {
        if markedTextRange == nil { onKey?("enter") }
        return false
    }

    override func resignFirstResponder() -> Bool {
        let r = super.resignFirstResponder()
        if r { onResign?() }
        return r
    }
}
