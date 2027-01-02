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
    // Not in the row until added (startsHidden): in 更多.
    case enter, rightClick, quality, pip, sound, network, privacy, home, share

    /// Not "streamBar", which 0.2.3 kept: its row had 操作 in place of most of these.
    static let key = "streamRow"

    var title: String {
        switch self {
        case .apps: return "应用"
        case .display: return say("屏幕", "Screen")
        case .mouse: return say("鼠标", "Mouse")
        case .keys: return say("快捷键", "Keys")
        case .split: return "分屏"
        case .files: return "传文件"
        case .skydive: return "Skydive"
        case .microphone: return "说话"
        case .voice: return "听写"
        case .keyboard: return say("键盘", "Keyboard")
        case .enter: return say("回车", "Enter")
        case .rightClick: return say("右键", "Right click")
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
        case .mouse, .split, .microphone, .enter, .rightClick, .quality, .pip, .sound, .network, .privacy, .home, .share: return true
        default: return false
        }
    }
}

extension StreamBarItem {
    /// What 更多 lists of the buttons not in the row: those that do something, the switches, then the
    /// network. 画质 is in 屏幕, 右键 is in 鼠标, and 回车 is in 快捷键, so they are hidden in 更多 when
    /// their parent control is already available (they remain available in 定制工具栏).
    static func more(_ items: [StreamBarItem]) -> [StreamBarItem] {
        let last: [StreamBarItem] = [.privacy, .sound, .network]
        return items.filter {
            !last.contains($0)
                && ($0 != .quality || items.contains(.display))
                && ($0 != .enter || items.contains(.keys))
                && $0 != .rightClick
        } + last.filter(items.contains)
    }
}

/// What a button of the row shows: its picture. Its name goes under it (named).
struct BarIcon: View {
    let symbol: String
    var on = false
    @Environment(\.streamSidebarRoom) private var sidebarRoom

    var body: some View {
        Image(systemName: symbol)
            .font(.system(size: 16, weight: .semibold))
            .foregroundStyle(on ? Color.accentColor : .white)
            .frame(width: 36, height: sidebarRoom != nil ? 26 : 36)
    }
}

typealias StreamBarLayout = EditableLayout<StreamBarItem>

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

extension StreamBarItem {
    /// RDP and VNC provide a fixed-size screen and input. The same filter applies to
    /// the main row, More and the layout editor.
    var availableOnRemoteDesktop: Bool {
        switch self {
        case .display, .mouse, .keys, .keyboard, .enter, .rightClick: return true
        default: return false
        }
    }
}
