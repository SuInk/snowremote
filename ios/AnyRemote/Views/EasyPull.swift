import SwiftUI
import UIKit

/// `.refreshable`, but a short pull does it: the system's own takes most of the screen, and doesn't start
/// from the page's title at all.
extension View {
    func easyRefresh(_ action: @escaping @MainActor @Sendable () async -> Void) -> some View {
        refreshable { await action() }.background(EasyPull())
    }
}

/// How far the page has to have come down when the finger lets go.
enum PullRule {
    static let far: CGFloat = 40

    static func refreshes(shown: CGFloat, busy: Bool) -> Bool { !busy && shown >= far }
}

/// Finds the list it lies behind, and refreshes it, with the system's own spinner, when let go far enough down.
private struct EasyPull: UIViewRepresentable {
    func makeUIView(context: Context) -> Finder { Finder() }
    func updateUIView(_ view: Finder, context: Context) { view.look() }
    static func dismantleUIView(_ view: Finder, coordinator: ()) { view.leave() }

    final class Finder: UIView, UIGestureRecognizerDelegate {
        private weak var list: UIScrollView?
        private weak var bar: UINavigationBar?
        private var looking: Task<Void, Never>?
        private var offsetObservation: NSKeyValueObservation?
        private var boundsObservation: NSKeyValueObservation?
        private var lastWidth: CGFloat = 0
        private var snappingHorizontal = false
        private lazy var onBar: UIPanGestureRecognizer = {
            let pan = UIPanGestureRecognizer(target: self, action: #selector(barPulled))
            pan.delegate = self
            return pan
        }()

        init() {
            super.init(frame: .zero)
            isUserInteractionEnabled = false
        }

        @available(*, unavailable) required init?(coder: NSCoder) { fatalError() }

        deinit {
            offsetObservation?.invalidate()
            boundsObservation?.invalidate()
        }

        override func didMoveToWindow() {
            super.didMoveToWindow()
            if window == nil { leave() } else { look() }
        }

        override func layoutSubviews() {
            super.layoutSubviews()
            look()
            snapHorizontalOffset()
        }

        /// The list comes with the page, its spinner sometimes a moment later: looks again until both are there.
        func look() {
            looking?.cancel()
            looking = Task { [weak self] in
                for _ in 0..<40 {
                    await Task.yield()
                    guard let self, !Task.isCancelled, window != nil else { return }
                    attach()
                    if list != nil, bar != nil { return }
                    try? await Task.sleep(for: .milliseconds(150))
                }
            }
        }

        func leave() {
            looking?.cancel()
            drop()
        }

        private func drop() {
            offsetObservation?.invalidate()
            offsetObservation = nil
            boundsObservation?.invalidate()
            boundsObservation = nil
            list?.panGestureRecognizer.removeTarget(self, action: #selector(listPulled))
            list = nil
            bar?.removeGestureRecognizer(onBar)
            bar = nil
        }

        private func attach() {
            guard window != nil else { return }
            if list?.window == nil || list?.refreshControl == nil {
                drop()
                var up = superview
                while let v = up, list == nil {
                    list = Self.list(in: v)
                    up = v.superview
                }
                if let list {
                    list.panGestureRecognizer.addTarget(self, action: #selector(listPulled))
                    offsetObservation = list.observe(\.contentOffset, options: [.new]) { [weak self] _, _ in
                        MainActor.assumeIsolated { self?.snapHorizontalOffset() }
                    }
                    boundsObservation = list.observe(\.bounds, options: [.new]) { [weak self] _, _ in
                        MainActor.assumeIsolated {
                            self?.snapHorizontalOffset()
                            DispatchQueue.main.async { self?.snapHorizontalOffset() }
                        }
                    }
                    snapHorizontalOffset()
                }
            }
            guard let list, bar?.window == nil else { return }
            var next: UIResponder? = list
            while let r = next, !(r is UINavigationController) { next = r.next }
            bar = (next as? UINavigationController)?.navigationBar
            bar?.addGestureRecognizer(onBar)
        }

        /// Returning from a landscape full-screen cover to a portrait vertical List can leave
        /// UICollectionView's contentOffset.x shifted by the old horizontal safe-area inset or
        /// keep stale horizontal layout attributes from the wider orientation.
        private func snapHorizontalOffset() {
            guard let list, !snappingHorizontal else { return }
            let width = list.bounds.width
            let widthChanged = lastWidth > 0 && width > 0 && abs(width - lastWidth) > 1
            if width > 0 { lastWidth = width }
            if let cv = list as? UICollectionView, width > 0,
               widthChanged || cv.contentSize.width > width + 1 {
                cv.collectionViewLayout.invalidateLayout()
            }
            let expectedX = -list.adjustedContentInset.left
            guard abs(list.contentOffset.x - expectedX) > 0.5 else { return }
            snappingHorizontal = true
            defer { snappingHorizontal = false }
            list.contentOffset.x = expectedX
        }

        private static func list(in view: UIView) -> UIScrollView? {
            if let s = view as? UIScrollView, s.refreshControl != nil { return s }
            for v in view.subviews { if let s = list(in: v) { return s } }
            return nil
        }

        private func shown(_ list: UIScrollView) -> CGFloat { -(list.contentOffset.y + list.adjustedContentInset.top) }

        @objc private func listPulled(_ pan: UIPanGestureRecognizer) {
            guard pan.state == .ended, let list else { return }
            letGo(list)
        }

        private func letGo(_ list: UIScrollView) {
            guard let spinner = list.refreshControl, PullRule.refreshes(shown: shown(list), busy: spinner.isRefreshing) else { return }
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            spinner.beginRefreshing()
            spinner.sendActions(for: .valueChanged)
        }

        /// Pulled by the title: the list comes along as if it had been pulled itself.
        @objc private func barPulled(_ pan: UIPanGestureRecognizer) {
            guard let list, list.isScrollEnabled else { return }
            let rest = -list.adjustedContentInset.top
            switch pan.state {
            case .changed:
                guard list.refreshControl?.isRefreshing != true else { return }
                list.contentOffset.y = rest - Bounce.rubber(max(0, pan.translation(in: pan.view).y), room: list.bounds.height)
            case .ended, .cancelled, .failed:
                if pan.state == .ended { letGo(list) }
                // Its place now: under the spinner, if that turns. Left to itself it stops short of it, and the title shrinks.
                list.setContentOffset(CGPoint(x: -list.adjustedContentInset.left, y: -list.adjustedContentInset.top), animated: true)
            default: break
            }
        }

        /// Only down, from the list's top, and only for the page in view.
        override func gestureRecognizerShouldBegin(_ g: UIGestureRecognizer) -> Bool {
            guard g === onBar, let list, list.window != nil, let v = onBar.view else { return true }
            let by = onBar.velocity(in: v)
            return by.y > abs(by.x) && list.contentOffset.y <= -list.adjustedContentInset.top + 1
        }
    }
}
