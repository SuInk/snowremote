import SwiftUI
import UIKit

/// The lower half in handheld mode: a trackpad that moves a cursor over the window above.
///   one finger — move the cursor; tap — click; two-finger tap — right click; two fingers — scroll;
///   buttons — click, right click, double click, and drag lock (hold the button while moving).
struct TrackpadPanel: View {
    @ObservedObject var session: StreamSession
    @State private var dragLock = false

    var body: some View {
        VStack(spacing: 12) {
            TrackpadSurface(session: session, dragLock: dragLock)
                .clipShape(RoundedRectangle(cornerRadius: 22, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 22, style: .continuous)
                        .strokeBorder(Color.white.opacity(0.12))
                )
                .overlay(alignment: .bottom) {
                    Text("单指移动光标 · 轻点点击 · 双指滚动")
                        .font(.caption)
                        .foregroundStyle(Color.white.opacity(0.35))
                        .padding(.bottom, 10)
                        .allowsHitTesting(false)
                }
            HStack(spacing: 10) {
                padButton("左键") { session.click(at: session.cursor) }
                padButton("右键") { session.click(at: session.cursor, button: 1) }
                padButton("双击") { session.doubleClick(at: session.cursor) }
                padButton(dragLock ? "松开" : "拖动", active: dragLock) {
                    dragLock.toggle()
                    if dragLock { session.mouseDown(at: session.cursor) } else { session.mouseUp(at: session.cursor) }
                }
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
    }

    private func padButton(_ title: String, active: Bool = false, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(title)
                .font(.subheadline.weight(.semibold))
                .frame(maxWidth: .infinity, minHeight: 40)
        }
        .glassButtonStyle()
        .tint(active ? .accentColor : .white)
    }
}

private struct TrackpadSurface: UIViewRepresentable {
    @ObservedObject var session: StreamSession
    var dragLock: Bool

    func makeUIView(context: Context) -> TrackpadUIView {
        let v = TrackpadUIView()
        v.session = session
        return v
    }

    func updateUIView(_ v: TrackpadUIView, context: Context) {
        v.dragLock = dragLock
        v.session = session
    }
}

final class TrackpadUIView: UIView {
    weak var session: StreamSession?
    var dragLock = false

    override init(frame: CGRect) {
        super.init(frame: frame)
        backgroundColor = UIColor(white: 1, alpha: 0.06)
        let move = UIPanGestureRecognizer(target: self, action: #selector(handleMove(_:)))
        move.maximumNumberOfTouches = 1
        let scroll = UIPanGestureRecognizer(target: self, action: #selector(handleScroll(_:)))
        scroll.minimumNumberOfTouches = 2
        let tap = UITapGestureRecognizer(target: self, action: #selector(handleTap))
        let twoTap = UITapGestureRecognizer(target: self, action: #selector(handleTwoTap))
        twoTap.numberOfTouchesRequired = 2
        for g in [move, scroll, tap, twoTap] { addGestureRecognizer(g) }
    }

    required init?(coder: NSCoder) { fatalError("unused") }

    @MainActor @objc private func handleMove(_ g: UIPanGestureRecognizer) {
        guard let s = session else { return }
        let t = g.translation(in: self)
        g.setTranslation(.zero, in: self)
        let v = g.velocity(in: self)
        let accel = 1 + min(2.5, hypot(v.x, v.y) / 900) // faster swipes go further, as on a Mac trackpad
        let w = max(s.liveWindow.bounds.width, 1), h = max(s.liveWindow.bounds.height, 1)
        let k = 1.6 * accel
        var c = s.cursor
        c.x = min(1, max(0, c.x + t.x * k / w))
        c.y = min(1, max(0, c.y + t.y * k / h))
        s.cursor = c
        if dragLock { s.mouseDrag(to: c) } else { s.mouseMove(to: c) }
    }

    @MainActor @objc private func handleScroll(_ g: UIPanGestureRecognizer) {
        guard let s = session else { return }
        let t = g.translation(in: self)
        g.setTranslation(.zero, in: self)
        s.scroll(at: s.cursor, dx: Double(t.x) * 2, dy: Double(t.y) * 2)
        if g.state == .ended {
            let v = g.velocity(in: self)
            s.fling(at: s.cursor, vx: Double(v.x) * 2, vy: Double(v.y) * 2)
        }
    }

    private var stoppedFling = false

    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
        let stopped = session?.stopFling() == true
        if stopped || event?.allTouches?.count == touches.count { stoppedFling = stopped }
        super.touchesBegan(touches, with: event)
    }

    @MainActor @objc private func handleTap() {
        guard let s = session, !stoppedFling else { return } // it stopped the scroll: not a click
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        s.click(at: s.cursor)
    }

    @MainActor @objc private func handleTwoTap() {
        guard let s = session, !stoppedFling else { return }
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        s.click(at: s.cursor, button: 1)
    }
}
