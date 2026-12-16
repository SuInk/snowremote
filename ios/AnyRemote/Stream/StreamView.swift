import SwiftUI

/// A computer window, full screen, to watch and operate.
struct StreamView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase
    @StateObject private var session: StreamSession
    @State private var typing = false
    /// A second window shown below the first (split screen), and whether it's the one being
    /// operated (keys, typing, files go to the active pane).
    @State private var split: StreamSession?
    @State private var splitActive = false
    @State private var homeScreenHelp = false

    /// This window's app on its own: a link that opens straight into it.
    private var appLink: RemoteAppLink {
        let h = model.connection.host
        return RemoteAppLink(hostID: h.hostID, hostName: h.hostname, appID: session.target.app.id, appName: session.target.app.name)
    }

    private var active: StreamSession { splitActive ? (split ?? session) : session }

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
                splitMenu
                modeMenu
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 4)
            if let host = model.snapshot?.host, PermissionBanner.needed(host) {
                PermissionBanner(host: host, compact: true)
                    .padding(.horizontal, 12)
                    .padding(.bottom, 6)
            }
            pane(session, isActive: !splitActive)
            if let split {
                pane(split, isActive: splitActive)
            }
            if active.mode == .handheld, split == nil {
                TrackpadPanel(session: session)
                    .frame(maxHeight: 330)
            }
            if session.target.isDesktop, split == nil, !typing {
                DesktopDock()
            }
            // Bottom: typing and the keys a phone keyboard lacks, for the active pane. While typing,
            // the bar rides on the keyboard and every key goes straight to the computer.
            ShortcutBar(session: active, typing: $typing) {
                AttachMenu { model.send(files: $0, pasteInto: active.target.window.windowID) }
            }
            .background { DirectTyping(session: active, active: $typing).frame(width: 1, height: 1).opacity(0.01) }
        }
        .overlay(alignment: .top) {
            if let up = model.upload { UploadCapsule(upload: up).padding(.top, 52) }
        }
        .animation(.spring(response: 0.35), value: model.upload)
        .background(Color.black)
        .statusBarHidden(true)
        .sheet(isPresented: $model.unlockSheet) { UnlockSheet() }
        .sheet(isPresented: $homeScreenHelp) {
            HomeScreenHelp(link: appLink, icon: model.icons[session.target.app.id])
                .presentationDetents([.medium, .large])
        }
        .preferredColorScheme(.dark)
        .onAppear { session.start() }
        .onDisappear {
            split?.stop()
            session.stop()
        }
        .onChange(of: typing) { _, up in active.keyboardUp = up }
        .onChange(of: splitActive) { _, _ in typing = false }
        .onChange(of: model.textBoxClicked.count) { _, _ in
            // Tapped into a text box on the computer: bring up the keyboard to type into it.
            let w = model.textBoxClicked.window
            if w == session.target.window.windowID {
                splitActive = false
                typing = true
            } else if w == split?.target.window.windowID {
                splitActive = true
                typing = true
            }
        }
        .onChange(of: model.connection.phase) { old, new in
            if new == .connected, old != .connected { resumeAll() }
        }
        .onChange(of: model.snapshot?.host.screenLocked ?? false) { wasLocked, locked in
            if wasLocked, !locked { resumeAll() } // unlocked: the picture starts again
        }
        .onChange(of: scenePhase) { _, phase in
            // Leaving the app gives the computer its window back; coming back takes it again.
            switch phase {
            case .background:
                split?.stop()
                session.stop()
            case .active:
                if !session.running {
                    session.start()
                    split?.start() // after the first: it runs alongside
                }
            default: break
            }
        }
    }

    /// The first window resumes, then the second alongside it (the first one's start replaces all).
    private func resumeAll() {
        session.resume()
        split?.resume()
    }

    /// One window of the page: its picture, and in split screen a border on the active one and a
    /// button to close the second.
    @ViewBuilder
    private func pane(_ s: StreamSession, isActive: Bool) -> some View {
        ZStack(alignment: .topTrailing) {
            RemoteScreen(session: s)
            if !s.hasPicture {
                waiting.frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            if split != nil {
                RoundedRectangle(cornerRadius: 4)
                    .stroke(isActive ? Color.accentColor : Color.clear, lineWidth: 2)
                    .allowsHitTesting(false)
                if s === split {
                    Button {
                        closeSplit()
                    } label: {
                        Image(systemName: "xmark").font(.system(size: 12, weight: .bold)).frame(width: 26, height: 26)
                    }
                    .glassButtonStyle()
                    .buttonBorderShape(.circle)
                    .padding(6)
                    .accessibilityLabel("关闭下半屏")
                } else {
                    Text(s.target.app.name)
                        .font(.caption2.weight(.semibold))
                        .padding(.horizontal, 8).padding(.vertical, 3)
                        .background(.ultraThinMaterial, in: Capsule())
                        .padding(6)
                        .allowsHitTesting(false)
                }
            }
        }
        .simultaneousGesture(TapGesture().onEnded {
            // Touching a pane makes it the one keys and typing go to.
            if split != nil { splitActive = (s === split) }
        })
    }

    /// Split screen: another window of the computer below this one, both live.
    private var splitMenu: some View {
        Menu {
            if split != nil {
                Button(role: .destructive) { closeSplit() } label: { Label("关闭分屏", systemImage: "rectangle") }
            }
            Section(split == nil ? "分屏：下半屏显示" : "下半屏换成") {
                ForEach(model.snapshot?.apps.filter { !$0.windows.isEmpty } ?? []) { app in
                    ForEach(app.windows.filter { $0.windowID != session.target.window.windowID }, id: \.windowID) { w in
                        Button {
                            openSplit(StreamTarget(app: app, window: w))
                        } label: {
                            Text(w.title.isEmpty || w.title == app.name ? app.name : "\(app.name) · \(w.title)")
                        }
                    }
                }
            }
        } label: {
            Image(systemName: split == nil ? "rectangle.split.1x2" : "rectangle.split.1x2.fill")
                .font(.system(size: 16, weight: .semibold))
                .frame(width: 36, height: 36)
        }
        .glassButtonStyle()
        .buttonBorderShape(.circle)
        .accessibilityLabel("分屏")
    }

    private func openSplit(_ target: StreamTarget) {
        split?.stop()
        let s = StreamSession(target: target, model: model, alongside: true)
        if s.mode == .handheld || s.mode == .rotate { s.mode = .columns } // half a screen: no trackpad, not turned
        split = s
        splitActive = true
        s.start()
        model.markSeen(window: target.window.windowID)
    }

    private func closeSplit() {
        split?.stop()
        split = nil
        splitActive = false
    }

    private var backButton: some View {
        Button {
            dismiss()
        } label: {
            Image(systemName: "chevron.left").font(.system(size: 16, weight: .semibold)).frame(width: 36, height: 36)
        }
        .glassButtonStyle()
        .buttonBorderShape(.circle)
        .accessibilityLabel(session.mode == .reflow ? (session.target.isDesktop ? "返回并还原屏幕" : "返回并还原窗口") : "返回")
    }

    /// How the window shows and its quality; the window and connection head the menu.
    private var modeMenu: some View {
        Menu {
            Section("显示方式") {
                Picker("显示方式", selection: $session.mode) {
                    ForEach(PortraitMode.allCases) { m in
                        let desktop = session.target.isDesktop
                        Label { Text(m.title(desktop: desktop)); Text(m.detail(desktop: desktop)) } icon: { Image(systemName: m.symbol) }.tag(m)
                    }
                }
            }
            if session.target.isDesktop && session.mode != .handheld {
                Toggle(isOn: $session.pointer) {
                    Label { Text("鼠标"); Text("单指移动光标，轻点点击，双指滚动") } icon: { Image(systemName: "cursorarrow") }
                }
            }
            Picker("画质", selection: $session.quality) {
                ForEach(StreamQuality.allCases) { q in Text(q.title).tag(q) }
            }
            .pickerStyle(.menu)
            if !session.target.isDesktop {
                Section("单独打开 \(session.target.app.name)") {
                    Button { homeScreenHelp = true } label: { Label("放到主屏幕", systemImage: "apps.iphone.badge.plus") }
                    ShareLink(item: appLink.url) { Label("分享直达链接", systemImage: "link") }
                }
            }
        } label: {
            Image(systemName: session.mode.symbol)
                .font(.system(size: 16, weight: .semibold))
                .frame(width: 36, height: 36)
        }
        .glassButtonStyle()
        .buttonBorderShape(.circle)
        .accessibilityLabel("显示方式：\(session.mode.title(desktop: session.target.isDesktop))")
    }

    private var connectionText: String {
        switch model.connection.phase {
        case .connected:
            var parts = [model.route(short: true)]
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
private struct ShortcutBar<Leading: View>: View {
    @ObservedObject var session: StreamSession
    @Binding var typing: Bool
    @ViewBuilder var leading: Leading

    private let keys: [(String, String, [String])] = [
        ("esc", "escape", []), ("tab", "tab", []), ("⌫", "backspace", []), ("↩\u{FE0E}", "enter", []),
        ("←", "left", []), ("↑", "up", []), ("↓", "down", []), ("→", "right", []),
        ("⌘↩\u{FE0E}", "enter", ["cmd"]), ("⌘K", "k", ["cmd"]), ("⌘C", "c", ["cmd"]), ("⌘V", "v", ["cmd"]),
        ("⌘Z", "z", ["cmd"]), ("⌘A", "a", ["cmd"]), ("^C", "c", ["ctrl"]),
    ]

    var body: some View {
        HStack(spacing: 8) {
            leading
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
                        .buttonBorderShape(.capsule)
                    }
                }
            }
            Button {
                typing.toggle()
            } label: {
                Image(systemName: typing ? "keyboard.chevron.compact.down" : "keyboard").frame(width: 36, height: 36)
            }
            .glassButtonStyle()
            .buttonBorderShape(.circle)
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
            if let displays = model.snapshot?.displays, !displays.isEmpty {
                Section("桌面") {
                    ForEach(displays) { d in
                        Button {
                            guard d.displayID != current.window.windowID else { return }
                            model.streaming = .desktop(d)
                        } label: {
                            Label(displays.count > 1 ? "整个桌面 · \(d.name)" : "整个桌面",
                                  systemImage: d.displayID == current.window.windowID ? "checkmark" : "desktopcomputer")
                        }
                    }
                }
            }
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
            let others = model.otherComputers.filter { $0.reach != .offline }
            if !others.isEmpty {
                Section("切换电脑") {
                    ForEach(others) { c in
                        Button { model.switchTo(c) } label: { Label(c.name, systemImage: "laptopcomputer") }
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
        if let st = model.status(of: w) { t += " · " + st.text }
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

/// How to give one app of the computer its own icon on the phone's home screen: a Shortcuts
/// action that opens it, added to the home screen. Long-pressing AnyRemote's icon lists recent
/// apps too.
struct HomeScreenHelp: View {
    let link: RemoteAppLink
    let icon: UIImage?
    @Environment(\.openURL) private var openURL
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            List {
                Section {
                    HStack(spacing: 14) {
                        Group {
                            if let icon { Image(uiImage: icon).resizable() } else { Image(systemName: "macwindow").font(.title) }
                        }
                        .frame(width: 52, height: 52)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(link.appName).font(.headline)
                            Text(link.hostName.isEmpty ? "电脑" : link.hostName).font(.subheadline).foregroundStyle(.secondary)
                        }
                    }
                    .padding(.vertical, 4)
                }
                Section("变成主屏幕上的一个图标") {
                    step(1, "打开「快捷指令」，点右上角 +")
                    step(2, "搜索 AnyRemote，选「打开电脑上的应用」，应用选 \(link.appName)")
                    step(3, "点底部的分享按钮 →「添加到主屏幕」，可以改名字和图标")
                    Button {
                        openURL(URL(string: "shortcuts://create-shortcut")!)
                    } label: {
                        Label("打开快捷指令", systemImage: "square.2.layers.3d")
                    }
                }
                Section {
                    ShareLink(item: link.url) { Label("分享直达链接", systemImage: "link") }
                } footer: {
                    Text("长按 AnyRemote 的图标，也能直接打开最近用过的应用。")
                }
            }
            .navigationTitle("放到主屏幕")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("完成") { dismiss() } } }
        }
    }

    private func step(_ n: Int, _ text: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Text("\(n)").font(.subheadline.weight(.bold)).foregroundStyle(.tint).frame(width: 18)
            Text(text)
        }
    }
}

/// Under the whole desktop: the computer's open apps, one tap to bring one to the front, so
/// switching doesn't need the computer's own Dock (small, and off screen once zoomed in).
private struct DesktopDock: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        let apps = (model.snapshot?.apps ?? []).filter { !$0.windows.isEmpty }
        if !apps.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 14) {
                    ForEach(apps) { app in
                        Button {
                            if let w = app.windows.first {
                                UIImpactFeedbackGenerator(style: .light).impactOccurred()
                                model.focus(w)
                            }
                        } label: {
                            icon(app)
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("切换到 \(app.name)")
                        .contextMenu {
                            ForEach(app.windows, id: \.windowID) { w in
                                Button(w.title.isEmpty ? app.name : w.title) { model.focus(w) }
                            }
                        }
                    }
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 6)
            }
            .frame(height: 52)
        }
    }

    @ViewBuilder
    private func icon(_ app: AppEntry) -> some View {
        if let img = model.icons[app.id] {
            Image(uiImage: img).resizable().scaledToFit().frame(width: 38, height: 38)
        } else {
            Text(String(app.name.prefix(1)))
                .font(.headline)
                .frame(width: 38, height: 38)
                .background(Color.white.opacity(0.12), in: RoundedRectangle(cornerRadius: 9))
        }
    }
}
