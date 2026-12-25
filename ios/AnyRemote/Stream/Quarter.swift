import SwiftUI

/// Its content turned a quarter clockwise, as 显示方向 turns the picture, in the room it then takes:
/// the bar stays at the phone's narrow edge, and reads upright with the phone held sideways.
private struct QuarterLayout: Layout {
    let on: Bool
    /// What the content is given, as it reads; nil: what there is.
    let room: CGSize?

    private func inside(_ p: ProposedViewSize) -> ProposedViewSize {
        if let room { return ProposedViewSize(room) }
        return on ? ProposedViewSize(width: p.height, height: p.width) : p
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let s = subviews.first?.sizeThatFits(inside(proposal)) else { return .zero }
        return on ? CGSize(width: s.height, height: s.width) : s
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: CGPoint(x: bounds.midX, y: bounds.midY), anchor: .center, proposal: inside(proposal))
    }
}

extension View {
    func quarterTurned(_ on: Bool, room: CGSize? = nil) -> some View {
        QuarterLayout(on: on, room: room) { rotationEffect(.degrees(on ? 90 : 0)) }
    }
}

extension EnvironmentValues {
    /// The bar's words are turned with the picture.
    @Entry var barTurned = false
}
