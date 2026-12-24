import CoreGraphics

/// The phone keyboard's own way to move the caret, a finger held on the space bar and slid, turned
/// into arrow keys for the computer.
struct CaretSlide {
    /// How far the finger goes for one letter, and for one line.
    static let letter: CGFloat = 9
    static let line: CGFloat = 24

    private var last: CGPoint
    private var rest = CGPoint.zero

    init(at p: CGPoint) { last = p }

    /// The arrow keys for the finger's move to p, in order. What falls short of a step counts
    /// towards the next, so neither a slow slide nor a quick one loses any of its way.
    mutating func move(to p: CGPoint) -> [String] {
        rest.x += p.x - last.x
        rest.y += p.y - last.y
        last = p
        let across = Int(rest.x / Self.letter), down = Int(rest.y / Self.line)
        rest.x -= CGFloat(across) * Self.letter
        rest.y -= CGFloat(down) * Self.line
        // A step one way drops what had gathered the other way: a finger sliding along a line
        // always slants a little, and mustn't end up on the next one.
        if abs(across) > abs(down) { rest.y = 0 } else if down != 0 { rest.x = 0 }
        return Array(repeating: down < 0 ? "up" : "down", count: abs(down))
            + Array(repeating: across < 0 ? "left" : "right", count: abs(across))
    }
}
