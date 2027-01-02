// Run on macOS with swiftc -swift-version 5 internal/platform/darwin/anyremote_darwin.swift scripts/test-phone-fit.swift -o /tmp/test-phone-fit && /tmp/test-phone-fit
import CoreGraphics

@main
enum PhoneFitTests {
    static func main() {
        let screen = CGRect(x: 0, y: 0, width: 590, height: 1040)
        let squeezed = CGRect(x: 0, y: 30, width: 590, height: 900)
        let full = CGRect(x: 0, y: 30, width: 590, height: 970)
        let original = CGRect(x: 50, y: 40, width: 580, height: 900)
        func fit(_ now: CGRect, _ was: CGRect) -> CGRect? {
            phoneFittedFrame(now: now, was: was, screen: screen, top: 30, bottom: 1000)
        }
        // The Dock initially ends at the window edge, then shrinks.
        precondition(!phoneHasBottomGap(squeezed, screen: screen, top: 30, bottom: 930))
        precondition(phoneHasBottomGap(squeezed, screen: screen, top: 30, bottom: 1000))
        precondition(fit(squeezed, squeezed) == full)
        precondition(fit(squeezed, original) == full)
        precondition(fit(full, original) == nil)
        precondition(!phoneHasBottomGap(full, screen: screen, top: 30, bottom: 1000))
        // A late window already fits horizontally. Leave panels and smaller windows alone.
        precondition(phoneSpansScreen(squeezed, screen: screen))
        precondition(phoneHasBottomGap(squeezed.offsetBy(dx: 0, dy: 3), screen: screen, top: 30, bottom: 1000))
        precondition(!phoneSpansScreen(CGRect(x: 0, y: 30, width: 590, height: 180), screen: screen))
        precondition(!phoneSpansScreen(squeezed.offsetBy(dx: 0, dy: 80), screen: screen))
        let small = CGRect(x: 10, y: 30, width: 440, height: 650)
        precondition(fit(small, small) == nil)
        // Away grace (5 minutes): stays up until 300s, restores immediately on local input or explicit stop.
        precondition(!phoneScreenGoes(idle: 299, usedAgo: 600, window: false, asleep: false, restoreNow: false, grace: 300))
        precondition(phoneScreenGoes(idle: 300, usedAgo: 600, window: false, asleep: false, restoreNow: false, grace: 300))
        precondition(phoneScreenGoes(idle: 2, usedAgo: 1, window: false, asleep: false, restoreNow: false, grace: 300))
        precondition(phoneScreenGoes(idle: 0, usedAgo: 600, window: false, asleep: false, restoreNow: true, grace: 300))
        print("Phone fit tests passed")
    }
}
