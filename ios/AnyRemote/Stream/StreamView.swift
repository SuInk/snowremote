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
            if typing {
                KeyboardBar(session: session, typing: $typing)
            } else {
                ShortcutBar(session: session, typing: $typing)
            }
        }
        .background(Color.black)
        .safeAreaInset(edge: .top, spacing: 0) { topBar }
        .sheet(isPresented: $model.unlockSheet) { UnlockSheet() }
        .preferredColorScheme(.dark)
        .onAppear { session.start() }
        .onDisappear { session.stop() }
        .onChange(of: typing) { _, up in session.keyboardUp = up }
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

    private var topBar: some View {
        HStack(spacing: 10) {
            Button {
                dismiss()
            } label: {
                Image(systemName: "chevron.left").font(.system(size: 17, weight: .semibold)).frame(width: 40, height: 40)
            }
            .glassButtonStyle()
            .buttonBorderShape(.circle)
            .accessibilityLabel(session.mode == .reflow ? "返回并还原窗口" : "返回")

            VStack(alignment: .leading, spacing: 1) {
                Text(session.target.app.name).font(.headline).lineLimit(1)
                Text(connectionText).font(.caption).foregroundStyle(Color.secondary).lineLimit(1)
            }
            Spacer(minLength: 4)

            Menu {
                Picker("显示方式", selection: $session.mode) {
                    ForEach(PortraitMode.allCases) { m in
                        Label { Text(m.title); Text(m.detail) } icon: { Image(systemName: m.symbol) }.tag(m)
                    }
                }
                Picker("画质", selection: $session.quality) {
                    ForEach(StreamQuality.allCases) { q in Text(q.title).tag(q) }
                }
                .pickerStyle(.menu)
            } label: {
                HStack(spacing: 5) {
                    Image(systemName: session.mode.symbol)
                    Text(session.mode.title).font(.subheadline.weight(.semibold))
                }
                .padding(.horizontal, 12)
                .frame(height: 40)
            }
            .glassButtonStyle()
            .buttonBorderShape(.capsule)
        }
        .padding(.horizontal, 12)
        .padding(.bottom, 6)
    }

    private var connectionText: String {
        switch model.connection.phase {
        case .connected:
            var parts = [model.connection.p2p ? "P2P 直连" : (model.connection.isRelay ? "经网关" : "局域网")]
            if let ms = model.rttMs { parts.append("\(ms) ms") }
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

/// Keys a phone keyboard lacks, and the way to start typing.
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
            Button {
                typing = true
            } label: {
                Image(systemName: "keyboard").frame(width: 40, height: 36)
            }
            .glassProminentButtonStyle()
            .accessibilityLabel("打字")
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
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
    }
}

/// Types on the computer with the phone's own keyboard: Chinese input, dictation and all.
private struct KeyboardBar: View {
    @ObservedObject var session: StreamSession
    @Binding var typing: Bool
    @State private var text = ""
    @FocusState private var focused: Bool

    var body: some View {
        HStack(spacing: 8) {
            TextField("输入文字，回车发送到电脑", text: $text, axis: .vertical)
                .lineLimit(1...4)
                .focused($focused)
                .submitLabel(.send)
                .onSubmit(sendAndEnter)
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .background(Color.white.opacity(0.1), in: RoundedRectangle(cornerRadius: 20, style: .continuous))
            Button {
                session.type(text, submit: false)
                text = ""
            } label: {
                Image(systemName: "text.insert").frame(width: 36, height: 36)
            }
            .glassButtonStyle()
            .disabled(text.isEmpty)
            .accessibilityLabel("只输入不回车")
            Button(action: sendAndEnter) {
                Image(systemName: "arrow.up").font(.body.weight(.bold)).frame(width: 36, height: 36)
            }
            .glassProminentButtonStyle()
            .accessibilityLabel("发送并回车")
            Button {
                typing = false
            } label: {
                Image(systemName: "keyboard.chevron.compact.down").frame(width: 36, height: 36)
            }
            .glassButtonStyle()
            .accessibilityLabel("收起键盘")
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
        .onAppear { focused = true }
    }

    private func sendAndEnter() {
        session.type(text, submit: true)
        text = ""
        focused = true
    }
}
