import UIKit

/// What the computer's mouse pointer looks like (protocol.PointerShape): an arrow, the bar over
/// text, a hand over a link. Sizes are in points; the hot spot is the point that clicks.
final class PointerPicture {
    let image: CGImage
    let size: CGSize
    let hotSpot: CGPoint

    /// How large the pointer is drawn: as small as the picture shows the computer, so that it covers
    /// no more than it does there, but never too small to find, nor larger than on the computer.
    /// shown and window are how wide the window is on the phone and on the computer.
    static func scale(shown: CGFloat, window: CGFloat) -> CGFloat {
        guard shown > 0, window > 0 else { return 1 }
        return min(1, max(0.6, shown / window))
    }

    /// Nil when the computer doesn't say.
    init?(json: Data) {
        struct Shape: Decodable {
            let png: Data?
            let width, height, hot_x, hot_y: Double
        }
        guard let s = try? JSONDecoder().decode(Shape.self, from: json), let png = s.png,
              s.width > 0, s.height > 0, let image = UIImage(data: png)?.cgImage else { return nil }
        self.image = image
        size = CGSize(width: s.width, height: s.height)
        hotSpot = CGPoint(x: s.hot_x, y: s.hot_y)
    }
}
