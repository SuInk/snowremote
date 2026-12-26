import SwiftUI
import UIKit

/// How things give and spring back: buttons under a finger, panels coming up, cards and the picture
/// pulled past their ends. All of it in one place, and still with 减弱动态效果 on. What is typed, the
/// pointer and scrolling the computer have none: there it would feel like lag.
enum Bounce {
    static var still: Bool { UIAccessibility.isReduceMotionEnabled }

    /// Down under the finger, at once; and back up, a little past where it was.
    static let down = Animation.spring(duration: 0.16, bounce: 0)
    static let up = Animation.spring(duration: 0.38, bounce: 0.45)
    /// A press shorter than this still goes down this long, or a quick tap would show nothing.
    static let shortest = 0.09

    static var panel: Animation { still ? .easeOut(duration: 0.15) : .spring(duration: 0.34, bounce: 0.28) }
    static var card: Animation { still ? .snappy : .spring(duration: 0.38, bounce: 0.3) }

    /// How far something pulled `over` its end goes: less and less, never as far as `room`. The system's
    /// own scrolling has the same curve.
    static func rubber(_ over: CGFloat, room: CGFloat) -> CGFloat {
        guard room > 0 else { return 0 }
        let far = (1 - 1 / (abs(over) * 0.55 / room + 1)) * room
        return over < 0 ? -far : far
    }

    /// How far it was pulled to be `shown` over its end.
    static func unrubber(_ shown: CGFloat, room: CGFloat) -> CGFloat {
        guard room > 0 else { return 0 }
        let far = min(abs(shown), room * 0.99)
        let pulled = room / 0.55 * (1 / (1 - far / room) - 1)
        return shown < 0 ? -pulled : pulled
    }
}

/// `.plain`, but it gives under the finger.
struct BouncyButtonStyle: ButtonStyle {
    /// How small it gets: large things less, or their edges would jump.
    var scale: CGFloat = 0.94

    func makeBody(configuration: Configuration) -> some View {
        Pressed(label: configuration.label, pressed: configuration.isPressed, scale: scale)
    }

    private struct Pressed<Label: View>: View {
        let label: Label
        let pressed: Bool
        let scale: CGFloat
        @Environment(\.isEnabled) private var enabled
        @Environment(\.accessibilityReduceMotion) private var still
        @State private var down = false
        @State private var since = Date.distantPast
        @State private var rising: Task<Void, Never>?

        /// A card swiped aside isn't being pressed any more.
        private var shown: Bool { down && !CardSwipes.shared.dragging }

        var body: some View {
            label
                .animation(shown ? Bounce.down : Bounce.up) {
                    $0.scaleEffect(shown && !still ? scale : 1).opacity(enabled ? (shown ? 0.8 : 1) : 0.4)
                }
                .onChange(of: pressed) { _, on in
                    rising?.cancel()
                    if on {
                        since = Date()
                        down = true
                        return
                    }
                    let left = Bounce.shortest - Date().timeIntervalSince(since)
                    guard left > 0 else { return down = false }
                    rising = Task {
                        try? await Task.sleep(for: .seconds(left))
                        if !Task.isCancelled { down = false }
                    }
                }
        }
    }
}

extension ButtonStyle where Self == BouncyButtonStyle {
    /// Tiles, chips and buttons with words.
    static var bouncy: BouncyButtonStyle { BouncyButtonStyle() }
    /// Icons alone.
    static var bouncyIcon: BouncyButtonStyle { BouncyButtonStyle(scale: 0.86) }
    /// As wide as the screen: cards and rows.
    static var bouncyCard: BouncyButtonStyle { BouncyButtonStyle(scale: 0.97) }
}

extension AnyTransition {
    /// A panel over the row at the bottom comes up out of it, and goes without a bounce.
    static var panel: AnyTransition {
        guard !Bounce.still else { return .opacity }
        return .asymmetric(
            insertion: .scale(scale: 0.86, anchor: .bottom).combined(with: .offset(y: 24)).combined(with: .opacity).animation(Bounce.panel),
            removal: .scale(scale: 0.94, anchor: .bottom).combined(with: .offset(y: 12)).combined(with: .opacity).animation(.easeOut(duration: 0.15)))
    }
}
