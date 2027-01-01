import SwiftUI

/// How a locked computer moves, the same in all three apps (lock_motion.go, LockMotion.kt): the lock is
/// still while locked, breathes while unlocking, shakes when that fails, and once unlocked opens, stays
/// a moment and fades as the picture clears.
enum LockMotion {
    static let breath = 0.7 // seconds out, and again back in
    static let dimmed = 0.45
    static let shake = 0.44
    static let hold = 0.45
    static let fade = 0.26

    static var fading: Animation { .easeOut(duration: fade) }

    /// How strong the breathing lock shows, `t` seconds after it began.
    static func breathOpacity(_ t: Double) -> Double {
        1 - (1 - dimmed) * (1 - cos(max(0, t) / breath * .pi)) / 2
    }

    /// How far to the side a failure's shake is, `t` seconds after it: nothing once it is over.
    static func shakeOffset(_ t: Double) -> CGFloat {
        guard t >= 0, t < shake else { return 0 }
        return CGFloat(sin(t * 44) * exp(-t * 6.5) * 12)
    }
}

/// Where the computer's lock is.
enum LockPhase: Equatable {
    case locked, working, opened

    /// Opened as soon as the computer says so, in its answer or (a moment later) its state: a banner on
    /// its way out never shows its lock closed again.
    init(host: HostInfo?, status: UnlockStatus?) {
        if let host, !host.screenLocked || status?.phase == .done {
            self = .opened
        } else {
            self = status?.phase == .working ? .working : .locked
        }
    }

    var title: String {
        switch self {
        case .locked: say("电脑已锁屏", "Computer is locked")
        case .working: say("正在解锁…", "Unlocking…")
        case .opened: say("电脑已解锁", "Computer is unlocked")
        }
    }
}

struct LockGlyph: View {
    let phase: LockPhase
    @Environment(\.accessibilityReduceMotion) private var still
    @State private var since = Date()

    var body: some View {
        // From the clock: a repeating animation stops for good when another one runs into it.
        TimelineView(.animation(paused: phase != .working)) { now in
            Image(systemName: phase == .opened ? "lock.open.fill" : "lock.fill")
                .contentTransition(.symbolEffect(.replace))
                .foregroundStyle(phase == .opened ? Color.green : Color.orange)
                .scaleEffect(phase == .opened && !still ? 1.15 : 1)
                .animation(.spring(duration: 0.4, bounce: 0.3), value: phase)
                .opacity(phase == .working ? LockMotion.breathOpacity(now.date.timeIntervalSince(since)) : 1)
        }
        .onChange(of: phase) { _, _ in since = Date() }
    }
}

/// Moves its view as `runs` goes up by one: a whole shake.
private struct ShakeEffect: GeometryEffect {
    var runs: Double
    var animatableData: Double {
        get { runs }
        set { runs = newValue }
    }

    func effectValue(size: CGSize) -> ProjectionTransform {
        let t = (runs - runs.rounded(.down)) * LockMotion.shake
        return ProjectionTransform(CGAffineTransform(translationX: LockMotion.shakeOffset(t), y: 0))
    }
}

private struct LockShake: ViewModifier {
    let failures: Int
    @Environment(\.accessibilityReduceMotion) private var still
    @State private var runs = 0.0

    func body(content: Content) -> some View {
        content
            .modifier(ShakeEffect(runs: runs))
            .onChange(of: failures) { _, _ in
                guard !still else { return }
                withAnimation(.linear(duration: LockMotion.shake)) { runs += 1 }
            }
    }
}

extension View {
    /// Shakes each time `failures` changes.
    func lockShake(_ failures: Int) -> some View { modifier(LockShake(failures: failures)) }
}
