import CoreGraphics

/// 画面比例: a shape for the computer's screen, or for one window of it, while the phone watches: a
/// common one, at a size text is easy to read at, or a size typed in. Kept as its size in points,
/// "1280x720". The Android app has the same ones (DisplayRatio.kt).
struct DisplayRatio: Identifiable, Equatable {
    let title: String
    let size: String
    var id: String { size }

    static let all = [
        DisplayRatio(title: "16:9", size: "1280x720"),
        DisplayRatio(title: "16:10", size: "1280x800"),
        DisplayRatio(title: "4:3", size: "1024x768"),
        DisplayRatio(title: "3:2", size: "1200x800"),
        DisplayRatio(title: "21:9", size: "1680x720"),
        DisplayRatio(title: "1:1", size: "900x900"),
        DisplayRatio(title: "3:4", size: "768x1024"),
        DisplayRatio(title: "9:16", size: "720x1280"),
    ]

    /// What a side can be: the Mac's virtual screen goes no further (platform.exactScreenMax).
    static let sides = 640...1920

    static func parse(_ s: String?) -> (Int, Int)? {
        let p = (s ?? "").split(separator: "x").compactMap { Int($0) }
        return p.count == 2 && p[0] > 0 && p[1] > 0 ? (p[0], p[1]) : nil
    }

    static func isCustom(_ s: String?) -> Bool { parse(s) != nil && !all.contains { $0.size == s } }

    /// "16:9", a size of the user's own as "1440×900", or 原来的.
    static func name(_ s: String?) -> String {
        guard let (w, h) = parse(s) else { return "原来的" }
        return all.first { $0.size == s }?.title ?? "\(w)×\(h)"
    }

    /// The size typed in, "1500x1000", nil when it can't be had. Even sides, as the computer makes them.
    static func typed(_ width: String, _ height: String) -> String? {
        guard let w = Int(width), let h = Int(height), sides.contains(w), sides.contains(h) else { return nil }
        return "\(w & ~1)x\(h & ~1)"
    }

    /// The size for a window on a screen this big: smaller in the same shape where it wouldn't fit
    /// (the menu bar and the Dock need some of the height).
    static func window(_ s: String?, on screen: CGSize) -> (Double, Double)? {
        guard let (w, h) = parse(s) else { return nil }
        let k = screen.width > 0 && screen.height > 120
            ? min(1, screen.width / CGFloat(w), (screen.height - 100) / CGFloat(h)) : 1
        return ((CGFloat(w) * k).rounded(), (CGFloat(h) * k).rounded())
    }
}
