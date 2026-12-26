import CoreGraphics

/// 自定义: the size, in points, that the computer's screen has while the phone watches it. Kept as
/// "1440x900". The Android app has the same (ScreenSize.kt).
struct ScreenSize: Hashable, Identifiable {
    let width: Int, height: Int

    static let common = [(1280, 800), (1440, 900), (1600, 1000), (1920, 1080), (1024, 768)].map { ScreenSize(width: $0, height: $1) }
    static let standard = common[1]
    /// What a side can be (platform.ExactScreenSize).
    static let sides = 560...1920

    var id: String { saved }
    var saved: String { "\(width)x\(height)" }
    var title: String { "\(width) × \(height)" }

    init(width: Int, height: Int) { (self.width, self.height) = (width, height) }

    /// The size typed in, nil when it can't be had. Even sides, as the computer makes them.
    init?(_ width: String, _ height: String) {
        guard let w = Int(width), let h = Int(height), Self.sides.contains(w), Self.sides.contains(h) else { return nil }
        self.init(width: w & ~1, height: h & ~1)
    }

    static func of(_ own: ComputerPrefs) -> ScreenSize {
        let p = (own.size ?? "").split(separator: "x").map(String.init)
        return (p.count == 2 ? ScreenSize(p[0], p[1]) : nil) ?? standard
    }
}
