import UIKit

/// What the computer's mouse pointer looks like (protocol.PointerShape): an arrow, the bar over
/// text, a hand over a link. Sizes are in points; the hot spot is the point that clicks.
final class PointerPicture {
    let image: CGImage
    let size: CGSize
    let hotSpot: CGPoint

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
