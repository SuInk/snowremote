import SwiftUI

/// A computer window, full screen, to watch and operate.
struct StreamView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase
    @StateObject private var session: StreamSession
    @State private var typing = false
    @StateObject private var voice = VoiceInput()
    /// A second window shown below the first (split screen), and whether it's the one being
    /// operated (keys, typing, files go to the active pane).
    @State private var split: StreamSession?
    @State private var splitActive = false
    @State private var homeScreenHelp = false
    @State private var voiceToggleTick = 0
    /// What the bottom row has open above it (切换, 操作, 快捷键), or none.
    @State private var panel: StreamPanel?

    /// This window's app on its own: a link that opens straight into it.
    private var appLink: RemoteAppLink {
        let h = model.connection.host
        return RemoteAppLink(hostID: h.hostID, hostName: h.hostname, appID: session.target.app.id, appName: session.target.app.name)
    }

    private var active: StreamSession { splitActive ? (split ?? session) : session }

    /// Where speech goes: pure AI chat apps auto-submit; AI IDEs type immediately without an unsure
    /// dialog and let the user toggle one-tap auto-submit ("直发"); generic windows type only.
    private var voiceTarget: VoiceInput.Target {
        _ = voiceToggleTick
        let t = active.target
        if t.isDesktop {
            return .window(t.window.windowID, submit: false)
        }
        let app = model.snapshot?.apps.first(where: { $0.id == t.app.id }) ?? t.app
        let submit = VoiceInput.autoSubmit(for: app)
        let toggleApp = app.effectiveWindowVoice == "type" ? app.id : nil
        return .window(t.window.windowID, submit: submit, toggleAppID: toggleApp)
    }

    init(target: StreamTarget, model: AppModel) {
        _session = StateObject(wrappedValue: StreamSession(target: target, model: model))
    }

    var body: some View {
        VStack(spacing: 0) {
            if let host = model.snapshot?.host, PermissionBanner.needed(host) {
                PermissionBanner(host: host, compact: true)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 6)
            }
            pane(session, isActive: !splitActive)
            if let split {
                pane(split, isActive: splitActive)
            }
            if active.mode == .handheld, split == nil {
                TrackpadPanel(session: session)
                    .frame(maxHeight: 330)
                    .overlay { closesPanel }
            }
            // Bottom, four buttons: back, 切换 (where to), 操作 (everything else) and the keyboard. The
            // two in the middle open a panel over the picture. While typing, the row rides on the
            // keyboard and every key goes straight to the computer.
            Group {
                if voice.phase != .idle {
                    // Speaking to the window, in the row's place and as tall: a picture that changed
                    // height would have the computer reshape its window or screen.
                    VoiceBar(voice: voice, target: voiceTarget, pressEnter: { active.key("enter") }, onToggleAutoSubmit: { voiceToggleTick &+= 1 })
                        .frame(height: controlRowHeight + 12)
                } else {
                    StreamControls(session: session, active: active, voice: voice, typing: $typing, panel: $panel,
                                   status: connectionText, appLink: appLink, homeScreenHelp: $homeScreenHelp) {
                        splitMenu
                    } back: {
                        backButton
                    }
                }
            }
            .background { DirectTyping(session: active, active: $typing).frame(width: 1, height: 1).opacity(0.01) }
        }
        .overlay(alignment: .top) {
            if let up = model.upload { UploadCapsule(upload: up).padding(.top, 52) }
            else if let n = model.clipNotice { ClipCapsule(text: n).padding(.top, 52) }
        }
        .animation(.spring(response: 0.35), value: model.upload)
        .animation(.spring(response: 0.35), value: model.clipNotice)
        .background(Color.black)
        .preferredColorScheme(.dark) // the phone's own status bar above the picture, light on black
        .sheet(isPresented: $model.unlockSheet) { UnlockSheet() }
        .sheet(isPresented: $homeScreenHelp) {
            HomeScreenHelp(link: appLink, icon: model.icons[session.target.app.id])
                .presentationDetents([.medium, .large])
        }
        .preferredColorScheme(.dark)
        .modelPrompts(when: true)
        .onAppear {
            session.start()
        }
        .onDisappear {
            voice.cancel()
            split?.stop()
            session.stop()
        }
        .onChange(of: typing) { _, up in
            active.keyboardUp = up
            if up { panel = nil }
        }
        .onChange(of: splitActive) { _, _ in typing = false }
        .onChange(of: active.target.id) { _, _ in voice.cancel() } // what was said was for the other window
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
                voice.cancelRecording()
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
            if lockCovers {
                if !s.hasPicture, s.target.isDesktop { backdrop }
            } else if !s.hasPicture || model.connection.phase != .connected { // no old picture passing for a live one
                waiting
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background { if s.target.isDesktop { backdrop } }
            }
            ZStack {
                if lockCovers {
                    ZStack {
                        Rectangle().fill(.ultraThinMaterial).environment(\.colorScheme, .dark)
                        Color.black.opacity(0.4)
                        lockCard.padding(32)
                    }
                    .contentShape(Rectangle())
                    .onTapGesture {} // not the picture's
                    .transition(.opacity)
                }
            }
            .animation(LockMotion.fading, value: lockCovers)
            if !lockCovers, s.arranging, s.hasPicture, model.connection.phase == .connected {
                // Takes the touches meant for the picture until the windows are where they go.
                ZStack {
                    Color.black.opacity(0.35)
                    HStack(spacing: 10) {
                        ProgressView().tint(.white)
                        Text("正在调整窗口…").font(.subheadline.weight(.medium)).foregroundStyle(.white)
                    }
                    .padding(.horizontal, 18).padding(.vertical, 12)
                    .background(.ultraThinMaterial, in: Capsule())
                }
                .contentShape(Rectangle())
                .onTapGesture {}
                .transition(.opacity)
                .accessibilityElement(children: .combine)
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
        .overlay { closesPanel }
        .simultaneousGesture(TapGesture().onEnded {
            // Touching a pane makes it the one keys and typing go to.
            if split != nil { splitActive = (s === split) }
        })
    }

    /// With 切换 or 操作 open, a tap on the picture closes it and doesn't reach the computer. 快捷键
    /// stays: one picks something on the picture, then a key for it.
    @ViewBuilder
    private var closesPanel: some View {
        if panel == .apps || panel == .actions {
            Color.clear.contentShape(Rectangle()).onTapGesture { panel = nil }
                .accessibilityLabel("收起菜单")
                .accessibilityAddTraits(.isButton)
        }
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
                            if w.minimized || w.otherSpace { model.focus(w) }
                            openSplit(StreamTarget(app: app, window: w))
                        } label: {
                            Text(w.title.isEmpty || w.title == app.name ? app.name : "\(app.name) · \(w.title)")
                        }
                    }
                }
            }
        } label: {
            PanelTile(symbol: split == nil ? "rectangle.split.1x2" : "rectangle.split.1x2.fill", name: "分屏", on: split != nil)
        }
        .glassButtonStyle()
        .accessibilityLabel("分屏")
    }

    private func openSplit(_ target: StreamTarget) {
        panel = nil
        split?.stop()
        let s = StreamSession(target: target, model: model, alongside: true)
        if s.mode == .handheld || s.mode == .rotate { s.mode = .columns } // half a screen: no trackpad, not turned
        split = s
        splitActive = true
        s.start()
        model.markSeen(window: target.window.windowID)
    }

    private func closeSplit() {
        panel = nil
        split?.stop()
        split = nil
        splitActive = false
    }

    private var backButton: some View {
        Button {
            dismiss()
        } label: {
            BarButton(symbol: "chevron.left", name: "返回")
        }
        .glassButtonStyle()
        .accessibilityLabel(session.mode == .reflow ? (session.target.isDesktop ? "返回并还原屏幕" : "返回并还原窗口") : "返回")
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

    /// The computer's own picture, out of focus, until its desktop comes.
    @ViewBuilder
    private var backdrop: some View {
        if let img = model.cardPicture(model.connection.host.hostID) {
            Color.clear
                .overlay { Image(uiImage: img).resizable().scaledToFill().blur(radius: 24, opaque: true).opacity(0.45) }
                .clipped()
                .allowsHitTesting(false)
        }
    }

    /// The computer is locked: the lock goes over the picture, and stays while it starts again.
    private var lockCovers: Bool {
        guard model.connection.phase == .connected, let host = model.snapshot?.host else { return false }
        return host.canUnlock && (host.screenLocked || model.lockOpening)
    }

    private var lockCard: some View {
        LockBanner(dark: true)
            .padding(20)
            .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 24, style: .continuous))
            .foregroundStyle(Color.white)
    }

    @ViewBuilder
    private var waiting: some View {
        let host = model.snapshot?.host
        VStack(spacing: 12) {
            if let host, host.screenLocked || model.lockOpening {
                lockCard
            } else if let host, !host.screenRecordingGranted {
                Image(systemName: "exclamationmark.shield.fill").font(.largeTitle).foregroundStyle(.orange)
                Text("电脑没有开启屏幕录制权限")
                Text("在电脑的「系统设置 › 隐私与安全性 › 屏幕录制」里打开 AnyRemote")
                    .font(.footnote).foregroundStyle(Color.secondary).multilineTextAlignment(.center)
            } else {
                ProgressView().controlSize(.large)
                Text(model.connection.phase == .connected ? "正在接收画面…" : "正在重新连接…")
            }
        }
        .foregroundStyle(Color.white)
        .padding(32)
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

/// What the bottom row has open above it.
enum StreamPanel: Hashable { case apps, actions, keys }

/// The bottom row is as tall with the keyboard's choices as with its buttons: nothing jumps.
private let controlRowHeight: CGFloat = 58

/// A button of the bottom row: a picture with its name under it.
private struct BarButton: View {
    let symbol: String
    let name: String
    var on = false

    var body: some View {
        VStack(spacing: 3) {
            Image(systemName: symbol).font(.system(size: 19, weight: .semibold)).frame(height: 25)
            Text(name).font(.system(size: 12, weight: .medium)).lineLimit(1)
        }
        .foregroundStyle(on ? Color.accentColor : .white)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .contentShape(Rectangle())
    }
}

private struct InBottomRowKey: EnvironmentKey { static let defaultValue = false }
private extension EnvironmentValues {
    /// A PanelTile added to the bottom row looks as its buttons do.
    var inBottomRow: Bool {
        get { self[InBottomRowKey.self] }
        set { self[InBottomRowKey.self] = newValue }
    }
}

/// A choice in a panel over the bottom row, lit when it is on.
private struct PanelTile: View {
    @Environment(\.inBottomRow) private var inBottomRow
    let symbol: String
    let name: String
    var on = false

    @ViewBuilder
    var body: some View {
        if inBottomRow { BarButton(symbol: symbol, name: name, on: on) } else { tile }
    }

    private var tile: some View {
        VStack(spacing: 6) {
            Image(systemName: symbol).font(.system(size: 20, weight: .semibold)).frame(height: 26)
            Text(name).font(.system(size: 12, weight: .medium)).lineLimit(1).minimumScaleFactor(0.8)
        }
        .foregroundStyle(.white)
        .padding(.horizontal, 4)
        .frame(maxWidth: .infinity)
        .frame(height: 70)
        .background(on ? Color.accentColor : Color.white.opacity(0.1), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .contentShape(Rectangle())
    }
}

/// Tiles (70 pt high) four to a row. More rows than fit over the picture scroll, the last one half
/// in sight to show that there are more.
struct PanelGrid<Tiles: View>: View {
    @Environment(\.verticalSizeClass) private var vertical
    let count: Int
    @ViewBuilder var tiles: Tiles

    /// The grid's height when it has to scroll, or nil when all of its rows fit.
    static func scrollHeight(count: Int, compact: Bool) -> CGFloat? {
        let fit = compact ? 1 : 3
        let rows = (count + 3) / 4
        return rows > fit ? CGFloat(fit) * 78 + 35 : nil
    }

    var body: some View {
        if let height = Self.scrollHeight(count: count, compact: vertical == .compact) {
            ScrollView { grid }
                .scrollIndicatorsFlash(onAppear: true)
                .frame(height: height)
                .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
        } else {
            grid
        }
    }

    private var grid: some View {
        LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 8), count: 4), spacing: 8) { tiles }
    }
}

/// The bottom of a remote screen: 返回, 切换 (apps, windows and desktops), 操作 (the mouse, talking,
/// files, split screen, and how the picture shows) and 键盘 (typing, and 快捷键 beside it), until
/// edited (编辑布局, in 操作).
/// Panels lie over the picture: its size, which the computer shapes its screen by, stays.
private struct StreamControls<Split: View, Back: View>: View {
    @EnvironmentObject private var model: AppModel
    @ObservedObject var session: StreamSession
    @ObservedObject var active: StreamSession
    @ObservedObject var voice: VoiceInput
    @Binding var typing: Bool
    @Binding var panel: StreamPanel?
    let status: String
    let appLink: RemoteAppLink
    @Binding var homeScreenHelp: Bool
    @State private var switching = false
    /// The row as edited (StreamBarLayout), and its editor.
    @AppStorage(StreamBarLayout.key) private var savedBar = ""
    @State private var editing = false
    @ViewBuilder var split: Split
    @ViewBuilder var back: Back

    private let keys: [(String, String, [String])] = [
        ("⌘C", "c", ["cmd"]), ("⌘V", "v", ["cmd"]), ("⌘Z", "z", ["cmd"]), ("⌘A", "a", ["cmd"]),
        ("⌘K", "k", ["cmd"]), ("⌘Tab", "tab", ["cmd"]), ("^C", "c", ["ctrl"]), ("⌘↩\u{FE0E}", "enter", ["cmd"]),
        ("esc", "escape", []), ("tab", "tab", []), ("⌫", "backspace", []), ("↩\u{FE0E}", "enter", []),
        ("←", "left", []), ("↑", "up", []), ("↓", "down", []), ("→", "right", []),
    ]

    private let columns = Array(repeating: GridItem(.flexible(), spacing: 8), count: 4)

    var body: some View {
        HStack(spacing: 0) {
            if typing || panel == .keys {
                keyboardTab("打字", on: typing) {
                    panel = nil
                    typing = true
                }
                keyboardTab("快捷键", on: !typing) {
                    panel = .keys
                    typing = false
                }
                keyboardTab("收起", on: false) {
                    panel = nil
                    typing = false
                }
            } else {
                // Side by side; with more added than fit, swiped through beside 返回.
                let shown = shownItems
                Group {
                    if shown.count <= 5 {
                        back
                        ForEach(shown) { item($0) }
                    } else {
                        back.frame(width: 58)
                        ScrollView(.horizontal, showsIndicators: false) {
                            HStack(spacing: 0) { ForEach(shown) { item($0).frame(width: 64) } }
                        }
                    }
                }
                .environment(\.inBottomRow, true)
            }
        }
        .padding(.horizontal, 6)
        .frame(height: controlRowHeight)
        .environment(\.inGlassBar, true)
        .barGlass(Capsule())
        .padding(.horizontal, 8)
        .padding(.vertical, 6)
        .overlay(alignment: .bottom) {
            if let panel {
                VStack(alignment: .leading, spacing: 8) {
                    switch panel {
                    case .apps: apps
                    case .actions: actions
                    case .keys: keyGrid
                    }
                }
                .padding(12)
                .environment(\.inGlassBar, true)
                .background(Color.black.opacity(0.55), in: RoundedRectangle(cornerRadius: 28, style: .continuous))
                .barGlass(RoundedRectangle(cornerRadius: 28, style: .continuous))
                .padding(.horizontal, 8)
                .fixedSize(horizontal: false, vertical: true)
                .offset(y: -(controlRowHeight + 14))
                .transition(.opacity)
            }
        }
        .animation(.easeOut(duration: 0.15), value: panel)
        .sheet(isPresented: $switching) { SwitcherSheet(current: session.target) }
        .sheet(isPresented: $editing) { StreamBarEditor() }
    }

    private func tick() { UIImpactFeedbackGenerator(style: .light).impactOccurred() }

    private func bar(_ p: StreamPanel, _ symbol: String, _ name: String) -> some View {
        Button {
            tick()
            panel = panel == p ? nil : p
        } label: {
            BarButton(symbol: symbol, name: name, on: panel == p)
        }
        .glassButtonStyle()
        .accessibilityLabel(name)
        .accessibilityAddTraits(panel == p ? .isSelected : [])
    }

    private func keyboardTab(_ name: String, on: Bool, action: @escaping () -> Void) -> some View {
        Button {
            tick()
            action()
        } label: {
            Text(name)
                .font(.system(size: 16, weight: .semibold))
                .foregroundStyle(on ? Color.accentColor : .white)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .contentShape(Rectangle())
        }
        .glassButtonStyle()
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    private func tile(_ symbol: String, _ name: String, on: Bool = false, action: @escaping () -> Void) -> some View {
        Button {
            tick()
            action()
        } label: {
            PanelTile(symbol: symbol, name: name, on: on)
        }
        .glassButtonStyle()
        .accessibilityLabel(name)
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    private func heading(_ name: String) -> some View {
        Text(name).font(.footnote).foregroundStyle(Color.white.opacity(0.7)).padding(.leading, 4)
    }

    // 切换: the computer's open apps, its screens and its desktops. On the desktop an app comes to
    // the front; on a window, the picture switches to the app's window. Long-press for one window.
    @ViewBuilder
    private var apps: some View {
        let current = session.target
        let displays = model.screens(model.snapshot?.displays ?? [])
        // Every open app; those not open are in 搜索全部, first so that it is there without scrolling.
        let open = (model.snapshot?.apps ?? []).filter { !$0.windows.isEmpty }
        PanelGrid(count: open.count + 1) {
            tile("magnifyingglass", "搜索全部") {
                panel = nil
                switching = true
            }
            ForEach(open) { appTile($0) }
        }
        if displays.count > 1 {
            // Several screens: one each, the one shown lit; from a window, each opens it.
            LazyVGrid(columns: columns, spacing: 8) {
                ForEach(displays) { d in
                    let on = current.isDesktop && current.window.windowID == d.displayID
                    tile(d.main ? "display" : "display.2", d.name, on: on) {
                        panel = nil
                        if !on { model.streaming = .desktop(d) }
                    }
                    .accessibilityLabel("看屏幕 \(model.displayLabel(d, in: displays))")
                }
            }
        } else if !current.isDesktop, let d = model.preferredDisplay(model.snapshot?.displays ?? []) {
            tile("display", "整个桌面") {
                panel = nil
                model.streaming = .desktop(d)
            }
        }
        if current.isDesktop, model.snapshot?.host.spaces == true {
            HStack(spacing: 8) {
                // These two stay open: one may go several desktops along.
                tile("chevron.left.square", "左桌面") { model.switchSpace(-1) }.accessibilityLabel("切到左边的桌面")
                tile("rectangle.3.group", "所有窗口") {
                    panel = nil
                    model.switchSpace(0)
                }
                tile("chevron.right.square", "右桌面") { model.switchSpace(1) }.accessibilityLabel("切到右边的桌面")
            }
        }
    }

    private func appTile(_ app: AppEntry) -> some View {
        let current = session.target
        let on = !current.isDesktop && app.id == current.app.id
        return Button {
            tick()
            guard let w = app.windows.first else { return }
            go(app, w)
        } label: {
            VStack(spacing: 4) {
                appIcon(app)
                Text(app.name).font(.system(size: 12, weight: .medium)).lineLimit(1)
            }
            .foregroundStyle(.white)
            .padding(.horizontal, 4)
            .frame(maxWidth: .infinity)
            .frame(height: 70)
            .background(on ? Color.accentColor : Color.white.opacity(0.1), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(current.isDesktop ? "切换到 \(app.name)" : "看 \(app.name)")
        .accessibilityAddTraits(on ? .isSelected : [])
        .contextMenu {
            ForEach(app.windows, id: \.windowID) { w in
                Button(w.title.isEmpty ? app.name : w.title) { go(app, w) }
            }
        }
    }

    private func go(_ app: AppEntry, _ w: WindowInfo) {
        panel = nil
        if session.target.isDesktop {
            model.focus(w)
        } else if w.windowID != session.target.window.windowID {
            model.show(app, w)
        }
    }

    @ViewBuilder
    private func appIcon(_ app: AppEntry) -> some View {
        Group {
            if let img = model.icons[app.id] {
                Image(uiImage: img).resizable().scaledToFit()
            } else {
                Text(String(app.name.prefix(1)))
                    .font(.headline)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(Color.white.opacity(0.12), in: RoundedRectangle(cornerRadius: 8))
            }
        }
        .frame(width: 34, height: 34)
    }

    // 操作: what one does (the mouse, talking, files, split screen), then how the picture shows.
    @ViewBuilder
    private var actions: some View {
        heading("动作")
        LazyVGrid(columns: columns, spacing: 8) {
            ForEach([StreamBarItem.mouse, .voice, .files, .split, .home].filter(available)) { item($0) }
        }
        HStack {
            heading("画面")
            Spacer()
            // How the connection is.
            Text(status).font(.caption2.monospacedDigit()).foregroundStyle(Color.white.opacity(0.7)).lineLimit(1).padding(.trailing, 4)
        }
        LazyVGrid(columns: columns, spacing: 8) {
            ForEach([StreamBarItem.display, .quality, .sound, .privacy, .share].filter(available)) { item($0) }
        }
        Button {
            tick()
            panel = nil // the row shows what is changed
            editing = true
        } label: {
            Label("编辑布局", systemImage: "slider.horizontal.3")
                .font(.system(size: 15, weight: .medium))
                .foregroundStyle(.white)
                .frame(maxWidth: .infinity)
                .frame(height: 48)
                .background(Color.white.opacity(0.1), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                .contentShape(Rectangle())
        }
        .glassButtonStyle()
    }

    /// The row's buttons as edited, less those with nothing to do here.
    private var shownItems: [StreamBarItem] { StreamBarLayout(saved: savedBar).visible.filter(available) }

    private func available(_ item: StreamBarItem) -> Bool {
        switch item {
        case .mouse, .privacy: return session.target.isDesktop
        case .rightClick: return session.target.isDesktop && session.pointer // where the cursor is
        case .home, .share: return !session.target.isDesktop
        case .voice: return model.snapshot?.host.windowVoice == true
        default: return true
        }
    }

    /// One button, in 操作 or, looking like the row's others, in the bottom row.
    @ViewBuilder
    private func item(_ item: StreamBarItem) -> some View {
        switch item {
        case .apps: bar(.apps, item.symbol, item.title)
        case .actions: bar(.actions, item.symbol, item.title)
        case .keys: bar(.keys, item.symbol, item.title)
        case .keyboard:
            tile(item.symbol, item.title) {
                panel = nil
                typing = true
            }
            .accessibilityLabel("打字")
        case .mouse:
            // Lit, a cursor moved like a trackpad; off, taps go where the finger is.
            tile(item.symbol, item.title, on: session.pointer) { session.pointer.toggle() }
                .accessibilityHint(session.pointer ? "单指移动，轻点点击，双指滚动，长按拖动" : "点哪里就点哪里，长按右键")
        case .voice:
            tile(item.symbol, item.title) {
                panel = nil
                voice.start(model)
            }
        case .files:
            AttachMenu(tile: AnyView(PanelTile(symbol: item.symbol, name: item.title))) {
                model.send(files: $0, pasteInto: active.target.window.windowID)
                panel = nil
            }
        case .split: split
        case .home:
            tile(item.symbol, item.title) {
                panel = nil
                homeScreenHelp = true
            }
        case .display:
            Menu {
                Picker("显示方式", selection: $session.mode) {
                    ForEach(PortraitMode.allCases) { Label($0.title(desktop: session.target.isDesktop), systemImage: $0.symbol).tag($0) }
                }
            } label: {
                PanelTile(symbol: session.mode.symbol, name: session.mode.title(desktop: session.target.isDesktop))
            }
            .glassButtonStyle()
            .accessibilityLabel("显示方式 \(session.mode.title(desktop: session.target.isDesktop))")
        case .quality:
            Menu {
                Picker("画质", selection: $session.quality) {
                    ForEach(StreamQuality.allCases) { Text($0.title).tag($0) }
                }
            } label: {
                PanelTile(symbol: item.symbol, name: "画质 \(session.quality.title)")
            }
            .glassButtonStyle()
            .accessibilityLabel("画质 \(session.quality.title)")
        case .sound:
            tile(model.soundOn ? "speaker.wave.2" : "speaker.slash", item.title, on: model.soundOn) { model.soundOn.toggle() }
        case .privacy:
            tile(session.privacy ? "eye.slash" : "eye", item.title, on: session.privacy) { session.privacy.toggle() }
        case .share:
            ShareLink(item: appLink.url) { PanelTile(symbol: item.symbol, name: item.title) }
                .glassButtonStyle()
                .accessibilityLabel("分享直达链接")
        case .paste:
            VStack(spacing: 3) {
                PasteToComputerButton(compact: true) { active.key("v", modifiers: ["cmd"]) }.frame(height: 25)
                Text(item.title).font(.system(size: 12, weight: .medium)).foregroundStyle(.white).accessibilityHidden(true)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        case .enter: tile(item.symbol, item.title) { active.key("enter") }
        case .rightClick: tile(item.symbol, item.title) { session.click(at: session.cursor, button: 1) }
        }
    }

    // 快捷键: every key at once, none to swipe for.
    @ViewBuilder
    private var keyGrid: some View {
        LazyVGrid(columns: columns, spacing: 8) {
            ForEach(keys.indices, id: \.self) { i in
                let k = keys[i]
                Button {
                    tick()
                    active.key(k.1, modifiers: k.2)
                } label: {
                    Text(k.0)
                        .font(.system(size: 17, weight: .semibold, design: .rounded))
                        .foregroundStyle(.white)
                        .frame(maxWidth: .infinity)
                        .frame(height: 48)
                        .background(Color.white.opacity(0.1), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        // The phone's copied text, onto the computer's clipboard and pasted into the window.
        PasteToComputerButton { active.key("v", modifiers: ["cmd"]) }
            .frame(maxWidth: .infinity)
    }
}


private extension View {
    /// The control row's one glass capsule, and its panels'.
    @ViewBuilder
    func barGlass(_ shape: some Shape) -> some View {
        if #available(iOS 26.0, *) {
            glassEffect(.regular, in: shape)
        } else {
            background(.ultraThinMaterial, in: shape)
        }
    }
}
