import CoreGraphics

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
    static func held(_ start: CGFloat, length: CGFloat, from lo: CGFloat, to hi: CGFloat) -> CGFloat {
        length > hi - lo ? min(lo, max(hi - length, start)) : (lo + hi - length) / 2
    }
}
