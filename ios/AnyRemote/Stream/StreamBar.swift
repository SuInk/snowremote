import SwiftUI

/// Something 定制工具栏 orders, hides and adds back. The raw values are what the phone keeps; the
/// Android app has the same ones and the same rules (StreamBar.kt).
protocol EditableItem: RawRepresentable, CaseIterable, Identifiable, Hashable where RawValue == String {
    /// Where the phone keeps the layout.
    static var key: String { get }
    var title: String { get }
    var symbol: String { get }
    var note: String? { get }
    /// Not shown until added.
    var startsHidden: Bool { get }
}

extension EditableItem {
    var id: String { rawValue }
}

/// A button of the row under a remote screen (StreamControls). 返回 and 更多 aren't: they always stay.
enum StreamBarItem: String, EditableItem {
    // In the order the row has until it is edited.
    case apps, display, mouse, keys, split, files, skydive, microphone, voice, keyboard
    // Not in the row until added (startsHidden): in 更多, and 快捷键 come with the keyboard too.
    case enter, rightClick, quality, pip, sound, network, privacy, home, share

    /// Not "streamBar", which 0.2.3 kept: its row had 操作 in place of most of these.
    static let key = "streamRow"

    var title: String {
        switch self {
        case .apps: return "应用"
        case .display: return "屏幕"
        case .mouse: return "鼠标"
        case .keys: return "快捷键"
        case .split: return "分屏"
        case .files: return "传文件"
        case .skydive: return "Skydive"
        case .microphone: return "说话"
        case .voice: return "听写"
        case .keyboard: return "键盘"
        case .enter: return "回车"
        case .rightClick: return "右键"
        case .quality: return "画质"
        case .pip: return "画中画"
        case .sound: return "声音"
        case .network: return "网络状态"
        case .privacy: return "隐私屏保"
        case .home: return "主屏幕"
        case .share: return "分享"
        }
    }

    /// 快捷键 has a Mac's ⌘, and a keyboard on a PC, which has no such key.
    func symbol(os: String?) -> String { self == .keys && StreamKey.pc(os) ? "keyboard.badge.ellipsis" : symbol }

    var symbol: String {
        switch self {
        case .apps: return "square.grid.2x2"
        case .display: return "display"
        case .mouse: return "cursorarrow"
        case .keys: return "command"
        case .split: return "rectangle.split.1x2"
        case .files: return "paperclip"
        case .skydive: return "sparkles"
        case .microphone: return "waveform"
        case .voice: return "mic"
        case .keyboard: return "keyboard"
        case .enter: return "return"
        case .rightClick: return "contextualmenu.and.cursorarrow"
        case .quality: return "sparkles.tv"
        case .pip: return "pip.enter"
        case .sound: return "speaker.wave.2"
        case .network: return "chart.bar"
        case .privacy: return "eye.slash"
        case .home: return "plus.app"
        case .share: return "square.and.arrow.up"
        }
    }

    var note: String? { nil }

    var startsHidden: Bool {
        switch self {
        case .mouse, .keys, .split, .enter, .rightClick, .quality, .pip, .sound, .network, .privacy, .home, .share: return true
        default: return false
        }
    }
}

/// What 更多 sorts the buttons by.
enum BarGroup: String, CaseIterable {
    case screen = "屏幕", window = "窗口", control = "操作", safety = "安全", soundAndNetwork = "声音网络"

    /// A tile of 更多, with the name of its group over the first one. No item: 定制工具栏.
    struct Cell: Equatable {
        var heading: String?
        var item: StreamBarItem?
    }

    /// 更多's rows of four: a group begins on the row of the one before where all of it fits there.
    static func rows(_ items: [StreamBarItem]) -> [[Cell]] {
        var rows: [[Cell]] = [[]]
        func add(_ cells: [Cell]) {
            if rows[rows.count - 1].count + min(cells.count, 4) > 4 { rows.append([]) }
            for c in cells {
                if rows[rows.count - 1].count == 4 { rows.append([]) }
                rows[rows.count - 1].append(c)
            }
        }
        for g in allCases {
            add(items.filter { $0.group == g }.enumerated().map { Cell(heading: $0 == 0 ? g.rawValue : nil, item: $1) })
        }
        add([Cell()])
        return rows
    }
}

extension StreamBarItem {
    var group: BarGroup {
        switch self {
        case .display, .quality, .pip: return .screen
        case .apps, .split, .home, .share: return .window
        case .mouse, .rightClick, .keys, .keyboard, .voice, .files, .skydive, .microphone, .enter: return .control
        case .privacy: return .safety
        case .sound, .network: return .soundAndNetwork
        }
    }
}

/// What a button of the row shows: its picture. Its name goes under it (named).
struct BarIcon: View {
    let symbol: String
    var on = false

    var body: some View {
        Image(systemName: symbol)
            .font(.system(size: 16, weight: .semibold))
            .foregroundStyle(on ? Color.accentColor : .white)
            .frame(width: 36, height: 36)
    }
}

/// A choice in 屏幕.
enum DisplayItem: String, EditableItem {
    // How the picture lies on the phone, one of the first three at a time; then the rest of it.
    case reflow, fitWidth, handheld, fill, room, turn, quality

    static let key = "streamDisplay"

    var mode: PortraitMode? { PortraitMode(rawValue: rawValue) }

    var title: String {
        switch self {
        case .quality: return "画质"
        case .turn: return "显示方向"
        case .fill: return "铺满"
        case .room: return "大小"
        default: return mode?.title ?? rawValue
        }
    }

    var symbol: String {
        switch self {
        case .quality: return "sparkles.tv"
        case .turn: return "rotate.right"
        case .fill: return "arrow.up.left.and.arrow.down.right"
        case .room: return "textformat.size"
        default: return mode?.symbol ?? "rectangle"
        }
    }

    var note: String? { nil }
    var startsHidden: Bool { false }
}

typealias StreamBarLayout = EditableLayout<StreamBarItem>
typealias DisplayLayout = EditableLayout<DisplayItem>

/// Which buttons there are, in what order: every known one once, hidden ones keeping their
/// place among the others so that they come back to it.
struct EditableLayout<Item: EditableItem>: Equatable {
    private(set) var order: [Item]
    private(set) var hidden: Set<Item>

    static var standard: Self { Self(order: Array(Item.allCases), hidden: Set(Item.allCases.filter(\.startsHidden))) }
    static var key: String { Item.key }

    var visible: [Item] { order.filter { !hidden.contains($0) } }
    var hiddenItems: [Item] { order.filter { hidden.contains($0) } }

    /// Puts the shown buttons in this order.
    mutating func arrange(_ shown: [Item]) {
        guard shown.count == visible.count, Set(shown) == Set(visible) else { return }
        var next = shown.makeIterator()
        order = order.map { hidden.contains($0) ? $0 : next.next()! }
    }

    /// Moves a shown button by one place, over hidden ones: -1 forward, 1 back.
    mutating func move(_ item: Item, by step: Int) {
        var shown = visible
        guard let i = shown.firstIndex(of: item), shown.indices.contains(i + step) else { return }
        shown.swapAt(i, i + step)
        arrange(shown)
    }

    /// Puts some of the shown buttons in this order, in the places they have among them: the others,
    /// those with nothing to do on this screen, stay where they are.
    mutating func rearrange(_ some: [Item]) {
        let set = Set(some)
        guard set.count == some.count, set.isSubset(of: visible) else { return }
        var next = some.makeIterator()
        order = order.map { set.contains($0) ? next.next()! : $0 }
    }

    /// Shows one, after all the others.
    mutating func append(_ item: Item) {
        order.removeAll { $0 == item }
        order.append(item)
        hidden.remove(item)
    }

    mutating func hide(_ item: Item) { hidden.insert(item) }
    mutating func show(_ item: Item) { hidden.remove(item) }

    // MARK: - Kept on the phone

    /// "apps,-split,keys": the order, hidden ones marked with a minus. Empty while it is as it comes.
    var saved: String {
        self == .standard ? "" : order.map { (hidden.contains($0) ? "-" : "") + $0.rawValue }.joined(separator: ",")
    }

    /// Reads it back. A button added to the app since then comes after the one it follows as the
    /// row comes, shown unless it starts hidden; one the app no longer has is left out.
    init(saved: String) {
        var order: [Item] = []
        var hidden: Set<Item> = []
        for part in saved.split(separator: ",") {
            let off = part.hasPrefix("-")
            guard let item = Item(rawValue: String(off ? part.dropFirst() : part)), !order.contains(item) else { continue }
            order.append(item)
            if off { hidden.insert(item) }
        }
        let all = Array(Item.allCases)
        for (i, item) in all.enumerated() where !order.contains(item) {
            let before = i > 0 ? order.firstIndex(of: all[i - 1]) : nil
            order.insert(item, at: before.map { $0 + 1 } ?? 0)
            if item.startsHidden { hidden.insert(item) }
        }
        self.order = order
        self.hidden = hidden
    }

    private init(order: [Item], hidden: Set<Item>) {
        self.order = order
        self.hidden = hidden
    }
}

/// A button of the row held in 定制工具栏: where it is over, measured along the row as it is seen.
struct BarDrag: Equatable {
    static let space = "streamBar"

    var finger: CGFloat = 0
    /// How far the row is swiped.
    var scrolled: CGFloat = 0
    private var start: CGFloat = 0
    /// Where on the button it is held.
    private var grip: CGFloat = 0

    /// The place of the button picked up there.
    mutating func pickUp(at x: CGFloat, width: CGFloat) -> Int {
        start = x
        finger = x
        let i = ((x + scrolled) / width).rounded(.down)
        grip = x + scrolled - i * width
        return Int(i)
    }

    /// Its left edge, along the whole row.
    private var edge: CGFloat { finger + scrolled - grip }

    /// The place it is over. A little past the middle, so that a finger there doesn't send it to and fro.
    func place(from i: Int, count: Int, width: CGFloat) -> Int {
        let at = edge / width
        guard abs(at - CGFloat(i)) > 0.6 else { return i }
        return min(max(Int(at.rounded()), 0), count - 1)
    }

    /// From its place to under the finger, no further than the row's ends.
    func offset(at i: Int, count: Int, width: CGFloat) -> CGFloat {
        min(max(edge, 0), width * CGFloat(count - 1)) - width * CGFloat(i)
    }

    /// Dragged to an end of what is seen: where the row is swiped to next.
    func scroll(room: CGFloat, content: CGFloat) -> CGFloat? {
        guard abs(finger - start) > 8 else { return nil }
        let by: CGFloat = finger < 28 ? -4 : finger > room - 28 ? 4 : 0
        let to = min(max(scrolled + by, 0), max(content - room, 0))
        return by == 0 || to == scrolled ? nil : to
    }
}

/// Held a moment, then dragged, in a row that swipes: UIKit's, as SwiftUI's own (a long press, then a
/// drag) keeps the row from swiping.
struct HoldAndDrag: UIGestureRecognizerRepresentable {
    let on: Bool
    let space: String
    /// Where the finger is, along the space.
    let moved: (CGFloat) -> Void
    let ended: () -> Void

    func makeUIGestureRecognizer(context: Context) -> UILongPressGestureRecognizer {
        let g = UILongPressGestureRecognizer()
        g.minimumPressDuration = 0.2
        g.isEnabled = on
        return g
    }

    func updateUIGestureRecognizer(_ g: UILongPressGestureRecognizer, context: Context) {
        if g.isEnabled != on { g.isEnabled = on }
    }

    func handleUIGestureRecognizerAction(_ g: UILongPressGestureRecognizer, context: Context) {
        switch g.state {
        case .began, .changed: moved(context.converter.location(in: .named(space)).x)
        case .ended, .cancelled, .failed: ended()
        default: break
        }
    }
}

/// What 显示 has, in a list. Everything is a tap (arrows, hide, add); dragging works too. Changes
/// show at once and stay on this phone.
struct DisplayEditor: View {
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            LayoutList<DisplayItem>(footer: "越靠上越靠左。点箭头换位置，也可以按住拖动。放不下时可以左右滑。「编辑」一直都在。")
                .navigationTitle("「屏幕」里的选项")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar { ToolbarItem(placement: .confirmationAction) { Button("完成") { dismiss() } } }
        }
    }
}

private struct LayoutList<Item: EditableItem>: View {
    let footer: String
    @AppStorage(Item.key) private var saved = ""

    private var layout: EditableLayout<Item> { EditableLayout(saved: saved) }

    private func change(_ f: (inout EditableLayout<Item>) -> Void) {
        var l = layout
        f(&l)
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        withAnimation { saved = l.saved }
    }

    var body: some View {
        let shown = layout.visible
        let hidden = layout.hiddenItems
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
                Text("显示的")
            } footer: {
                Text(footer)
            }
            if !hidden.isEmpty {
                Section("没显示的") {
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
    }

    private func name(_ item: Item) -> some View {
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

    private func button(_ symbol: String, _ label: String, tint: Color = .accentColor, _ f: @escaping (inout EditableLayout<Item>) -> Void) -> some View {
        Button { change(f) } label: {
            Image(systemName: symbol).font(.system(size: 19, weight: .semibold)).frame(width: 44, height: 44).contentShape(Rectangle())
        }
        .buttonStyle(.borderless) // each its own tap, not the whole row's
        .tint(tint)
        .accessibilityLabel(label)
    }
}
