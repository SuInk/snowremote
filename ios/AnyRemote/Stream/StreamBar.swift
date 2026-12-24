import SwiftUI

/// Something 编辑布局 orders, hides and adds back. The raw values are what the phone keeps; the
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

/// A button of the row under a remote screen (StreamControls). 返回 isn't one: it always stays.
enum StreamBarItem: String, EditableItem {
    // In the order the row has until it is edited.
    case apps, display, mouse, keys, split, files, skydive, voice, keyboard
    // Not in the row until added (startsHidden); 分屏 is then in 切换, 鼠标 in 显示, and 快捷键 come
    // with the keyboard.
    case paste, enter, rightClick, quality, sound, privacy, home, share

    /// Not "streamBar", which 0.2.3 kept: its row had 操作 in place of most of these.
    static let key = "streamRow"

    var title: String {
        switch self {
        case .apps: return "切换"
        case .display: return "显示"
        case .mouse: return "鼠标"
        case .keys: return "快捷键"
        case .split: return "分屏"
        case .files: return "传文件"
        case .skydive: return "Skydive"
        case .voice: return "说话"
        case .keyboard: return "键盘"
        case .paste: return "粘贴"
        case .enter: return "回车"
        case .rightClick: return "右键"
        case .quality: return "画质"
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
        case .skydive: return "sparkles"
        case .voice: return "mic"
        case .keyboard: return "keyboard"
        case .paste: return "doc.on.clipboard"
        case .enter: return "return"
        case .rightClick: return "contextualmenu.and.cursorarrow"
        case .quality: return "sparkles.tv"
        case .sound: return "speaker.wave.2"
        case .privacy: return "eye.slash"
        case .home: return "plus.app"
        case .share: return "square.and.arrow.up"
        }
    }

    var note: String? {
        switch self {
        case .mouse: return "不单独放时在「显示」里"
        case .keys: return "不单独放时，打字时就在键盘上方"
        case .split: return "不单独放时在「切换」里"
        case .rightClick, .privacy: return "看整个桌面时才有"
        case .home, .share: return "看单个窗口时才有"
        case .skydive: return "看装有 Skydive 的 Mac 桌面时才有"
        case .voice: return "电脑支持时才有"
        case .paste: return "把手机剪贴板粘贴到电脑"
        default: return nil
        }
    }

    var startsHidden: Bool {
        switch self {
        case .mouse, .keys, .split, .paste, .enter, .rightClick, .quality, .sound, .privacy, .home, .share: return true
        default: return false
        }
    }
}

/// 大按钮: the row under a remote screen with wider buttons and larger names, in as many lines as they
/// take. The same rules as the Android app's (StreamBar.kt).
enum BigBar {
    static let key = "streamBigButtons"
    /// Until it is turned off.
    static let standard = true
    static let note = "底部的按钮更大，放不下就排成两行"
    /// The least width of a button, and how tall a line is.
    static let cell: CGFloat = 56 // six in a line, as the row comes, on a phone 375 wide
    static let line: CGFloat = 60

    /// How many buttons go in a line: as even as can be, so that the last isn't left with one.
    static func columns(_ count: Int, width: CGFloat) -> Int {
        let fit = max(1, Int(width / cell))
        let lines = max(1, (count + fit - 1) / fit)
        return max(1, (count + lines - 1) / lines)
    }

    /// How tall the lines are together.
    static func height(_ count: Int, width: CGFloat) -> CGFloat {
        let n = columns(count, width: width)
        return line * CGFloat(max(1, (count + n - 1) / n))
    }
}

/// What a button of the row shows: its picture, and with 大按钮 its name too, all of it the button.
/// Otherwise the name goes under it (named).
struct BarIcon: View {
    let symbol: String
    let name: String
    var on = false
    @AppStorage(BigBar.key) private var big = BigBar.standard

    var body: some View {
        if big {
            VStack(spacing: 4) {
                Image(systemName: symbol).font(.system(size: 22, weight: .semibold)).frame(height: 28)
                Text(name).font(.system(size: 13, weight: .medium)).lineLimit(1).minimumScaleFactor(0.8)
            }
            .foregroundStyle(on ? Color.accentColor : .white)
            .frame(maxWidth: .infinity)
            .frame(height: BigBar.line)
            .contentShape(Rectangle())
        } else {
            Image(systemName: symbol)
                .font(.system(size: 16, weight: .semibold))
                .foregroundStyle(on ? Color.accentColor : .white)
                .frame(width: 36, height: 36)
        }
    }
}

/// A choice in 显示.
enum DisplayItem: String, EditableItem {
    // How the picture lies on the phone, one of them at a time; then its quality; then what is
    // on or off; then what is done with the window.
    case reflow, columns, handheld, rotate, fitWidth, quality, sound, privacy, network, home, share

    enum Kind { case shape, quality, toggle, window }

    static let key = "streamDisplay"

    var mode: PortraitMode? { PortraitMode(rawValue: rawValue) }

    var kind: Kind {
        switch self {
        case .reflow, .columns, .handheld, .rotate, .fitWidth: return .shape
        case .quality: return .quality
        case .sound, .privacy, .network: return .toggle
        case .home, .share: return .window
        }
    }

    /// Only with the whole desktop (true), only with a single window (false), or with both.
    var forDesktop: Bool? {
        switch self {
        case .privacy: return true
        case .home, .share: return false
        default: return nil
        }
    }

    var title: String {
        switch self {
        case .quality: return "画质"
        case .sound: return "声音"
        case .privacy: return "隐私屏保"
        case .network: return "网络状态"
        case .home: return "主屏幕"
        case .share: return "分享"
        default: return mode?.title ?? rawValue
        }
    }

    var symbol: String {
        switch self {
        case .quality: return "sparkles.tv"
        case .sound: return "speaker.wave.2"
        case .privacy: return "eye.slash"
        case .home: return "plus.app"
        case .share: return "square.and.arrow.up"
        case .network: return "chart.bar"
        default: return mode?.symbol ?? "rectangle"
        }
    }

    var note: String? {
        forDesktop.map { $0 ? "看整个桌面时才有" : "看单个窗口时才有" }
    }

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

/// 编辑布局: what the row, and 显示, have, each in a list. Everything is a tap (arrows, hide, add);
/// dragging works too. Changes show at once and stay on this phone.
struct StreamBarEditor: View {
    enum Part: String, CaseIterable, Identifiable {
        case bar = "底栏", display = "「显示」里的选项"
        var id: Self { self }
    }

    @State var part: Part
    @AppStorage(BigBar.key) private var big = BigBar.standard
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            Group {
                switch part {
                case .bar:
                    LayoutList<StreamBarItem>(footer: "越靠上越靠左。点箭头换位置，也可以按住拖动。按钮多了可以左右滑。「返回」一直都在；藏起「显示」后，底栏上会有「编辑」。")
                case .display:
                    LayoutList<DisplayItem>(footer: "越靠上越靠左。点箭头换位置，也可以按住拖动。放不下时可以左右滑。「编辑」一直都在。")
                }
            }
            .safeAreaInset(edge: .top, spacing: 0) {
                VStack(spacing: 10) {
                    Picker("编辑哪里", selection: $part) {
                        ForEach(Part.allCases) { Text($0.rawValue).tag($0) }
                    }
                    .pickerStyle(.segmented)
                    .controlSize(.large)
                    if part == .bar { BigButtonsToggle(on: $big) }
                }
                .padding(.horizontal, 20)
                .padding(.vertical, 8)
                .background(.bar)
            }
            .navigationTitle("编辑布局")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("完成") { dismiss() } } }
        }
    }
}

/// 大按钮's switch, in 编辑布局 and in 我的.
struct BigButtonsToggle: View {
    @Binding var on: Bool
    /// Among rows that have one, as in 我的.
    var icon: String?

    var body: some View {
        Toggle(isOn: $on) {
            if let icon {
                Label { words } icon: { Image(systemName: icon) }
            } else {
                words
            }
        }
    }

    private var words: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text("大按钮")
            Text(BigBar.note).font(.footnote).foregroundStyle(Color.secondary)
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
