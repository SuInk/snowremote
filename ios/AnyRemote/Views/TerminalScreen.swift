import Mobilecore
import PhotosUI
import SwiftTerm
import SwiftUI
import UIKit

/// Visual palette for SnowRemote's terminal (shared by computer terminals and SSH servers).
enum TerminalTheme {
    static let backgroundUI = UIColor(red: 14 / 255, green: 16 / 255, blue: 20 / 255, alpha: 1)
    static let background = SwiftUI.Color(red: 14 / 255, green: 16 / 255, blue: 20 / 255)
    static let chrome = SwiftUI.Color(red: 21 / 255, green: 24 / 255, blue: 30 / 255)
    static let foregroundUI = UIColor(red: 230 / 255, green: 234 / 255, blue: 240 / 255, alpha: 1)
    static let caretUI = UIColor(red: 122 / 255, green: 162 / 255, blue: 247 / 255, alpha: 1)

    /// Modern low-glare 16-color ANSI palette (inspired by Ghostty / Tokyo Night).
    static let ansiPalette: [SwiftTerm.Color] = [
        // Normal 0..7
        ansi(0x24283B), ansi(0xF7768E), ansi(0x9ECE6A), ansi(0xE0AF68),
        ansi(0x7AA2F7), ansi(0xBB9AF7), ansi(0x7DCFFF), ansi(0xC0CAF5),
        // Bright 8..15
        ansi(0x565F89), ansi(0xFF899D), ansi(0xB9F27C), ansi(0xFFCC7A),
        ansi(0x8DB6FF), ansi(0xCCA8FF), ansi(0x9CE0FF), ansi(0xEDF1FA),
    ]

    private static func ansi(_ hex: UInt32) -> SwiftTerm.Color {
        let r = UInt16((hex >> 16) & 0xFF) * 257
        let g = UInt16((hex >> 8) & 0xFF) * 257
        let b = UInt16(hex & 0xFF) * 257
        return SwiftTerm.Color(red: r, green: g, blue: b)
    }
}

/// The size of a terminal's text, for the computer's terminals and SSH servers alike.
enum TerminalFont: Int, CaseIterable, Identifiable {
    case small = 11, medium = 13, large = 15, extraLarge = 17

    static let key = "terminalFontSize"
    static func from(_ raw: Int) -> TerminalFont {
        if raw == 16 { return .large }
        return TerminalFont(rawValue: raw) ?? .medium
    }
    static var saved: TerminalFont { from(UserDefaults.standard.integer(forKey: key)) }

    var id: Int { rawValue }
    var title: String {
        switch self {
        case .small: return "小（11pt）"
        case .medium: return "中（13pt）"
        case .large: return "大（15pt）"
        case .extraLarge: return "特大（17pt）"
        }
    }
    /// Not textformat.size: in Chinese that one is drawn as 大小, over the same word.
    var symbol: String {
        switch self {
        case .small: return "minus.magnifyingglass"
        case .medium: return "1.magnifyingglass"
        case .large, .extraLarge: return "plus.magnifyingglass"
        }
    }
    var font: UIFont { .monospacedSystemFont(ofSize: CGFloat(rawValue), weight: .regular) }

    /// Estimated terminal size for the phone screen before a TerminalView is laid out.
    /// Kept 1 column conservative so zsh's initial PROMPT_SP spaces never wrap onto a second line.
    @MainActor
    static func estimatedOpeningSize(font: UIFont = TerminalFont.saved.font) -> (cols: Int, rows: Int) {
        let screen = (UIApplication.shared.connectedScenes
            .compactMap { $0 as? UIWindowScene }
            .first { $0.activationState == .foregroundActive }?.screen ?? UIScreen.main).bounds
        let usableWidth = max(160, screen.width - 20)
        let charWidth = max(4, ("W" as NSString).size(withAttributes: [.font: font]).width)
        let lineHeight = max(10, font.lineHeight)
        let cols = max(20, Int(floor(usableWidth / charWidth)) - 1)
        let rows = max(12, Int(floor((screen.height * 0.45) / lineHeight)))
        return (cols, rows)
    }
}

/// The computer's terminals as tabs: a name each, numbered where several are called the same.
struct TerminalTab: Identifiable, Equatable {
    let session: TermSession
    let name: String
    var id: String { session.sessionID }

    /// The running ones, and the open one even when it has ended.
    static func all(_ sessions: [TermSession], open: TermSession) -> [TerminalTab] {
        var shown = sessions.filter { $0.running || $0.sessionID == open.sessionID }
        if !shown.contains(open) { shown.append(open) }
        func title(_ s: TermSession) -> String { s.title.isEmpty ? "终端" : s.title }
        let counts = Dictionary(grouping: shown, by: title).mapValues(\.count)
        var seen: [String: Int] = [:]
        return shown.map { s in
            let t = title(s)
            seen[t, default: 0] += 1
            return TerminalTab(session: s, name: counts[t]! > 1 ? "\(t) \(seen[t]!)" : t)
        }
    }

    /// Where to go when one is ended: the one after it, else the one before, else nowhere.
    static func after(ending id: String, in tabs: [TerminalTab]) -> TermSession? {
        guard let i = tabs.firstIndex(where: { $0.id == id }) else { return nil }
        if i + 1 < tabs.count { return tabs[i + 1].session }
        return i > 0 ? tabs[i - 1].session : nil
    }
}

/// One of the computer's terminals: compact top bar (back, tabs, +, ⋯ menu) and a single unified
/// key bar at the bottom, maximizing vertical space for terminal output.
struct TerminalScreen: View {
    @EnvironmentObject private var model: AppModel
    let session: TermSession
    @StateObject private var voice = VoiceInput()
    @StateObject private var remote = TerminalRemote()
    @Environment(\.scenePhase) private var scenePhase
    @AppStorage(TerminalFont.key) private var fontSize = TerminalFont.medium.rawValue
    /// The phone's keyboard is on screen.
    @State private var typing = false
    @State private var creating = false
    @State private var ending = false
    @State private var photos: [PhotosPickerItem] = []
    @State private var pickingPhotos = false
    @State private var pickingFiles = false
    @State private var resumeTypingAfterPicker = false

    /// The session as the computer last told it (session is as it was when opened).
    private var live: TermSession? { model.snapshot?.sessions.first { $0.sessionID == session.sessionID } }

    /// The computer says the program in it ended.
    private var ended: Bool { !(live?.running ?? true) }

    private var tabs: [TerminalTab] { TerminalTab.all(model.snapshot?.sessions ?? [], open: live ?? session) }

    var body: some View {
        VStack(spacing: 0) {
            tabBar
            Rectangle().fill(Color.white.opacity(0.08)).frame(height: 0.5)
            TerminalHost(session: session, core: model.core, remote: remote, font: TerminalFont.from(fontSize)) {
                leave()
            }
            .id(session.sessionID)
            .padding(.horizontal, 10)
            .padding(.top, 4)
            .overlay(alignment: .bottom) { if ended { endedNote } }
            bottom
        }
        .background(TerminalTheme.background)
        .toolbar(.hidden, for: .navigationBar)
        .toolbar(.hidden, for: .tabBar)
        .toolbarColorScheme(.dark, for: .navigationBar)
        .environment(\.colorScheme, .dark)
        .overlay(alignment: .top) {
            if let up = model.upload { UploadCapsule(upload: up).padding(.top, 48) }
        }
        .sheet(isPresented: $creating) { NewTerminalSheet() }
        .photosPicker(isPresented: $pickingPhotos, selection: $photos, maxSelectionCount: 10, matching: .any(of: [.images, .videos]))
        .fileImporter(isPresented: $pickingFiles, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
            if case .success(let urls) = result { sendFiles(urls) }
        }
        .onChange(of: photos) { _, items in
            guard !items.isEmpty else { return }
            photos = []
            Task {
                var urls: [URL] = []
                for item in items {
                    if let f = try? await item.loadTransferable(type: PickedFile.self) { urls.append(f.url) }
                }
                sendFiles(urls)
            }
        }
        .onChange(of: pickingPhotos || pickingFiles) { _, picking in
            guard !picking, resumeTypingAfterPicker else { return }
            resumeTypingAfterPicker = false
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.35) {
                remote.keyboard(true)
            }
        }
        .endTerminalConfirmation($ending, name: name) { end() }
        .onDisappear { voice.cancelRecording() }
        .onChange(of: session.sessionID) { _, _ in
            voice.cancel() // what was said was for the other terminal
            remote.control = false
        }
        .onChange(of: scenePhase) { _, p in if p == .background { voice.cancelRecording() } }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { _ in
            typing = true
        }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { _ in typing = false }
    }

    private var name: String { tabs.first { $0.id == session.sessionID }?.name ?? "终端" }

    private func tick() { UIImpactFeedbackGenerator(style: .light).impactOccurred() }

    private func sendFiles(_ urls: [URL]) {
        guard !urls.isEmpty else { return }
        let to = session.sessionID
        model.send(files: urls, pasteInto: nil) { paths in
            let text = paths.map { "'" + $0.replacingOccurrences(of: "'", with: "'\\''") + "'" }.joined(separator: " ")
            if !text.isEmpty, remote.sessionID == to { remote.send(text + " ") }
        }
    }

    private func leave() {
        remote.keyboard(false)
        model.terminalPath = []
    }

    private func go(_ s: TermSession) {
        guard s.sessionID != session.sessionID else { return }
        remote.keyboardNext = typing // up stays up
        withoutAnimation { model.terminalPath = [s] }
    }

    private func end() {
        let next = TerminalTab.after(ending: session.sessionID, in: tabs)
        if let next { go(next) }
        model.killTerminal(session)
    }

    private func withoutAnimation(_ change: () -> Void) {
        var t = Transaction()
        t.disablesAnimations = true
        withTransaction(t, change)
    }

    // MARK: Top Bar

    private var tabBar: some View {
        HStack(spacing: 4) {
            Button {
                tick()
                leave()
            } label: {
                Image(systemName: "chevron.left")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(.white.opacity(0.85))
                    .frame(width: 36, height: 36)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("返回")

            ScrollViewReader { proxy in
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(tabs) { tab($0).id($0.id) }
                    }
                    .padding(.horizontal, 2)
                }
                .onAppear { proxy.scrollTo(session.sessionID) }
                .onChange(of: session.sessionID) { _, id in withAnimation { proxy.scrollTo(id) } }
            }

            Button {
                tick()
                remote.keyboard(false)
                creating = true
            } label: {
                Image(systemName: "plus")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(.white.opacity(0.85))
                    .frame(width: 34, height: 36)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("新建终端")

            moreMenu
        }
        .padding(.horizontal, 6)
        .frame(height: 44)
        .background(TerminalTheme.background)
    }

    private var moreMenu: some View {
        Menu {
            Button { remote.view?.paste(nil) } label: {
                Label("粘贴", systemImage: "doc.on.clipboard")
            }
            Menu {
                Button {
                    if typing { resumeTypingAfterPicker = true; remote.keyboard(false) }
                    pickingPhotos = true
                } label: { Label("照片或视频", systemImage: "photo.on.rectangle") }
                Button {
                    if typing { resumeTypingAfterPicker = true; remote.keyboard(false) }
                    pickingFiles = true
                } label: { Label("文件", systemImage: "doc") }
            } label: {
                Label("传文件", systemImage: "paperclip")
            }
            Toggle(isOn: $remote.mouse) {
                Label("触摸点击", systemImage: "hand.draw")
            }
            Menu {
                if remote.cols > 0 {
                    Text("当前一行 \(remote.cols) 个字符")
                }
                ForEach(TerminalFont.allCases) { f in
                    Button {
                        fontSize = f.rawValue
                    } label: {
                        if TerminalFont.from(fontSize) == f {
                            Label(f.title, systemImage: "checkmark")
                        } else {
                            Text(f.title)
                        }
                    }
                }
            } label: {
                Label("字号", systemImage: "textformat.size")
            }
            if let d = model.preferredDisplay(model.snapshot?.displays ?? []) {
                Divider()
                Button {
                    remote.keyboard(false)
                    model.streaming = .desktop(d)
                } label: {
                    Label("看整个桌面", systemImage: "display")
                }
            }
            Divider()
            Button(role: .destructive) {
                if ended { end() } else { ending = true }
            } label: {
                Label("结束终端", systemImage: "xmark.circle")
            }
        } label: {
            Image(systemName: "ellipsis")
                .font(.system(size: 16, weight: .semibold))
                .foregroundStyle(.white.opacity(0.85))
                .frame(width: 34, height: 36)
                .contentShape(Rectangle())
        }
        .accessibilityLabel("终端选项")
    }

    private func tab(_ t: TerminalTab) -> some View {
        let on = t.id == session.sessionID
        let status = model.status(of: t.session)
        return Button {
            tick()
            go(t.session)
        } label: {
            HStack(spacing: 5) {
                if let status { Circle().fill(status.color).frame(width: 6, height: 6) }
                Text(t.name).font(.system(size: 13, weight: on ? .semibold : .medium)).lineLimit(1)
            }
            .foregroundStyle(on ? .white : .white.opacity(0.55))
            .padding(.horizontal, 11)
            .frame(minWidth: 52, maxWidth: 160)
            .frame(height: 30)
            .background(
                RoundedRectangle(cornerRadius: 9, style: .continuous)
                    .fill(on ? Color.white.opacity(0.14) : Color.white.opacity(0.04))
            )
            .overlay(
                RoundedRectangle(cornerRadius: 9, style: .continuous)
                    .strokeBorder(Color.white.opacity(on ? 0.14 : 0), lineWidth: 0.5)
            )
            .contentShape(RoundedRectangle(cornerRadius: 9, style: .continuous))
        }
        .buttonStyle(.plain)
        .fixedSize(horizontal: true, vertical: false)
        .accessibilityLabel([t.name, status?.text ?? ""].filter { !$0.isEmpty }.joined(separator: "，"))
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    // MARK: Bottom

    private var canSpeak: Bool { live?.voice != nil && !ended }

    @ViewBuilder
    private var bottom: some View {
        if voice.phase != .idle, let live {
            VoiceBar(voice: voice, target: .agent(live))
        } else {
            keyRow
        }
    }

    private func speak() {
        voice.start(model)
    }

    /// Single unified bar of keys a phone keyboard lacks, plus voice and keyboard toggle on the right.
    private var keyRow: some View {
        VStack(spacing: 0) {
            Rectangle().fill(Color.white.opacity(0.08)).frame(height: 0.5)
            HStack(spacing: 0) {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 5) {
                        key("Esc") { remote.send("\u{1b}") }
                        key("Tab") { remote.send("\t") }
                        key("Ctrl", on: remote.control) { remote.control.toggle() }
                        arrow("arrow.left", "左", "D")
                        arrow("arrow.up", "上", "A")
                        arrow("arrow.down", "下", "B")
                        arrow("arrow.right", "右", "C")
                        key("↩\u{FE0E}", says: "回车") { remote.send("\r") }
                        key("^C", says: "Control C") { remote.send("\u{03}") }
                        ForEach(["|", "/", "-", "~", ":"], id: \.self) { c in key(c) { remote.type(c) } }
                        ForEach(Array(TerminalRemote.functionKeys.enumerated()), id: \.offset) { i, seq in
                            key("F\(i + 1)") { remote.send(seq) }
                        }
                    }
                    .padding(.horizontal, 8)
                }
                Rectangle().fill(Color.white.opacity(0.08)).frame(width: 0.5, height: 22)
                if canSpeak { pinned("mic.fill", "说话") { speak() } }
                pinned(typing ? "keyboard.chevron.compact.down" : "keyboard", typing ? "收起键盘" : "打开键盘") {
                    remote.keyboard(!typing)
                }
            }
            .frame(height: 42)
            .background(TerminalTheme.chrome)
        }
    }

    private func key(_ label: String, on: Bool = false, says: String? = nil, action: @escaping () -> Void) -> some View {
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

    /// An arrow: held, it goes on.
    private func arrow(_ symbol: String, _ name: String, _ code: String) -> some View {
        Button { remote.arrow(code) } label: {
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

    private func pinned(_ symbol: String, _ name: String, action: @escaping () -> Void) -> some View {
        Button {
            tick()
            action()
        } label: {
            Image(systemName: symbol)
                .font(.system(size: 16, weight: .medium))
                .foregroundStyle(.white.opacity(0.88))
                .frame(width: 42, height: 42)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(name)
    }

    private var endedNote: some View {
        Label("该终端会话已结束", systemImage: "info.circle")
            .font(.footnote.weight(.medium))
            .foregroundStyle(.white)
            .padding(.horizontal, 14).padding(.vertical, 8)
            .background(.ultraThinMaterial, in: Capsule())
            .padding(.bottom, 14)
    }
}

/// The open terminal, for the buttons around it.
final class TerminalRemote: ObservableObject {
    fileprivate(set) weak var view: TerminalView?
    fileprivate(set) var sessionID = ""
    /// Ctrl, for the next key.
    @Published var control = false { didSet { if view?.controlModifier != control { view?.controlModifier = control } } }
    /// Taps go to a program in it that takes a mouse.
    @Published var mouse = true { didSet { view?.allowMouseReporting = mouse } }
    @Published fileprivate(set) var cols = 0
    /// Whether the next terminal shown comes up with the keyboard.
    var keyboardNext = true

    static let functionKeys = ["\u{1b}OP", "\u{1b}OQ", "\u{1b}OR", "\u{1b}OS", "\u{1b}[15~", "\u{1b}[17~",
                               "\u{1b}[18~", "\u{1b}[19~", "\u{1b}[20~", "\u{1b}[21~", "\u{1b}[23~", "\u{1b}[24~"]

    func keyboard(_ up: Bool) {
        if up { _ = view?.becomeFirstResponder() } else { _ = view?.resignFirstResponder() }
    }

    func send(_ s: String) {
        control = false
        view?.send(txt: s)
    }

    /// Typed as on the keyboard: Ctrl, when on, applies.
    func type(_ s: String) { view?.insertText(s) }

    func arrow(_ code: String) {
        guard let view else { return }
        send((view.getTerminal().applicationCursor ? "\u{1b}O" : "\u{1b}[") + code)
    }
}

extension TerminalView {
    /// Not narrower than any real screen, as the view is before it is laid out: text shown in it
    /// then stays broken every couple of letters, and so does what a shell told that size prints.
    static func laidOut(cols: Int) -> Bool { cols >= 20 }

    /// Its size to open a terminal with: a common one until it has its own (sizeChanged tells it).
    var openingSize: (cols: Int, rows: Int) {
        let t = getTerminal()
        return Self.laidOut(cols: t.cols) ? (t.cols, max(t.rows, 5)) : (80, 24)
    }

    /// The app's terminal: SwiftTerm with charcoal dark theme, modern ANSI palette, Option as Meta.
    /// Shared by the computer's terminals and SSH servers.
    static func anyRemote(delegate: TerminalViewDelegate) -> TerminalView {
        let tv = TerminalView(frame: .zero, font: TerminalFont.saved.font)
        tv.nativeBackgroundColor = TerminalTheme.backgroundUI
        tv.nativeForegroundColor = TerminalTheme.foregroundUI
        tv.caretColor = TerminalTheme.caretUI
        tv.caretTextColor = TerminalTheme.backgroundUI
        tv.keyboardAppearance = .dark
        tv.installColors(TerminalTheme.ansiPalette)
        tv.optionAsMetaKey = true
        tv.terminalDelegate = delegate
        return tv
    }
}

private struct TerminalHost: UIViewRepresentable {
    let session: TermSession
    let core: MobilecoreCore?
    let remote: TerminalRemote
    let font: TerminalFont
    let back: () -> Void

    func makeCoordinator() -> Coordinator { Coordinator(core: core, remote: remote, back: back) }

    func makeUIView(context: Context) -> TerminalView {
        let c = context.coordinator
        let tv = TerminalView.anyRemote(delegate: c)
        tv.inputAccessoryView = nil // the screen has its own row of keys
        tv.allowMouseReporting = remote.mouse
        c.view = tv
        remote.view = tv
        remote.sessionID = session.sessionID
        c.watchControl()
        // The page has no navigation bar, which takes the swipe back with it.
        let edge = UIScreenEdgePanGestureRecognizer(target: c, action: #selector(Coordinator.swipedBack))
        edge.edges = .left
        tv.addGestureRecognizer(edge)
        tv.panGestureRecognizer.require(toFail: edge)
        c.openWhenLaidOut(session.sessionID)
        if remote.keyboardNext { DispatchQueue.main.async { _ = tv.becomeFirstResponder() } }
        return tv
    }

    func updateUIView(_ tv: TerminalView, context: Context) {
        if tv.font.pointSize != CGFloat(font.rawValue) { tv.font = font.font }
    }

    static func dismantleUIView(_ tv: TerminalView, coordinator: Coordinator) {
        coordinator.close()
    }

    final class Coordinator: NSObject, TerminalViewDelegate, MobilecoreTermSinkProtocol {
        weak var view: TerminalView?
        let core: MobilecoreCore?
        private let remote: TerminalRemote
        private let back: () -> Void
        private var watching: NSObjectProtocol?
        /// The core has one terminal open at a time. Going from one tab to another, SwiftUI makes the
        /// new one before it takes the old one down: only the one opened last closes, types and resizes.
        private static weak var holder: Coordinator?
        private var holds: Bool { Self.holder === self }

        init(core: MobilecoreCore?, remote: TerminalRemote, back: @escaping () -> Void) {
            self.core = core
            self.remote = remote
            self.back = back
        }

        deinit { if let watching { NotificationCenter.default.removeObserver(watching) } }

        /// Ctrl goes off by itself once a key was typed with it.
        func watchControl() {
            watching = NotificationCenter.default.addObserver(forName: .terminalViewControlModifierReset, object: view, queue: .main) { [weak remote] _ in
                if remote?.control == true { remote?.control = false }
            }
        }

        @objc func swipedBack(_ g: UIScreenEdgePanGestureRecognizer) {
            if g.state == .ended, g.translation(in: view).x > 60 { back() }
        }

        /// The terminal to open once the view has its size.
        private var waiting: String?

        func openWhenLaidOut(_ id: String) {
            guard let t = view?.getTerminal(), TerminalView.laidOut(cols: t.cols) else {
                waiting = id
                return
            }
            open(id, cols: t.cols, rows: max(t.rows, 5))
        }

        private func open(_ id: String, cols: Int, rows: Int) {
            guard let core else { return }
            do {
                Self.holder = self
                try core.openTerminal(id, cols: cols, rows: rows, sink: self)
            } catch {
                Self.holder = nil
                view?.feed(text: "\r\n无法打开终端：\(error.localizedDescription)\r\n")
            }
        }

        func close() {
            waiting = nil
            guard holds else { return }
            Self.holder = nil
            core?.closeTerminal()
        }

        // MARK: Go → screen

        func onOutput(_ data: Data?) {
            guard let data, !data.isEmpty else { return }
            let bytes = [UInt8](data)
            DispatchQueue.main.async { [weak self] in self?.view?.feed(byteArray: bytes[...]) }
        }

        func onClosed() {}

        // MARK: screen → Go

        func send(source: TerminalView, data: ArraySlice<UInt8>) {
            if holds { core?.terminalWrite(Data(data)) }
        }

        func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) {
            guard TerminalView.laidOut(cols: newCols) else { return }
            if let id = waiting {
                waiting = nil
                open(id, cols: newCols, rows: max(newRows, 5))
            } else if holds {
                core?.terminalResize(newCols, rows: newRows)
            } else {
                return
            }
            DispatchQueue.main.async { [remote] in if remote.cols != newCols { remote.cols = newCols } }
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
}
final class TerminalFrame: UIView {
    let terminal: TerminalView
    var onSize: (CGSize) -> Void = { _ in }
    /// Something is in front of it for now: the size stays.
    var hold = false { didSet { if hold != oldValue { setNeedsLayout() } } }
    private var size: CGSize
    private var up: CGFloat = 0
    private var settling = false
    private var following = false

    init(_ terminal: TerminalView, size: CGSize = .zero) {
        self.terminal = terminal
        self.size = size
        super.init(frame: .zero)
        clipsToBounds = true
        addSubview(terminal)
    }

    @available(*, unavailable) required init?(coder: NSCoder) { fatalError() }

    /// How far up a terminal goes, from where it is, so that the line typed in, with a few below it,
    /// is in sight.
    static func up(from now: CGFloat, row: Int, line: CGFloat, height: CGFloat, shown: CGFloat) -> CGFloat {
        let top = CGFloat(row) * line, bottom = top + 4 * line
        var up = now
        if bottom > up + shown { up = bottom - shown }
        if top < up { up = top }
        return min(max(up, 0), max(height - shown, 0))
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        if bounds.width != size.width { take() } else if bounds.height != size.height, !hold { settle() }
        place()
    }

    private func take() {
        size = bounds.size
        if size.width > 0 { onSize(size) }
    }

    /// The keyboard and the buttons under the terminal don't come and go at the same moment.
    private func settle() {
        guard !settling else { return }
        settling = true
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.3) { [weak self] in
            guard let self else { return }
            settling = false
            guard !hold, bounds.size != size else { return }
            take()
            place()
        }
    }

    private func place() {
        let rows = terminal.getTerminal().rows
        let line = rows > 0 ? terminal.getOptimalFrameSize().height / CGFloat(rows) : 0
        up = Self.up(from: up, row: terminal.getTerminal().getCursorLocation().y, line: line, height: size.height, shown: bounds.height)
        let f = CGRect(x: 0, y: -up, width: size.width, height: size.height)
        if terminal.frame != f { terminal.frame = f }
    }

    /// Something was written: once it is all there, on to where the caret is.
    func follow() {
        guard bounds.height < size.height, !following else { return }
        following = true
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.1) { [weak self] in
            self?.following = false
            self?.place()
        }
    }
}

extension TerminalView {
    func showCaret() { (superview as? TerminalFrame)?.follow() }
}

