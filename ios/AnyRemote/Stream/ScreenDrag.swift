import Foundation

/// What one finger dragged over the picture does in touch mode. Decided once, as the drag starts,
/// and kept until the finger lifts, so a slanting drag never switches between the two. The Android
/// app has the same rules (ScreenDrag.kt).
enum ScreenDrag: Equatable {
    case movePicture   // sideways across the part of the picture past the screen's sides
    case pullPicture   // from the top or bottom edge, pulls a vertically overflowing picture back in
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

    /// Where a side of the picture `length` long starts in `lo...hi` above the keyboard, starting
    /// from `before` (its start before the keyboard) and moving only as far as needed to keep `tap`
    /// (0–1 along the picture) clear of the edges. Without a tap, stays at `before` (the top, at 1x).
    static func keyboardStart(before: CGFloat, length: CGFloat, from lo: CGFloat, to hi: CGFloat, tap: CGFloat?) -> CGFloat {
        let room = hi - lo
        guard length > room, room > 0 else { return (lo + hi - length) / 2 }
        guard let tap else { return held(before, length: length, from: lo, to: hi) }
        let bottomMargin = min(72, room * 0.25)
        let topMargin = min(36, room * 0.15)
        let y = before + tap * length
        var shift: CGFloat = 0
        if y > hi - bottomMargin {
            shift = (hi - bottomMargin) - y
        } else if y < lo + topMargin {
            shift = (lo + topMargin) - y
        }
        return held(before + shift, length: length, from: lo, to: hi)
    }

    /// Whether a one-finger drag starting at `at` inside `lo...hi` pulls an overflowing picture back
    /// into view (such as pulling a browser's address bar down from above the viewport while the
    /// keyboard is up) instead of scrolling the window's content.
    static func edgePull(at: CGFloat, from lo: CGFloat, to hi: CGFloat, along: CGFloat, across: CGFloat, startHidden: Bool, endHidden: Bool) -> Bool {
        let room = hi - lo
        guard room > 0, abs(across) > abs(along) * 1.2 else { return false }
        let zone = min(56, room * 0.18)
        if across > 0, startHidden, at <= lo + zone { return true }
        if across < 0, endHidden, at >= hi - zone { return true }
        return false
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

    func height(at width: CGFloat) -> CGFloat { all[Self.name(width)] ?? 0 }

    private static func name(_ width: CGFloat) -> String { "\(Int(width.rounded()))" }

    func keep(_ size: CGSize) {
        guard size.width > 0, height(at: size.width) != size.height else { return }
        var heights = all
        heights[Self.name(size.width)] = Double(size.height)
        store.set(["version": version, "heights": heights] as [String: Any], forKey: Self.key)
    }
}

/// A picture with as many pixels as the screen has there, give or take the rounding of its sides, is
/// drawn pixel for pixel: stretched by even one of them, small text blurs.
enum PixelFit {
    /// Where it goes, or nil when it has another size. bounds and the answer are in points.
    static func rect(picture: CGSize, in bounds: CGRect, scale: CGFloat) -> CGRect? {
        guard scale > 0, abs(picture.width - bounds.width * scale) <= 6, abs(picture.height - bounds.height * scale) <= 6 else { return nil }
        func side(_ from: CGFloat, _ room: CGFloat, _ pixels: CGFloat) -> CGFloat {
            ((from * scale).rounded() + ((room * scale - pixels) / 2).rounded(.down)) / scale
        }
        return CGRect(x: side(bounds.minX, bounds.width, picture.width), y: side(bounds.minY, bounds.height, picture.height),
                      width: picture.width / scale, height: picture.height / scale)
    }
}

/// How much the computer's phone-shaped screen has on it: more makes everything on it smaller. The
/// Android app has the same (ScreenDrag.kt).
enum ScreenRoom: String, CaseIterable, Identifiable {
    case large, medium, wide

    var id: String { rawValue }

    var title: String {
        switch self {
        case .large: return "大字"
        case .medium: return "适中"
        case .wide: return "更宽"
        }
    }

    static func of(_ own: ComputerPrefs, macWindowScale: CGFloat) -> ScreenRoom {
        ScreenRoom(rawValue: own.room ?? "") ?? (macWindowScale >= 3 ? .wide : .large)
    }

    /// Single-window logical width in portrait 跟随手机 mode: narrower logical width renders larger text on the phone.
    var windowWidth: Double {
        switch self {
        case .large: return 420
        case .medium: return 500
        case .wide: return 600
        }
    }

    /// Single-window logical height in landscape 跟随手机 mode.
    var windowLandscapeHeight: Double {
        switch self {
        case .large: return 520
        case .medium: return 600
        case .wide: return 720
        }
    }

    /// Minimum text scale floor when an app enforces a wider minimum window width (WideFill).
    var minReadableScale: CGFloat {
        switch self {
        case .large: return 0.80
        case .medium: return 0.65
        case .wide: return 0.55
        }
    }

    /// Target logical window size (points) for single-window 跟随手机 reflow in an oriented viewport.
    func windowReflow(for area: CGSize, macWindowScale: CGFloat = 0) -> (Double, Double) {
        guard area.width > 0, area.height > 0 else {
            return (windowWidth, (windowWidth * 1.64).rounded())
        }
        if area.width > area.height {
            let h = windowLandscapeHeight
            return (min(1680, (h * Double(area.width / area.height)).rounded()), h)
        }
        // On a Retina Mac each point supplies two pixels. Match a 3x phone's
        // portrait width without making Wide narrower than Medium on small panes.
        let native = (area.width * macWindowScale / 2).rounded(.up)
        let w = self == .wide && macWindowScale >= 3 && (540...700).contains(native) ? native : windowWidth
        let h = (w * Double(area.height / area.width)).rounded()
        return (w, min(1360, max(windowLandscapeHeight, h)))
    }

    /// The longest side the computer makes such a screen (platform.exactScreenMax).
    private static let longest = 1920.0

    /// The computer's screen for a picture area of this size, in points. At 大字 two of its pixels for each
    /// of its points are the phone's own pixels, where that is about 600 points across: a picture that
    /// isn't scaled is as sharp as the phone's own. Other devices get 600.
    func screen(for area: CGSize, scale: CGFloat) -> (Int, Int) {
        guard area.width > 0, area.height > 0 else { return (0, 0) }
        let short = min(area.width, area.height), long = max(area.width, area.height)
        let native = short * scale / 2
        let base = (560...700).contains(native) ? native : 600
        var across: Double
        switch self {
        case .large: across = base
        case .medium: across = base * 4 / 3
        case .wide: across = base * 5 / 3
        }
        across = min(across, Self.longest * short / long)
        func even(_ v: Double) -> Int { Int((v / 2).rounded()) * 2 }
        let s = even(across), l = min(Int(Self.longest), even(across * long / short))
        return area.width <= area.height ? (s, l) : (l, s)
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
    static func height(width: CGFloat, screen: CGSize, room: ScreenRoom = .medium) -> CGFloat {
        min(width * screen.height / screen.width, screen.height / room.minReadableScale)
    }
}
