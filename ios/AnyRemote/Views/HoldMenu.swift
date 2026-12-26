import SwiftUI
import UIKit

/// A long press that waits for the finger to be let go, as a list needs: while the finger is down,
/// moving it scrolls or pulls the page. A system `.contextMenu` opens once it has been held half a
/// second and from then on owns the touch, so a pull that starts with a moment's pause refreshes
/// nothing and brings up a menu instead. Here only a still hold, let go still, opens `items`, in
/// the same popover as the ⋯ menus; a finger that moves — even after the wait — is a scroll, and
/// the list's own pull to refresh has it.
struct HoldMenu<Items: View>: ViewModifier {
    var enabled = true
    @ViewBuilder var items: Items
    @State private var shown = false

    func body(content: Content) -> some View {
        content
            .modifier(CardPopover(shown: $shown) { items })
            .gesture(HoldPress(enabled: enabled) {
                HoldGate.held()
                shown = true
            })
    }
}

/// The recognizer behind `HoldMenu`: UIKit's long press, which can only begin after the finger has
/// been still for the wait; one that moves first fails it, so scrolling and pulling start at once.
private struct HoldPress: UIGestureRecognizerRepresentable {
    let enabled: Bool
    let onOpen: () -> Void

    final class Coordinator {
        var enabled = true
        var moved = false
        var onOpen: () -> Void = {}
    }

    func makeCoordinator(converter: CoordinateSpaceConverter) -> Coordinator { Coordinator() }

    func makeUIGestureRecognizer(context: Context) -> HoldPressRecognizer {
        let g = HoldPressRecognizer(target: nil, action: nil)
        g.minimumPressDuration = HoldRule.seconds
        g.allowableMovement = HoldRule.slop
        g.cancelsTouchesInView = false
        g.delaysTouchesBegan = false
        return g
    }

    func updateUIGestureRecognizer(_ g: HoldPressRecognizer, context: Context) {
        context.coordinator.enabled = enabled
        context.coordinator.onOpen = onOpen
        if g.isEnabled != enabled { g.isEnabled = enabled }
    }

    func handleUIGestureRecognizerAction(_ g: HoldPressRecognizer, context: Context) {
        let c = context.coordinator
        switch g.state {
        case .began:
            guard c.enabled else { return }
            c.moved = false
            g.still = g.location(in: g.view)
            UIImpactFeedbackGenerator(style: .medium).impactOccurred()
        case .changed:
            guard let still = g.still else { return }
            let p = g.location(in: g.view)
            if HoldRule.moves(CGSize(width: p.x - still.x, height: p.y - still.y)) { c.moved = true }
        case .ended:
            let open = c.enabled && HoldRule.opens(ready: g.still != nil, moved: c.moved)
            c.moved = false
            g.still = nil
            if open { c.onOpen() }
        default:
            c.moved = false
            g.still = nil
        }
    }
}

/// A long press that never keeps the list from scrolling or being pulled to refresh, nor a card from
/// being swiped sideways: it recognizes alongside anything else that is tracking the touch.
final class HoldPressRecognizer: UILongPressGestureRecognizer, UIGestureRecognizerDelegate {
    /// Where the finger was when the wait was over; for telling a held finger from one that is dragging.
    var still: CGPoint?

    override init(target: Any?, action: Selector?) {
        super.init(target: target, action: action)
        delegate = self
    }

    func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool { true }
    func gestureRecognizer(_ g: UIGestureRecognizer, shouldBeRequiredToFailBy other: UIGestureRecognizer) -> Bool { false }
    func gestureRecognizer(_ g: UIGestureRecognizer, shouldRequireFailureOf other: UIGestureRecognizer) -> Bool { false }

    override func canPrevent(_ preventedGestureRecognizer: UIGestureRecognizer) -> Bool { false }
    override func canBePrevented(by preventingGestureRecognizer: UIGestureRecognizer) -> Bool { false }
}

/// A row that has been held for its menu: SwiftUI still lets its own tap through when the finger
/// lifts, and that isn't what the hold meant. So a tap so soon after a hold doesn't count, as with
/// a card swipe that just ended.
enum HoldGate {
    @MainActor private static var until = Date.distantPast

    @MainActor static func held() { until = Date().addingTimeInterval(0.5) }

    @MainActor static var justHeld: Bool { Date() < until }
}

/// What a hold decides: when the finger has strayed too far to be holding, and when letting go opens.
enum HoldRule {
    /// As long as a system long press.
    static let seconds: TimeInterval = 0.45
    /// How far the finger may stray while it waits: the "a hand isn't quite still" the screen's drag uses.
    static let slop: CGFloat = 12

    static func moves(_ t: CGSize) -> Bool { hypot(t.width, t.height) > slop }
    static func opens(ready: Bool, moved: Bool) -> Bool { ready && !moved }
}

extension View {
    /// Holding still on this view and letting go opens `items` in a popover, like ⋯ does. Moving the
    /// finger scrolls or pulls the list instead, and opens nothing.
    func holdMenu<Items: View>(enabled: Bool = true, @ViewBuilder _ items: () -> Items) -> some View {
        modifier(HoldMenu(enabled: enabled, items: items))
    }
}
