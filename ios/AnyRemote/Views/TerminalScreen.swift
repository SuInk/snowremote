import Mobilecore
import SwiftTerm
import SwiftUI
import UIKit

/// The size of a terminal's text, for the computer's terminals and SSH servers alike.
enum TerminalFont: Int, CaseIterable, Identifiable {
    case small = 11, medium = 13, large = 16

    static let key = "terminalFontSize"
    static var saved: TerminalFont { TerminalFont(rawValue: UserDefaults.standard.integer(forKey: key)) ?? .medium }

    var id: Int { rawValue }
    var title: String {
        switch self {
        case .small: return "小"
        case .medium: return "中"
        case .large: return "大"
        }
    }
    /// Not textformat.size: in Chinese that one is drawn as 大小, over the same word.
    var symbol: String {
        switch self {
        case .small: return "minus.magnifyingglass"
        case .medium: return "1.magnifyingglass"
        case .large: return "plus.magnifyingglass"
        }
    }
    var font: UIFont { .monospacedSystemFont(ofSize: CGFloat(rawValue), weight: .regular) }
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

/// One of the computer's terminals, laid out as a remote window is: the terminals as tabs on top, the
/// keys a phone lacks in a row, and 返回, 切换, 听写 (with an agent in it), 操作 and 键盘 at the bottom.
/// While typing, only the row of keys is left above the keyboard.
struct TerminalScreen: View {
    @EnvironmentObject private var model: AppModel
    let session: TermSession
    @StateObject private var voice = VoiceInput()
    @StateObject private var remote = TerminalRemote()
    @Environment(\.scenePhase) private var scenePhase
    @AppStorage(TerminalFont.key) private var fontSize = TerminalFont.medium.rawValue
    /// The phone's keyboard is on screen.
    @State private var typing = false
    @State private var panel: Panel?
    @State private var creating = false
    @State private var ending = false

    private enum Panel { case terminals, actions }

    /// The session as the computer last told it (session is as it was when opened).
    private var live: TermSession? { model.snapshot?.sessions.first { $0.sessionID == session.sessionID } }

    /// The computer says the program in it ended.
    private var ended: Bool { !(live?.running ?? true) }

    private var tabs: [TerminalTab] { TerminalTab.all(model.snapshot?.sessions ?? [], open: live ?? session) }

    private let columns = Array(repeating: GridItem(.flexible(), spacing: 8), count: 4)

    var body: some View {
        VStack(spacing: 0) {
            tabBar
            TerminalHost(session: session, core: model.core, remote: remote, font: TerminalFont(rawValue: fontSize) ?? .medium,
                         hold: typing || voice.phase != .idle) {
                leave()
            }
            .id(session.sessionID)
            .padding(.horizontal, 4)
            .overlay {
                if panel != nil {
                    // A tap beside the panel closes it.
                    Color.black.opacity(0.35).contentShape(Rectangle()).onTapGesture { panel = nil }
                        .accessibilityLabel("收起菜单")
                        .accessibilityAddTraits(.isButton)
                }
            }
            .overlay(alignment: .bottom) { if ended, panel == nil { endedNote } }
            .overlay(alignment: .bottom) { if let panel { panelView(panel) } }
            bottom
        }
        .background(Color.black)
        .toolbar(.hidden, for: .navigationBar)
        .toolbar(.hidden, for: .tabBar)
        .preferredColorScheme(.dark)
        .animation(.easeOut(duration: 0.15), value: panel)
        .overlay(alignment: .top) {
            if let up = model.upload { UploadCapsule(upload: up).padding(.top, 52) }
        }
        .sheet(isPresented: $creating) { NewTerminalSheet() }
        .endTerminalConfirmation($ending, name: name) { end() }
        .onDisappear { voice.cancelRecording() }
        .onChange(of: session.sessionID) { _, _ in
            panel = nil
            voice.cancel() // what was said was for the other terminal
            remote.control = false
        }
        .onChange(of: scenePhase) { _, p in if p == .background { voice.cancelRecording() } }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { _ in
            typing = true
            panel = nil
        }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { _ in typing = false }
    }

    private var name: String { tabs.first { $0.id == session.sessionID }?.name ?? "终端" }

    private func tick() { UIImpactFeedbackGenerator(style: .light).impactOccurred() }

    private func leave() {
        remote.keyboard(false)
        model.terminalPath = []
    }

    private func go(_ s: TermSession) {
        panel = nil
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

    // MARK: Tabs

    private var tabBar: some View {
        HStack(spacing: 6) {
            ScrollViewReader { proxy in
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(tabs) { tab($0).id($0.id) }
                    }
                    .padding(.leading, 10)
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
                    .font(.system(size: 17, weight: .semibold))
                    .foregroundStyle(.white)
                    .frame(width: 44, height: 40)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .padding(.trailing, 6)
            .accessibilityLabel("新建终端")
        }
        .frame(height: 48)
    }

    private func tab(_ t: TerminalTab) -> some View {
        let on = t.id == session.sessionID
        let status = model.status(of: t.session)
        return Button {
            tick()
            go(t.session)
        } label: {
            HStack(spacing: 6) {
                if let status { Circle().fill(status.color).frame(width: 7, height: 7) }
                Text(t.name).font(.system(size: 15, weight: on ? .semibold : .medium)).lineLimit(1)
            }
            .foregroundStyle(on ? .white : .white.opacity(0.7))
            .padding(.horizontal, 14)
            .frame(minWidth: 64, maxWidth: 180)
            .frame(height: 38)
            .background(on ? Color.white.opacity(0.24) : Color.white.opacity(0.08), in: Capsule())
            .contentShape(Capsule())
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
            if !typing {
                HStack(spacing: 0) {
                    button("chevron.left", "返回") { leave() }
                    button("square.grid.2x2", "切换", on: panel == .terminals) { panel = panel == .terminals ? nil : .terminals }
                    if canSpeak { button("mic", "听写") { speak() } }
                    button("hand.tap", "操作", on: panel == .actions) { panel = panel == .actions ? nil : .actions }
                    button("keyboard", "键盘") {
                        panel = nil
                        remote.keyboard(true)
                    }
                }
                .padding(.horizontal, 6)
                .frame(height: controlRowHeight)
                .barGlass(Capsule())
                .padding(.horizontal, 8)
                .padding(.vertical, 6)
            }
        }
    }

    private func speak() {
        panel = nil
        voice.start(model, hears: live?.voice == .audio)
    }

    private func button(_ symbol: String, _ name: String, on: Bool = false, action: @escaping () -> Void) -> some View {
        Button {
            tick()
            action()
        } label: {
            BarButton(symbol: symbol, name: name, on: on)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(name)
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    /// The keys a phone's keyboard lacks, the commonest ones in view; the rest are swiped to.
    private var keyRow: some View {
        HStack(spacing: 0) {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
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
            if typing {
                if canSpeak { pinned("mic.fill", "听写") { speak() } }
                pinned("doc.on.clipboard", "粘贴") { remote.view?.paste(nil) }
                pinned("keyboard.chevron.compact.down", "收起键盘") { remote.keyboard(false) }
            }
        }
        .frame(height: 48)
        .background(Color(white: 0.11))
    }

    private func key(_ label: String, on: Bool = false, says: String? = nil, action: @escaping () -> Void) -> some View {
        Button {
            tick()
            action()
        } label: {
            Text(label)
                .font(.system(size: 15, weight: .medium, design: .rounded))
                .foregroundStyle(.white)
                .frame(minWidth: 40)
                .frame(height: 38)
                .background(on ? Color.accentColor : Color.white.opacity(0.16), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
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
                .font(.system(size: 15, weight: .semibold))
                .foregroundStyle(.white)
                .frame(width: 40, height: 38)
                .background(Color.white.opacity(0.16), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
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
                .font(.system(size: 18, weight: .medium))
                .foregroundStyle(.white)
                .frame(width: 48, height: 48)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(name)
    }

    private var endedNote: some View {
        Label("这个终端已经结束", systemImage: "info.circle")
            .foregroundStyle(.white)
            .padding(.horizontal, 16).padding(.vertical, 10)
            .background(.ultraThinMaterial, in: Capsule())
            .padding(.bottom, 16)
    }

    // MARK: Panels

    private func panelView(_ p: Panel) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            switch p {
            case .terminals: terminals
            case .actions: actions
            }
        }
        .padding(12)
        .environment(\.inGlassBar, true)
        .background(Color.black.opacity(0.55), in: RoundedRectangle(cornerRadius: 28, style: .continuous))
        .barGlass(RoundedRectangle(cornerRadius: 28, style: .continuous))
        .padding(.horizontal, 8)
        .padding(.bottom, 8)
        .transition(.opacity)
    }

    private func heading(_ name: String) -> some View {
        Text(name).font(.footnote).foregroundStyle(Color.white.opacity(0.7)).padding(.leading, 4)
    }

    private func tile(_ symbol: String, _ name: String, on: Bool = false, action: @escaping () -> Void) -> some View {
        Button {
            tick()
            action()
        } label: {
            PanelTile(symbol: symbol, name: name, on: on)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(name)
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    /// 切换: every terminal in a line of its own with what its AI is doing, a new one, and the desktop.
    @ViewBuilder
    private var terminals: some View {
        let rows = VStack(spacing: 6) {
            ForEach(tabs) { t in
                let on = t.id == session.sessionID
                Button {
                    tick()
                    go(t.session)
                } label: {
                    HStack(spacing: 10) {
                        Image(systemName: "apple.terminal").font(.system(size: 17))
                        Text(t.name).font(.system(size: 16, weight: .medium)).lineLimit(1)
                        Spacer(minLength: 8)
                        if let st = model.status(of: t.session) { AIStatusBadge(status: st) }
                        if on { Image(systemName: "checkmark").font(.system(size: 15, weight: .semibold)) }
                    }
                    .foregroundStyle(.white)
                    .padding(.horizontal, 14)
                    .frame(height: 50)
                    .background(Color.white.opacity(on ? 0.24 : 0.1), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(on ? .isSelected : [])
            }
        }
        // Five in view; more are scrolled to.
        if tabs.count > 5 { ScrollView { rows }.frame(height: 5 * 56 - 6) } else { rows }
        HStack(spacing: 8) {
            tile("plus", "新建终端") {
                panel = nil
                creating = true
            }
            if let d = model.preferredDisplay(model.snapshot?.displays ?? []) {
                tile("display", "整个桌面") {
                    panel = nil
                    model.streaming = .desktop(d)
                }
            }
        }
    }

    /// 操作: files, the mouse, ending it; and how big the text is.
    @ViewBuilder
    private var actions: some View {
        heading("动作")
        LazyVGrid(columns: columns, spacing: 8) {
            // A photo or file onto the computer, its path typed here (for an agent to read).
            AttachMenu(tile: AnyView(PanelTile(symbol: "paperclip", name: "传文件"))) { urls in
                panel = nil
                let to = session.sessionID
                model.send(files: urls, pasteInto: nil) { paths in
                    let text = paths.map { "'" + $0.replacingOccurrences(of: "'", with: "'\\''") + "'" }.joined(separator: " ")
                    // Gone to another terminal meanwhile: not into that one.
                    if !text.isEmpty, remote.sessionID == to { remote.send(text + " ") }
                }
            }
            tile("doc.on.clipboard", "粘贴") {
                panel = nil
                remote.view?.paste(nil)
            }
            tile("hand.draw", "触摸点击", on: remote.mouse) { remote.mouse.toggle() }
                .accessibilityHint("打开时，点按会传给终端里支持鼠标的程序")
            tile("xmark.circle", "结束终端") {
                panel = nil
                if ended { end() } else { ending = true }
            }
        }
        HStack {
            heading("字号")
            Spacer()
            Text("一行 \(remote.cols) 个字符").font(.caption2.monospacedDigit()).foregroundStyle(Color.white.opacity(0.7)).padding(.trailing, 4)
        }
        HStack(spacing: 8) {
            ForEach(TerminalFont.allCases) { f in
                tile(f.symbol, f.title, on: fontSize == f.rawValue) { fontSize = f.rawValue }
            }
        }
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
    /// The terminal's size, for the next one shown while the keyboard is up.
    fileprivate var size = CGSize.zero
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

    /// The app's terminal: SwiftTerm with its key bar, white on black, Option as Meta. Shared by the
    /// computer's terminals and SSH servers.
    static func anyRemote(delegate: TerminalViewDelegate) -> TerminalView {
        let tv = TerminalView(frame: .zero, font: TerminalFont.saved.font)
        tv.nativeBackgroundColor = .black
        tv.nativeForegroundColor = UIColor(white: 0.92, alpha: 1)
        tv.optionAsMetaKey = true
        tv.terminalDelegate = delegate
        return tv
    }
}

/// Holds a terminal at its size while the keyboard is up: one that shrank would have the program in it
/// draw everything anew in half the lines. It moves up instead, as far as the line typed in needs.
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

private struct TerminalHost: UIViewRepresentable {
    let session: TermSession
    let core: MobilecoreCore?
    let remote: TerminalRemote
    let font: TerminalFont
    /// The keyboard or the bar for speaking takes some of its place for now (TerminalFrame).
    let hold: Bool
    let back: () -> Void

    func makeCoordinator() -> Coordinator { Coordinator(core: core, remote: remote, back: back) }

    func makeUIView(context: Context) -> TerminalFrame {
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
        let frame = TerminalFrame(tv, size: hold ? remote.size : .zero)
        frame.hold = hold
        frame.onSize = { [weak remote] in remote?.size = $0 }
        return frame
    }

    func updateUIView(_ frame: TerminalFrame, context: Context) {
        frame.hold = hold
        let tv = frame.terminal
        if tv.font.pointSize != CGFloat(font.rawValue) { tv.font = font.font }
    }

    static func dismantleUIView(_ frame: TerminalFrame, coordinator: Coordinator) {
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
            DispatchQueue.main.async { [weak self] in
                self?.view?.feed(byteArray: bytes[...])
                self?.view?.showCaret()
            }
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
