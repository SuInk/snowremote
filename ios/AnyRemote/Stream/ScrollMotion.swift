import CoreGraphics
import Foundation

/// Scroll amounts go to the computer in whole points; what is left over waits for the next one, so
/// a slow drag still scrolls. The Android app has the same rules (ScrollMotion.kt).
struct ScrollRest {
    private var x = 0.0, y = 0.0

    /// Adds (dx, dy) and takes out the whole points there are.
    mutating func take(_ dx: Double, _ dy: Double) -> (Double, Double) {
        x += dx
        y += dy
        let sx = x.rounded(), sy = y.rounded()
        x -= sx
        y -= sy
        return (sx, sy)
    }
}

/// A scroll going on after the finger let go, slowing down as on a phone.
struct ScrollFling {
    static let slowest = 150.0 // points a second: let go slower than this, it stays where it is
    static let fastest = 8000.0
    private static let slowdown = 0.333 // seconds for the speed to fall to about a third
    private static let end = 20.0
    private var vx, vy: Double

    /// vx, vy: how fast the finger scrolled, in the window's points a second. Nil if too slowly.
    init?(vx: Double, vy: Double) {
        let v = hypot(vx, vy)
        guard v.isFinite, v >= Self.slowest else { return nil }
        let k = min(1, Self.fastest / v)
        self.vx = vx * k
        self.vy = vy * k
    }

    /// How far it goes in the next dt seconds; nil once it has come to a stop.
    mutating func step(_ dt: Double) -> (Double, Double)? {
        guard hypot(vx, vy) > Self.end else { return nil }
        let left = exp(-max(0, dt) / Self.slowdown)
        let d = (vx * Self.slowdown * (1 - left), vy * Self.slowdown * (1 - left))
        vx *= left
        vy *= left
        return d
    }
}
