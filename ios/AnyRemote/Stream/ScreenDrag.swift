import Foundation

/// What one finger dragged over the picture does in touch mode. Decided once, as the drag starts,
/// and kept until the finger lifts, so a slanting drag never switches between the two. The Android
/// app has the same rules (ScreenDrag.kt).
enum ScreenDrag: Equatable {
    case movePicture   // sideways across the part of the picture past the screen's sides
    case scroll        // scrolls the computer's window, both ways
    case scrollUpDown  // scrolls it up and down only: zoomed in, sideways is the picture's

    /// - Parameters:
    ///   - along, across: how far the finger has gone along and across the computer's window
    ///     (its left–right and up–down, whichever way the picture is turned).
    ///   - wide: the picture is wider than the screen.
    ///   - zoomed: it was pinched larger.
    static func decide(along: CGFloat, across: CGFloat, wide: Bool, zoomed: Bool) -> ScreenDrag {
        guard wide else { return .scroll }
        if abs(along) > abs(across) * 1.2 { return .movePicture }
        return zoomed ? .scrollUpDown : .scroll
    }

    /// Where a side of the picture `length` long may start on a screen side from `lo` to `hi`: over
    /// all of it when it's longer, never showing a gap, and in the middle when it isn't.
    /// How far to move the picture along one side of the screen, from `lo` to `hi`, so a cursor at
    /// `at` stays `margin` inside it: zoomed in, the picture follows the cursor to the screen's
    /// edges, as a Mac's zoom does. Nothing while it is well inside.
    static func follow(_ at: CGFloat, from lo: CGFloat, to hi: CGFloat, margin: CGFloat) -> CGFloat {
        let m = min(margin, (hi - lo) / 2)
        if at < lo + m { return lo + m - at }
        if at > hi - m { return hi - m - at }
        return 0
    }

    static func held(_ start: CGFloat, length: CGFloat, from lo: CGFloat, to hi: CGFloat) -> CGFloat {
        length > hi - lo ? min(lo, max(hi - length, start)) : (lo + hi - length) / 2
    }
}

/// What two fingers on the picture do, told from how they move from where they came down: together,
/// they scroll or move the picture; apart or closer, they zoom. Two fingers never move quite alike,
/// so scrolling isn't taken for a pinch, nor a pinch for scrolling. Until it is clear nothing moves,
/// and they may still be a tap. The Android app has the same rules (ScreenDrag.kt).
struct TwoFingers: Equatable {
    enum Kind { case move, pinch }
    private(set) var kind: Kind?
    /// Which ways a scroll goes: only up and down, or only sideways, when it began nearly so.
    private(set) var sideways = true, upDown = true

    /// - Parameters:
    ///   - x, y: how far the middle between the fingers has gone, in points of the screen.
    ///   - spread: how much further apart they are, or closer when negative.
    mutating func feed(x: CGFloat, y: CGFloat, spread: CGFloat) {
        let far = hypot(x, y), apart = abs(spread)
        switch kind {
        case nil:
            if apart >= 12, apart > far {
                kind = .pinch
            } else if far >= 8 {
                kind = .move
                sideways = abs(x) * 2 >= abs(y)
                upDown = abs(y) * 2 >= abs(x)
            }
        case .move: // a pinch that began slanting
            if apart >= 36, apart > far { kind = .pinch }
        case .pinch:
            break
        }
    }
}

/// The picture area the computer's whole screen is shaped like (跟随手机): the tallest there was at this
/// width. The keyboard, a bar or a second pane take some of the height, which is no new shape for the
/// screen: sent as one, it made the computer's screen nearly square. The Android app has the same rules
/// (ScreenDrag.kt).
struct DesktopShape: Equatable {
    private(set) var size: CGSize = .zero

    /// The area measures v now. True when the shape is another one: a first measure, another width (the
    /// phone turned), or more height than there was so far. known: how tall it got at this width before
    /// (KnownHeights), so that the computer's screen is the same each time from the start.
    mutating func take(_ v: CGSize, known: CGFloat = 0) -> Bool {
        guard v.width > 0, v.height > 0 else { return false }
        if size.width <= 0, known > v.height {
            size = CGSize(width: v.width, height: known)
            return true
        }
        guard size.width <= 0 || abs(v.width - size.width) > 1 || v.height > size.height * 1.03 else { return false }
        size = v
        return true
    }
}

/// The tallest picture area there was at each width, kept between runs. For this version of the app
/// only: another may leave the picture less room. The Android app has the same (KnownHeights).
struct KnownHeights {
    var store = UserDefaults.standard
    var version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""
    private static let key = "desktopHeights"

    private var all: [String: Double] {
        guard let d = store.dictionary(forKey: Self.key), d["version"] as? String == version else { return [:] }
        return d["heights"] as? [String: Double] ?? [:]
    }

    func height(at width: CGFloat) -> CGFloat { all[String(Int(width.rounded()))] ?? 0 }

    func keep(_ size: CGSize) {
        guard size.width > 0, height(at: size.width) != size.height else { return }
        var heights = all
        heights[String(Int(size.width.rounded()))] = Double(size.height)
        store.set(["version": version, "heights": heights] as [String: Any], forKey: Self.key)
    }
}

/// 跟随手机 with an app that won't go as narrow as the phone (QQ, for one): the picture
/// fills the screen's height and slides sideways, so that text is as large as in any other app.
/// Showing all of it made text and buttons too small. The Android app has the same rules (ScreenDrag.kt).
enum WideFill {
    /// The scale that does so, or nil when the picture isn't one of these: the phone's own shape, or a
    /// whole monitor. A single window does however wide it is: some can't be sized at all.
    static func scale(picture: CGSize, screen: CGSize, window: Bool = false) -> CGFloat? {
        guard picture.width > 0, picture.height > 0, screen.width > 0, screen.height > screen.width else { return nil }
        let r = (picture.width / picture.height) / (screen.width / screen.height)
        return r > 1.04 && (window || r <= 2.2) ? screen.height / picture.height : nil
    }

    /// How tall to make a window that stays width points wide, in points: the screen's shape, but no
    /// taller than leaves text readable.
    static func height(width: CGFloat, screen: CGSize) -> CGFloat {
        min(width * screen.height / screen.width, screen.height / 0.65)
    }
}
