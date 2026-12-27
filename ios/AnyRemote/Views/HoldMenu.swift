import SwiftUI
import UIKit

/// Opens `items` in the same `CardPopover` as ⋯ immediately when the 0.45s hold triggers, without
/// waiting for finger release. While the finger is still down, `locked` keeps UIKit's popover from
/// dismissing on that same touch's lift; moving before 0.45s fails the recognizer so scrolling and
/// pull-to-refresh work normally.
struct HoldMenu<Items: View>: ViewModifier {
    var enabled = true
    @ViewBuilder var items: Items
    @State private var shown = false
    @State private var holding = false

    func body(content: Content) -> some View {
        content
            .modifier(CardPopover(shown: $shown, locked: holding) { items })
            .gesture(HoldPress(enabled: enabled, onBegin: {
                HoldGate.held()
                holding = true
                shown = true
            }, onEnd: {
                HoldGate.held()
                DispatchQueue.main.async { holding = false }
            }))
    }
}

/// The recognizer behind `HoldMenu`: UIKit's long press, which can only begin after the finger has
/// been still for the wait; one that moves first fails it, so scrolling and pulling start at once.
private struct HoldPress: UIGestureRecognizerRepresentable {
    let enabled: Bool
    let onBegin: () -> Void
    let onEnd: () -> Void

    final class Coordinator {
        var enabled = true
        var onBegin: () -> Void = {}
        var onEnd: () -> Void = {}
    }

    func makeCoordinator(converter: CoordinateSpaceConverter) -> Coordinator { Coordinator() }

    func makeUIGestureRecognizer(context: Context) -> HoldPressRecognizer {
        let g = HoldPressRecognizer(target: nil, action: nil)
        g.minimumPressDuration = HoldRule.seconds
        g.allowableMovement = HoldRule.slop
        g.cancelsTouchesInView = true
        g.delaysTouchesBegan = false
        return g
    }

    func updateUIGestureRecognizer(_ g: HoldPressRecognizer, context: Context) {
        context.coordinator.enabled = enabled
        context.coordinator.onBegin = onBegin
        context.coordinator.onEnd = onEnd
        if g.isEnabled != enabled { g.isEnabled = enabled }
    }

    func handleUIGestureRecognizerAction(_ g: HoldPressRecognizer, context: Context) {
        let c = context.coordinator
        switch g.state {
        case .began:
            guard c.enabled else { return }
            g.fired = true
            UIImpactFeedbackGenerator(style: .medium).impactOccurred()
            c.onBegin()
        case .ended, .cancelled, .failed:
            if g.fired {
                g.fired = false
                c.onEnd()
            }
        default:
            break
        }
    }
}

/// A long press that never keeps the list from scrolling or being pulled to refresh, nor a card from
/// being swiped sideways: it recognizes alongside anything else that is tracking the touch.
final class HoldPressRecognizer: UILongPressGestureRecognizer, UIGestureRecognizerDelegate {
    /// Whether this hold already opened the menu, so lifting the finger still suppresses the row tap.
    var fired = false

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
