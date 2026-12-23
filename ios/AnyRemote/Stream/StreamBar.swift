import SwiftUI

/// A button of the row under a remote screen (StreamControls). 返回 isn't one: it always stays.
/// The raw values are what the phone keeps; the Android app has the same rules (StreamBar.kt).
enum StreamBarItem: String, CaseIterable, Identifiable {
    // In the order the row has until it is edited.
    case apps, display, mouse, keys, split, files, voice, keyboard
    // Not in the row until added (startsHidden): a phone's width holds no more.
    case paste, enter, rightClick, sound, privacy, home, share

    var id: String { rawValue }

    var title: String {
        switch self {
        case .apps: return "切换"
        case .display: return "显示"
        case .mouse: return "鼠标"
        case .keys: return "快捷键"
        case .split: return "分屏"
        case .files: return "传文件"
        case .voice: return "说话"
        case .keyboard: return "键盘"
        case .paste: return "粘贴"
        case .enter: return "回车"
        case .rightClick: return "右键"
        case .sound: return "声音"
        case .privacy: return "隐私屏保"
        case .home: return "主屏幕"
        case .share: return "分享"
        }
    }

    var symbol: String {
        switch self {
        case .apps: return "square.grid.2x2"
        case .display: return "display"
        case .mouse: return "cursorarrow"
        case .keys: return "command"
        case .split: return "rectangle.split.1x2"
        case .files: return "paperclip"
        case .voice: return "mic"
        case .keyboard: return "keyboard"
        case .paste: return "doc.on.clipboard"
        case .enter: return "return"
        case .rightClick: return "contextualmenu.and.cursorarrow"
        case .sound: return "speaker.wave.2"
        case .privacy: return "eye.slash"
        case .home: return "plus.app"
        case .share: return "square.and.arrow.up"
        }
    }

    /// Why a button that is shown here may still not be in the row.
    var note: String? {
        switch self {
        case .mouse, .rightClick, .privacy: return "看整个桌面时才有"
        case .home, .share: return "看单个窗口时才有"
        case .voice: return "电脑支持时才有"
        case .paste: return "把手机剪贴板粘贴到电脑"
        default: return nil
        }
    }

    var startsHidden: Bool {
        switch self {
        case .paste, .enter, .rightClick, .sound, .privacy, .home, .share: return true
        default: return false
        }
    }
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

    mutating func hide(_ item: StreamBarItem) { hidden.insert(item) }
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
            if off { hidden.insert(item) }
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
                            button("minus.circle.fill", "隐藏\(item.title)", tint: .red) { $0.hide(item) }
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
