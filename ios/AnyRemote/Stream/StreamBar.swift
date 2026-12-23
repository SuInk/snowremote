import SwiftUI

/// A button of the row under a remote screen (StreamControls). 返回 isn't one: it always stays.
/// The raw values are what the phone keeps; the Android app has the same rules (StreamBar.kt).
enum StreamBarItem: String, CaseIterable, Identifiable {
    // In the order the row has until it is edited.
    case apps, actions, files, keyboard
    // Not in the row until added (startsHidden): all but the last few are in 操作 too.
    case mouse, voice, split, display, quality, sound, privacy, home, share, keys, paste, enter, rightClick

    var id: String { rawValue }

    var title: String {
        switch self {
        case .apps: return "切换"
        case .actions: return "操作"
        case .keyboard: return "键盘"
        case .mouse: return "鼠标"
        case .voice: return "说话"
        case .files: return "传文件"
        case .split: return "分屏"
        case .display: return "显示方式"
        case .quality: return "画质"
        case .sound: return "声音"
        case .privacy: return "隐私屏保"
        case .home: return "主屏幕"
        case .share: return "分享"
        case .keys: return "快捷键"
        case .paste: return "粘贴"
        case .enter: return "回车"
        case .rightClick: return "右键"
        }
    }

    var symbol: String {
        switch self {
        case .apps: return "square.grid.2x2"
        case .actions: return "hand.tap"
        case .keyboard: return "keyboard"
        case .mouse: return "cursorarrow"
        case .voice: return "mic"
        case .files: return "paperclip"
        case .split: return "rectangle.split.1x2"
        case .display: return "display"
        case .quality: return "sparkles.tv"
        case .sound: return "speaker.wave.2"
        case .privacy: return "eye.slash"
        case .home: return "plus.app"
        case .share: return "square.and.arrow.up"
        case .keys: return "command"
        case .paste: return "doc.on.clipboard"
        case .enter: return "return"
        case .rightClick: return "contextualmenu.and.cursorarrow"
        }
    }

    /// Why a button that is shown here may still not be in the row.
    var note: String? {
        switch self {
        case .actions: return "一直都在，编辑布局在里面"
        case .mouse, .privacy: return "看整个桌面时才有"
        case .rightClick: return "看整个桌面、用鼠标模式时才有"
        case .home, .share: return "看单个窗口时才有"
        case .voice: return "电脑支持时才有"
        case .paste: return "把手机剪贴板粘贴到电脑"
        default: return nil
        }
    }

    /// 操作 has 编辑布局 in it: hidden, there would be no way back.
    var stays: Bool { self == .actions }

    var startsHidden: Bool { ![.apps, .actions, .files, .keyboard].contains(self) }
}

/// Which buttons the row has, in what order: every known button once, hidden ones keeping their
/// place among the others so that they come back to it.
struct StreamBarLayout: Equatable {
    private(set) var order: [StreamBarItem]
    private(set) var hidden: Set<StreamBarItem>

    static let standard = StreamBarLayout(order: StreamBarItem.allCases, hidden: Set(StreamBarItem.allCases.filter(\.startsHidden)))

    var visible: [StreamBarItem] { order.filter { !hidden.contains($0) } }
    var hiddenItems: [StreamBarItem] { order.filter { hidden.contains($0) } }

    /// Puts the shown buttons in this order.
    mutating func arrange(_ shown: [StreamBarItem]) {
        guard shown.count == visible.count, Set(shown) == Set(visible) else { return }
        var next = shown.makeIterator()
        order = order.map { hidden.contains($0) ? $0 : next.next()! }
    }

    /// Moves a shown button by one place, over hidden ones: -1 forward, 1 back.
    mutating func move(_ item: StreamBarItem, by step: Int) {
        var shown = visible
        guard let i = shown.firstIndex(of: item), shown.indices.contains(i + step) else { return }
        shown.swapAt(i, i + step)
        arrange(shown)
    }

    mutating func hide(_ item: StreamBarItem) { if !item.stays { hidden.insert(item) } }
    mutating func show(_ item: StreamBarItem) { hidden.remove(item) }

    // MARK: - Kept on the phone

    /// "apps,-split,keys": the order, hidden ones marked with a minus. Empty while it is as it comes.
    var saved: String {
        self == .standard ? "" : order.map { (hidden.contains($0) ? "-" : "") + $0.rawValue }.joined(separator: ",")
    }

    /// Reads it back. A button added to the app since then comes after the one it follows as the
    /// row comes, shown unless it starts hidden; one the app no longer has is left out.
    init(saved: String) {
        var order: [StreamBarItem] = []
        var hidden: Set<StreamBarItem> = []
        for part in saved.split(separator: ",") {
            let off = part.hasPrefix("-")
            guard let item = StreamBarItem(rawValue: String(off ? part.dropFirst() : part)), !order.contains(item) else { continue }
            order.append(item)
            if off, !item.stays { hidden.insert(item) }
        }
        let all = StreamBarItem.allCases
        for (i, item) in all.enumerated() where !order.contains(item) {
            let before = i > 0 ? order.firstIndex(of: all[i - 1]) : nil
            order.insert(item, at: before.map { $0 + 1 } ?? 0)
            if item.startsHidden { hidden.insert(item) }
        }
        self.order = order
        self.hidden = hidden
    }

    private init(order: [StreamBarItem], hidden: Set<StreamBarItem>) {
        self.order = order
        self.hidden = hidden
    }

    static let key = "streamBar"
}

/// 编辑布局: the row's buttons in a list. Everything is a tap (arrows, hide, add); dragging works too.
/// Changes show at once and stay on this phone.
struct StreamBarEditor: View {
    @AppStorage(StreamBarLayout.key) private var saved = ""
    @Environment(\.dismiss) private var dismiss

    private var layout: StreamBarLayout { StreamBarLayout(saved: saved) }

    private func change(_ f: (inout StreamBarLayout) -> Void) {
        var l = layout
        f(&l)
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        withAnimation { saved = l.saved }
    }

    var body: some View {
        let shown = layout.visible
        let hidden = layout.hiddenItems
        NavigationStack {
            List {
                Section {
                    ForEach(shown) { item in
                        HStack(spacing: 4) {
                            name(item)
                            button("arrow.up", "上移\(item.title)") { $0.move(item, by: -1) }.disabled(item == shown.first)
                            button("arrow.down", "下移\(item.title)") { $0.move(item, by: 1) }.disabled(item == shown.last)
                            if item.stays {
                                Color.clear.frame(width: 44, height: 44)
                            } else {
                                button("minus.circle.fill", "隐藏\(item.title)", tint: .red) { $0.hide(item) }
                            }
                        }
                    }
                    .onMove { from, to in
                        var l = shown
                        l.move(fromOffsets: from, toOffset: to)
                        change { $0.arrange(l) }
                    }
                } header: {
                    Text("显示的按钮")
                } footer: {
                    Text("越靠上越靠左。点箭头换位置，也可以按住拖动。按钮多了可以左右滑。「返回」一直都在。")
                }
                if !hidden.isEmpty {
                    Section("没显示的按钮") {
                        ForEach(hidden) { item in
                            HStack(spacing: 4) {
                                name(item)
                                button("plus.circle.fill", "加回\(item.title)", tint: .green) { $0.show(item) }
                            }
                        }
                    }
                }
                Section {
                    Button("恢复默认") { change { $0 = .standard } }
                        .frame(maxWidth: .infinity, minHeight: 32)
                        .disabled(layout == .standard)
                }
            }
            .navigationTitle("编辑布局")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("完成") { dismiss() } } }
        }
    }

    private func name(_ item: StreamBarItem) -> some View {
        HStack(spacing: 12) {
            Image(systemName: item.symbol).font(.system(size: 17, weight: .semibold)).frame(width: 28)
            VStack(alignment: .leading, spacing: 1) {
                Text(item.title)
                if let n = item.note { Text(n).font(.caption).foregroundStyle(.secondary) }
            }
            Spacer(minLength: 0)
        }
        .accessibilityElement(children: .combine)
    }

    private func button(_ symbol: String, _ label: String, tint: Color = .accentColor, _ f: @escaping (inout StreamBarLayout) -> Void) -> some View {
        Button { change(f) } label: {
            Image(systemName: symbol).font(.system(size: 19, weight: .semibold)).frame(width: 44, height: 44).contentShape(Rectangle())
        }
        .buttonStyle(.borderless) // each its own tap, not the whole row's
        .tint(tint)
        .accessibilityLabel(label)
    }
}
