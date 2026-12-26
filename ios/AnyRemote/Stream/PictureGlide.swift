import CoreGraphics
import Foundation

/// One side of the picture after the finger let go: it runs on, slowing down, and past the picture's
/// end comes back as on a spring. Scrolling the computer's window is ScrollFling, not this.
struct EdgeGlide {
    private(set) var at: CGFloat
    private var v: CGFloat
    private let lo: CGFloat, hi: CGFloat
    /// The end it springs back to, once it was past it.
    private var end: CGFloat?
    private(set) var done = false

    static let slowest: CGFloat = 60 // points a second: let go slower than this, it stays where it is
    static let fastest: CGFloat = 5000
    private static let slowdown: CGFloat = 0.325 // seconds for the speed to fall to about a third, as the system's
    private static let spring = Spring(stiffness: 190, damping: 19) // under critical: a little past the end and back, in about 0.4 s

    /// - Parameters:
    ///   - at: where it is, perhaps past an end.
    ///   - v: points a second.
    ///   - lo, hi: as far as it may stay.
    init(at: CGFloat, v: CGFloat, from lo: CGFloat, to hi: CGFloat) {
        self.at = at
        self.v = v.isFinite && abs(v) >= Self.slowest ? min(Self.fastest, max(-Self.fastest, v)) : 0
        self.lo = lo
        self.hi = max(lo, hi)
        // Pulled out already, the finger's speed counts for little: the picture was hard to move there.
        if at < lo { end = lo; self.v *= 0.2 } else if at > hi { end = self.hi; self.v *= 0.2 }
        done = end == nil && self.v == 0
    }

    /// Running on, so that a finger put down stops it; not one on its way back from an end.
    var coasting: Bool { !done && end == nil && abs(v) >= Self.slowest }

    mutating func step(_ dt: CGFloat) {
        guard !done, dt > 0 else { return }
        if let end {
            var x = at - end
            Self.spring.step(&x, &v, dt)
            if abs(x) < 0.3, abs(v) < 8 { x = 0; done = true }
            at = end + x
            return
        }
        let left = exp(-dt / Self.slowdown)
        at += v * Self.slowdown * (1 - left)
        v *= left
        if at < lo || at > hi {
            end = at < lo ? lo : hi
            // Fast into the end, it doesn't go far past it.
            v = min(1400, max(-1400, v))
        } else if abs(v) < 12 {
            done = true
        }
    }
}

/// A spring to 0, in steps small enough to be the same at 60 and 120 pictures a second.
struct Spring {
    let stiffness: CGFloat, damping: CGFloat

    func step(_ x: inout CGFloat, _ v: inout CGFloat, _ dt: CGFloat) {
        let n = max(1, (dt / 0.002).rounded(.up)), h = dt / n
        for _ in 0..<Int(n) {
            v += (-stiffness * x - damping * v) * h
            x += v * h
        }
    }
}

/// The picture on its way back from being pinched too far: from one place and size to another, `part`
/// of the way (a little over 1 for a moment).
struct ZoomReturn {
    private var x: CGFloat = 1 // what is left of the way
    private var v: CGFloat = 0
    private(set) var done = false
    private static let spring = Spring(stiffness: 260, damping: 22.5)
    var part: CGFloat { 1 - x }

    mutating func step(_ dt: CGFloat) {
        guard !done, dt > 0 else { return }
        Self.spring.step(&x, &v, dt)
        if abs(x) < 0.001, abs(v) < 0.02 { x = 0; done = true }
    }
}

/// Pinching past the smallest or largest size.
enum ZoomGive {
    private static let room: CGFloat = 0.5 // of the size at the end

    /// The size for fingers that ask for `raw`.
    static func shown(_ raw: CGFloat, from lo: CGFloat, to hi: CGFloat) -> CGFloat {
        if raw > hi { return hi * (1 + Bounce.rubber(raw / hi - 1, room: room)) }
        if raw < lo, raw > 0 { return lo / (1 + Bounce.rubber(lo / raw - 1, room: room)) }
        return raw > 0 ? raw : lo
    }

    /// What the fingers asked for to be at `shown`.
    static func raw(_ shown: CGFloat, from lo: CGFloat, to hi: CGFloat) -> CGFloat {
        if shown > hi { return hi * (1 + Bounce.unrubber(shown / hi - 1, room: room)) }
        if shown < lo, shown > 0 { return lo / (1 + Bounce.unrubber(lo / shown - 1, room: room)) }
        return shown
    }
}

extension ScreenDrag {
    /// Where a side of the picture starts once a finger moved it on to `wanted`, `length` long: past its
    /// ends it follows less and less. `start`, `was`: where it started and how long it was before, perhaps
    /// past an end already.
    static func pulled(_ start: CGFloat, was: CGFloat, to wanted: CGFloat, length: CGFloat, from lo: CGFloat, to hi: CGFloat) -> CGFloat {
        guard length > hi - lo + 1 else { return held(wanted, length: length, from: lo, to: hi) }
        let over = was > hi - lo + 1 ? start - held(start, length: was, from: lo, to: hi) : 0
        let raw = wanted - over + Bounce.unrubber(over, room: hi - lo)
        let end = held(raw, length: length, from: lo, to: hi)
        return end + Bounce.rubber(raw - end, room: hi - lo)
    }
}
