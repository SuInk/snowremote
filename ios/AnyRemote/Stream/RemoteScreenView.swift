import SwiftUI
import UIKit

/// Shows the computer's window and turns touches into its clicks, drags and scrolls.
///
/// Touch:
///   tap — click (quick repeats double- and triple-click); long press, or a tap with two fingers —
///   right click; long press then move — drag (select text, move things); one finger — scroll the
///   window, or sideways, when the picture is wider than the screen, move across it (ScreenDrag);
///   pinch — zoom; two fingers — pan where the picture overflows, otherwise scroll.
final class RemoteScreenUIView: UIView, UIGestureRecognizerDelegate {
    var mode: PortraitMode = .fitWidth { didSet { if mode != oldValue { resetView() } } }
    /// 显示方向: turned a quarter clockwise, while the space for it is upright.
    var turned = false { didSet { if turned != oldValue { resetView() } } }
    var onTap: ((CGPoint) -> Void)?
    var onRightClick: ((CGPoint) -> Void)?
    var onDragBegin: ((CGPoint) -> Void)?
    var onDragMove: ((CGPoint) -> Void)?
    var onDragEnd: ((CGPoint) -> Void)?
    var onScroll: ((CGPoint, Double, Double) -> Void)?
    /// The finger let go while scrolling: where, and how fast in the window's points a second.
    var onFling: ((CGPoint, Double, Double) -> Void)?
    /// A finger came down: stops a scroll that runs on, and says whether there was one.
    var onTouchDown: (() -> Bool)?
    /// Hardware keyboard press handler while the hidden text field is not active.
    var onHardwareKey: ((UIKeyboardHIDUsage, Bool) -> Bool)?
    var onReleaseHardwareKeys: (() -> Void)?
    private var stoppedFling = false
    /// The space the picture has, while the keyboard is down: reflow shapes the window like it.
    var onViewport: ((CGSize) -> Void)?
    private var reportedViewport: CGSize = .zero
    /// How wide the window's picture is on screen, in points (zoom included), as it changes.
    var onShownWidth: ((CGFloat) -> Void)?
    /// The window's size in points on the computer, to turn finger movement into scroll distance.
    var windowPoints: CGSize = CGSize(width: 1440, height: 900) {
        didSet { if windowPoints != oldValue { layoutCursor() } } // the pointer is as large as the picture makes it
    }
    var cursor: CGPoint? {
        didSet {
            if cursor != oldValue { followCursor() }
            layoutCursor()
        }
    }
    /// What the computer's pointer looks like, drawn at the cursor; nil draws an arrow.
    var pointerPicture: PointerPicture? {
        didSet {
            guard pointerPicture !== oldValue else { return }
            CATransaction.begin()
            CATransaction.setDisableActions(true)
            pointerLayer.contents = pointerPicture?.image
            pointerLayer.bounds = CGRect(origin: .zero, size: pointerPicture?.size ?? .zero)
            CATransaction.commit()
            layoutCursor()
        }
    }
    /// Worked like a trackpad (the whole desktop's 鼠标): one finger moves the cursor, a tap clicks
    /// at it, two fingers scroll, a long press right-clicks or, moved, drags from the cursor.
    var pointer = false
    var onCursor: ((CGPoint, _ dragging: Bool) -> Void)?
    var onPointerTap: ((Int) -> Void)?
    private let twoTap = UITapGestureRecognizer()
    /// The phone's keyboard is up: the space left is wide and short, so the picture fills the width
    /// and shows the part last tapped (an input box, usually) instead of shrinking to fit.
    var keyboardUp = false {
        didSet {
            guard keyboardUp != oldValue else { return }
            stopGiving()
            if keyboardUp {
                let useAnchor = lastTapFraction != nil || zoom <= 1.01
                let beforeMinY = zoom <= 1.01 ? bounds.minY : restingMinY
                keyboardAnchor = (beforeMinY, lastTapFraction, useAnchor, restingOffset)
                layoutImage()
                return
            }
            let before = keyboardAnchor?.offset
            keyboardAnchor = nil
            lastTapFraction = nil
            if mode == .fitWidth {
                // Undo only the automatic shift. A pinch or pan already
                // cleared the anchor and placed the picture where wanted.
                if let before { offset = before }
                layoutImage()
            } else if wideFill != nil { // stays on the part that was typed into
                offset.y = 0
                layoutImage()
            } else {
                resetView()
            }
        }
    }

    /// Re-anchors when another editable text box is clicked while the keyboard is already open.
    var focusTick = 0 {
        didSet {
            guard focusTick != oldValue, keyboardUp, let tap = lastTapFraction else { return }
            stopGiving()
            let r = shownRect()
            let saved = keyboardAnchor?.offset ?? offset
            keyboardAnchor = (r.height <= bounds.height + 1 ? bounds.minY : r.minY, tap, true, saved)
            layoutImage()
        }
    }

    /// 画中画's layer, under the picture: the small window opens from it.
    var pipLayer: CALayer? {
        didSet {
            guard pipLayer !== oldValue else { return }
            oldValue?.removeFromSuperlayer()
            if let pipLayer { layer.insertSublayer(pipLayer, at: 0) }
            setNeedsLayout()
        }
    }
    private let imageLayer = CALayer()
    private let cursorLayer = CAShapeLayer()
    private let pointerLayer = CALayer()
    private var frameSize: CGSize = .zero
    var panZoomedDesktop = false
    var pansBothAxes: Bool { panZoomedDesktop && !pointer && zoom > 1.01 }
    private var zoom: CGFloat = 1
    private var offset: CGPoint = .zero
    private var restingMinY: CGFloat = 0
    private var restingOffset: CGPoint = .zero
    private var needsInitialOffset = true
    /// The point kept above the keyboard and the pan before moving it into view.
    /// Cleared as soon as the user places the picture themselves.
    private var keyboardAnchor: (beforeMinY: CGFloat, fraction: CGFloat?, useAnchor: Bool, offset: CGPoint)?
    /// Where the last click landed, as a fraction of the picture's height on screen; nil until a click
    /// happens, so opening the keyboard directly keeps the top (such as a browser's address bar) in view.
    private var lastTapFraction: CGFloat?

    func noteClick(at windowPoint: CGPoint) {
        let f = rotated ? windowPoint.x : windowPoint.y
        lastTapFraction = min(1, max(0, f))
    }

    override init(frame: CGRect) {
        super.init(frame: frame)
        isMultipleTouchEnabled = true
        backgroundColor = .black
        clipsToBounds = true
        imageLayer.contentsGravity = .resize
        NotificationCenter.default.addObserver(self, selector: #selector(appWillResignActive), name: UIApplication.willResignActiveNotification, object: nil)
        imageLayer.magnificationFilter = .linear
        imageLayer.minificationFilter = .trilinear
        layer.addSublayer(imageLayer)
        cursorLayer.path = Self.arrowPath()
        cursorLayer.fillColor = UIColor.white.cgColor
        cursorLayer.strokeColor = UIColor.black.cgColor
        cursorLayer.lineWidth = 1.2
        cursorLayer.isHidden = true
        layer.addSublayer(cursorLayer)
        pointerLayer.anchorPoint = .zero
        pointerLayer.contentsGravity = .resize
        pointerLayer.isHidden = true
        layer.addSublayer(pointerLayer)
        installGestures()
        let on = NotificationCenter.default
        on.addObserver(self, selector: #selector(keyboardComes), name: UIResponder.keyboardWillShowNotification, object: nil)
        on.addObserver(self, selector: #selector(keyboardGone), name: UIResponder.keyboardDidHideNotification, object: nil)
    }

    /// A keyboard takes some of the space, whatever is typed into, until it has slid all the way out:
    /// what is left then isn't the picture's area, which the computer's screen or window is shaped like.
    private var keyboardThere = false
    @objc private func keyboardComes() { keyboardThere = true }
    @objc private func keyboardGone() {
        keyboardThere = false
        setNeedsLayout()
    }

    required init?(coder: NSCoder) { fatalError("unused") }

    private var shown: Picture? // keeps the decoded frame alive while it's on screen

    /// While pictures come faster than 60 a second, asks the screen to refresh as often: left to
    /// itself, iOS doesn't for a layer whose contents change.
    private var fastLink: CADisplayLink?
    private var lastShown: CFTimeInterval = 0
    private var gap: CFTimeInterval = 1

    private func notePace() {
        let now = CACurrentMediaTime()
        gap += (min(now - lastShown, 0.1) - gap) * 0.1
        lastShown = now
        let fast = gap < 0.0135
        if fast, fastLink == nil, UIScreen.main.maximumFramesPerSecond >= 120 {
            let link = CADisplayLink(target: FastTick(self), selector: #selector(FastTick.tick(_:)))
            link.preferredFrameRateRange = CAFrameRateRange(minimum: 80, maximum: 120, preferred: 120)
            link.add(to: .main, forMode: .common)
            fastLink = link
        }
        if fast { fastLink?.isPaused = false }
    }

    fileprivate func fastTick(_ link: CADisplayLink) {
        if CACurrentMediaTime() - lastShown > 0.25 || gap > 0.015 { link.isPaused = true }
    }

    deinit {
        NotificationCenter.default.removeObserver(self)
        fastLink?.invalidate()
        glideLink?.invalidate()
    }

    override var canBecomeFirstResponder: Bool {
        onHardwareKey != nil && !keyboardUp
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        if window == nil {
            onReleaseHardwareKeys?()
        } else {
            syncHardwareKeyFocus()
        }
    }

    func syncHardwareKeyFocus() {
        guard onHardwareKey != nil, !keyboardUp, window != nil, !isFirstResponder else { return }
        becomeFirstResponder()
    }

    @objc private func appWillResignActive() {
        onReleaseHardwareKeys?()
    }

    override func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        var unhandled = Set<UIPress>()
        for press in presses {
            if let usage = press.key?.keyCode, onHardwareKey?(usage, true) == true { continue }
            unhandled.insert(press)
        }
        if !unhandled.isEmpty { super.pressesBegan(unhandled, with: event) }
    }

    override func pressesEnded(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        var unhandled = Set<UIPress>()
        for press in presses {
            if let usage = press.key?.keyCode, onHardwareKey?(usage, false) == true { continue }
            unhandled.insert(press)
        }
        if !unhandled.isEmpty { super.pressesEnded(unhandled, with: event) }
    }

    override func pressesCancelled(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        var unhandled = Set<UIPress>()
        for press in presses {
            if let usage = press.key?.keyCode, onHardwareKey?(usage, false) == true { continue }
            unhandled.insert(press)
        }
        if !unhandled.isEmpty { super.pressesCancelled(unhandled, with: event) }
    }

    func show(_ picture: Picture) {
        notePace()
        let size = picture.size
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        imageLayer.contents = picture.contents
        shown = picture
        if size != frameSize {
            // Another shape (the computer's screen got wider for an app, or its own again) starts from
            // the whole; the same one in more or fewer pixels stays zoomed where it is.
            if frameSize.width > 0, abs(size.width * frameSize.height / (size.height * frameSize.width) - 1) > 0.02 {
                zoom = 1
                needsInitialOffset = true
            }
            frameSize = size
            layoutImage()
        }
        CATransaction.commit()
    }

    /// A pinch to this zoom, as far as pinching goes.
    func zoomForTesting(_ z: CGFloat) {
        zoom = heldZoom(z)
        layoutImage()
    }

    /// What fingers do to the picture, without the fingers.
    func pullForTesting(_ t: CGPoint) { pull(t) }
    func pinchForTesting(_ scale: CGFloat, at p: CGPoint) { pinched(scale, at: p) }
    func letGoForTesting(_ v: CGPoint = .zero) { letGo(v) }
    /// The spring's next moment; false once the picture is at rest.
    func glideForTesting(_ dt: CGFloat) -> Bool {
        glide(dt)
        return loose
    }
    var rectForTesting: CGRect { shownRect() }

    func setDesktopZoom(_ scale: CGFloat) {
        endGlide()
        loose = false
        keyboardAnchor = nil
        zoom = heldZoom(scale)
        offset = .zero
        restingOffset = .zero
        needsInitialOffset = false
        layoutImage()
    }

    private func resetView() {
        zoom = 1
        offset = .zero
        restingMinY = 0
        restingOffset = .zero
        keyboardAnchor = nil
        lastTapFraction = nil
        needsInitialOffset = true
        layoutImage()
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        if !keyboardUp, !keyboardThere || reportedViewport == .zero, bounds.width > 0, bounds.height > 0, bounds.size != reportedViewport {
            reportedViewport = bounds.size
            onViewport?(bounds.size)
        }
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        pipLayer?.frame = bounds
        layoutImage()
        CATransaction.commit()
    }

    // MARK: - Layout

    private var rotated: Bool {
        StreamSession.turns(turned, in: keyboardUp && reportedViewport != .zero ? reportedViewport : bounds.size)
    }

    /// Set when the picture is wider than the screen and slides sideways (WideFill). By the screen's
    /// size without the keyboard: that coming up leaves text as large as it was.
    private var wideFill: CGFloat? {
        guard mode == .reflow, !rotated else { return nil }
        return WideFill.scale(picture: frameSize, screen: keyboardUp ? reportedViewport : bounds.size, window: singleWindow)
    }
    private var wasWide = false
    /// One window shows, not a whole screen.
    var singleWindow = false { didSet { if singleWindow != oldValue { setNeedsLayout() } } }

    /// How far out a pinch goes: to where all of the picture shows.
    private var minZoom: CGFloat {
        let base = baseRect()
        return wideFill != nil && base.width > 0 ? min(1, bounds.width / base.width) : 1
    }

    /// Where the picture sits before zooming: what each mode makes of the screen.
    private func baseRect() -> CGRect {
        guard frameSize.width > 0, frameSize.height > 0, bounds.width > 0, bounds.height > 0 else { return bounds }
        // The picture as it shows on screen: turned, it is as wide as the window is tall.
        let w = rotated ? frameSize.height : frameSize.width
        let h = rotated ? frameSize.width : frameSize.height
        var scale = rotated ? min(bounds.width / w, bounds.height / h) : mode.scale(w: w, h: h, in: bounds.size)
        // Reflow shaped the window like this screen, so fill it. If the window still came out a
        // different shape (an app with a minimum width, a window taller than the computer's screen
        // allows), show all of it rather than cut its sides off.
        if mode == .reflow, !keyboardUp, let whole = PixelFit.rect(picture: CGSize(width: w, height: h), in: bounds, scale: traitCollection.displayScale) {
            return whole // each of its pixels one of the phone's
        }
        if mode == .reflow, !keyboardUp, abs((w / h) / (bounds.width / bounds.height) - 1) < 0.03 {
            // The computer's screen has this shape to within a few points (whole points, even
            // sizes, the video's own rounding): stretch it the last bit, so it is all there and
            // the screen is full, rather than cut a sliver off or leave a thin bar.
            return bounds
        }
        if keyboardUp { scale = max(scale, bounds.width / w) } // fill the width above the keyboard
        if let wide = wideFill { scale = wide }
        let size = CGSize(width: w * scale, height: h * scale)
        return CGRect(x: bounds.midX - size.width / 2, y: bounds.midY - size.height / 2, width: size.width, height: size.height)
    }

    /// Where the picture sits now, zoomed and moved, kept on screen.
    private func shownRect() -> CGRect {
        let base = baseRect()
        let wide = wideFill != nil
        if wide != wasWide {
            wasWide = wide
            needsInitialOffset = true
        }
        // Another picture, or another space for it: where it was pulled to means nothing any more.
        if loose, needsInitialOffset || keyboardAnchor != nil || bounds.size != looseIn { stopGiving() }
        let w = base.width * zoom, h = base.height * zoom
        if needsInitialOffset, frameSize.width > 0, bounds.width > 0 {
            needsInitialOffset = false
            offset = CGPoint(x: wide ? w : 0, y: 0) // from its left edge
            keyboardAnchor?.offset = offset // the old mode or picture no longer applies
        }
        if let anchor = keyboardAnchor, anchor.useAnchor, h > bounds.height {
            // Shift upward only as far as needed to keep the clicked input clear of the keyboard,
            // leaving the top (such as a browser's address bar) visible whenever possible.
            let wantY = ScreenDrag.keyboardStart(before: anchor.beforeMinY, length: h, from: bounds.minY, to: bounds.maxY, tap: anchor.fraction)
            offset.y = wantY - (base.midY - h / 2)
        }
        var x = base.midX - w / 2 + offset.x
        var y = base.midY - h / 2 + offset.y
        if !loose || w <= bounds.width + 1 { x = ScreenDrag.held(x, length: w, from: bounds.minX, to: bounds.maxX) }
        if !loose || h <= bounds.height + 1 { y = ScreenDrag.held(y, length: h, from: bounds.minY, to: bounds.maxY) }
        // During dismissal the keyboard can still constrain the view. Don't
        // let these intermediate bounds overwrite the restored pan on iPad.
        if mode != .fitWidth || keyboardUp || !keyboardThere {
            offset = CGPoint(x: x - (base.midX - w / 2), y: y - (base.midY - h / 2))
        }
        if !keyboardUp, !keyboardThere {
            restingMinY = y
            restingOffset = offset
        }
        return CGRect(x: x, y: y, width: w, height: h)
    }

    private func layoutImage() {
        var r = shownRect()
        let k = max(1, traitCollection.displayScale) // from a whole pixel on, or none of its pixels is the phone's
        r.origin = CGPoint(x: (r.minX * k).rounded() / k, y: (r.minY * k).rounded() / k)
        // Pinched too far, it is on its way back: that asks the computer for no other size.
        if frameSize.width > 0 { onShownWidth?((rotated ? r.height : r.width) * (loose ? heldZoom(zoom) / zoom : 1)) }
        if rotated {
            imageLayer.setAffineTransform(.identity)
            imageLayer.bounds = CGRect(x: 0, y: 0, width: r.height, height: r.width)
            imageLayer.position = CGPoint(x: r.midX, y: r.midY)
            imageLayer.setAffineTransform(CGAffineTransform(rotationAngle: .pi / 2))
        } else {
            imageLayer.setAffineTransform(.identity)
            imageLayer.frame = r
        }
        layoutCursor()
    }

    /// The point of the window (0–1 each way) under a point of this view, nil off the picture.
    func windowPoint(_ p: CGPoint) -> CGPoint? {
        guard let w = unbounded(p), (-0.01...1.01).contains(w.x), (-0.01...1.01).contains(w.y) else { return nil }
        return CGPoint(x: min(1, max(0, w.x)), y: min(1, max(0, w.y)))
    }

    /// The same, off the picture the point of its edge nearest to it: a drag goes on along there.
    func nearestPoint(_ p: CGPoint) -> CGPoint? {
        unbounded(p).map { CGPoint(x: min(1, max(0, $0.x)), y: min(1, max(0, $0.y))) }
    }

    private func unbounded(_ p: CGPoint) -> CGPoint? {
        let r = shownRect()
        guard r.width > 0, r.height > 0 else { return nil }
        var rx: CGFloat, ry: CGFloat
        if rotated { // turned clockwise: the window's top is on the right, its left at the top
            rx = (p.y - r.minY) / r.height
            ry = (r.maxX - p.x) / r.width
        } else {
            rx = (p.x - r.minX) / r.width
            ry = (p.y - r.minY) / r.height
        }
        return CGPoint(x: rx, y: ry)
    }

    /// The point of this view showing a point of the window.
    private func viewPoint(_ w: CGPoint) -> CGPoint {
        let r = shownRect()
        if rotated { return CGPoint(x: r.maxX - w.y * r.width, y: r.minY + w.x * r.height) }
        return CGPoint(x: r.minX + w.x * r.width, y: r.minY + w.y * r.height)
    }

    /// How many of the window's points one point of finger movement is, each way of the screen.
    private func windowPointsPerScreenPoint() -> CGFloat {
        let r = shownRect()
        let across = rotated ? r.height : r.width
        return across > 0 ? windowPoints.width / across : 1
    }

    /// Zoomed in, the picture moves to keep the cursor on screen, as a Mac's zoom does: moved to an
    /// edge, the part of the computer past it comes into view.
    private func followCursor() {
        let r = shownRect()
        guard let c = cursor, bounds.width > 0,
              zoom > 1.01 || wideFill != nil || r.width > bounds.width + 1 || r.height > bounds.height + 1 else { return }
        let margin: CGFloat = 36
        func way() -> CGPoint {
            let p = viewPoint(c)
            return CGPoint(x: ScreenDrag.follow(p.x, from: bounds.minX, to: bounds.maxX, margin: margin),
                           y: ScreenDrag.follow(p.y, from: bounds.minY, to: bounds.maxY, margin: margin))
        }
        guard way() != .zero else { return }
        if loose {
            guard gliding else { return } // the fingers have it
            stopGiving()
        }
        let (dx, dy) = (way().x, way().y)
        keyboardAnchor = nil
        offset.x += dx
        offset.y += dy
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        layoutImage()
        CATransaction.commit()
    }

    private func layoutCursor() {
        guard let c = cursor else {
            cursorLayer.isHidden = true
            pointerLayer.isHidden = true
            return
        }
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        let r = shownRect(), p = viewPoint(c)
        let k = PointerPicture.scale(shown: rotated ? r.height : r.width, window: windowPoints.width)
        let turn = CGAffineTransform(rotationAngle: rotated ? .pi / 2 : 0).scaledBy(x: k, y: k)
        cursorLayer.isHidden = pointerPicture != nil
        cursorLayer.position = p
        cursorLayer.setAffineTransform(turn)
        pointerLayer.isHidden = pointerPicture == nil
        if let hot = pointerPicture?.hotSpot.applying(turn) { pointerLayer.position = CGPoint(x: p.x - hot.x, y: p.y - hot.y) }
        pointerLayer.setAffineTransform(turn)
        CATransaction.commit()
    }

    private static func arrowPath() -> CGPath {
        let p = UIBezierPath()
        p.move(to: .zero)
        p.addLine(to: CGPoint(x: 0, y: 17))
        p.addLine(to: CGPoint(x: 4.5, y: 12.5))
        p.addLine(to: CGPoint(x: 7.5, y: 19))
        p.addLine(to: CGPoint(x: 10, y: 18))
        p.addLine(to: CGPoint(x: 7, y: 11.5))
        p.addLine(to: CGPoint(x: 13, y: 11.5))
        p.close()
        return p.cgPath
    }

    // MARK: - Giving at the ends

    /// Fingers move the picture, or it springs back: it may be past its ends, which it isn't otherwise.
    private var loose = false
    private var looseIn: CGSize = .zero
    /// Let go: on its way, each side of its own, or back to a size.
    private var glideX: EdgeGlide?
    private var glideY: EdgeGlide?
    private var zoomBack: (run: ZoomReturn, from: CGPoint, zoom: CGFloat, to: CGPoint, toZoom: CGFloat)?
    private var glideLink: CADisplayLink?
    private var gliding: Bool { glideX != nil || glideY != nil || zoomBack != nil }

    private static let maxZoom: CGFloat = 5
    private func heldZoom(_ z: CGFloat) -> CGFloat { min(Self.maxZoom, max(minZoom, z)) }

    private func endGlide() {
        glideX = nil
        glideY = nil
        zoomBack = nil
        glideLink?.isPaused = true
    }

    /// Within its ends again, at once.
    private func stopGiving() {
        guard loose else { return }
        loose = false
        zoom = heldZoom(zoom)
        endGlide()
    }

    /// The fingers have the picture, where it is.
    private func grab() {
        keyboardAnchor = nil // the user is placing the picture now
        endGlide()
        guard !Bounce.still else { return }
        loose = true
        looseIn = bounds.size
    }

    private func place(_ p: CGPoint) {
        let base = baseRect()
        offset = CGPoint(x: p.x - (base.midX - base.width * zoom / 2), y: p.y - (base.midY - base.height * zoom / 2))
    }

    private func layoutAtOnce() {
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        layoutImage()
        CATransaction.commit()
    }

    /// Where the picture goes from r, moved to p and now of this size.
    private func pulled(_ r: CGRect, to p: CGPoint, size: CGSize) -> CGPoint {
        guard loose else { return p } // shownRect holds it
        return CGPoint(x: ScreenDrag.pulled(r.minX, was: r.width, to: p.x, length: size.width, from: bounds.minX, to: bounds.maxX),
                       y: ScreenDrag.pulled(r.minY, was: r.height, to: p.y, length: size.height, from: bounds.minY, to: bounds.maxY))
    }

    private func pull(_ t: CGPoint) {
        grab()
        let r = shownRect()
        place(pulled(r, to: CGPoint(x: r.minX + t.x, y: r.minY + t.y), size: r.size))
        layoutAtOnce()
    }

    private func pinched(_ scale: CGFloat, at center: CGPoint) {
        grab()
        let before = shownRect(), lo = minZoom
        let raw = (loose ? ZoomGive.raw(zoom, from: lo, to: Self.maxZoom) : zoom) * scale
        zoom = loose ? ZoomGive.shown(raw, from: lo, to: Self.maxZoom) : heldZoom(raw)
        pinchedAt = center
        let to = around(center, before, zoom: zoom)
        place(pulled(before, to: to.origin, size: to.size))
        layoutAtOnce()
    }
    private var pinchedAt: CGPoint?

    /// The picture at another zoom, with the point under the fingers where it is.
    private func around(_ p: CGPoint, _ r: CGRect, zoom: CGFloat) -> CGRect {
        let base = baseRect()
        let w = base.width * zoom, h = base.height * zoom
        return CGRect(x: p.x - (p.x - r.minX) / max(r.width, 1) * w, y: p.y - (p.y - r.minY) / max(r.height, 1) * h, width: w, height: h)
    }

    /// The fingers let go, this fast: it runs on, and comes back from past its ends.
    private func letGo(_ v: CGPoint = .zero) {
        guard loose, !gliding else { return }
        let r = shownRect(), z = heldZoom(zoom)
        guard loose else { return } // it had changed meanwhile
        if abs(z - zoom) > 0.0005 {
            let to = around(pinchedAt ?? CGPoint(x: bounds.midX, y: bounds.midY), r, zoom: z)
            zoomBack = (ZoomReturn(), r.origin, zoom,
                        CGPoint(x: ScreenDrag.held(to.minX, length: to.width, from: bounds.minX, to: bounds.maxX),
                                y: ScreenDrag.held(to.minY, length: to.height, from: bounds.minY, to: bounds.maxY)), z)
        } else {
            if r.width > bounds.width + 1 { glideX = EdgeGlide(at: r.minX, v: v.x, from: bounds.maxX - r.width, to: bounds.minX) }
            if r.height > bounds.height + 1 { glideY = EdgeGlide(at: r.minY, v: v.y, from: bounds.maxY - r.height, to: bounds.minY) }
        }
        guard zoomBack != nil || glideX?.done == false || glideY?.done == false else {
            stopGiving()
            return layoutAtOnce()
        }
        if glideLink == nil {
            let link = CADisplayLink(target: GlideTick(self), selector: #selector(GlideTick.tick(_:)))
            link.preferredFrameRateRange = CAFrameRateRange(minimum: 60, maximum: 120, preferred: 120)
            link.add(to: .main, forMode: .common)
            glideLink = link
        }
        glideLink?.isPaused = false
    }

    fileprivate func glide(_ dt: CGFloat) {
        guard loose, gliding else { return }
        if var back = zoomBack {
            back.run.step(dt)
            zoomBack = back
            let k = back.run.part
            zoom = back.zoom + (back.toZoom - back.zoom) * k
            place(CGPoint(x: back.from.x + (back.to.x - back.from.x) * k, y: back.from.y + (back.to.y - back.from.y) * k))
        } else {
            glideX?.step(dt)
            glideY?.step(dt)
            let r = shownRect()
            place(CGPoint(x: glideX?.at ?? r.minX, y: glideY?.at ?? r.minY))
        }
        if zoomBack?.run.done ?? ((glideX?.done ?? true) && (glideY?.done ?? true)) { stopGiving() }
        layoutAtOnce()
    }

    /// A finger came down: a picture that runs on stops there. Whether it did.
    private func catchGlide() -> Bool {
        guard glideX?.coasting == true || glideY?.coasting == true else { return false }
        if glideX?.coasting == true { glideX = nil }
        if glideY?.coasting == true { glideY = nil }
        if gliding { return true } // the other way it still comes back from its end
        stopGiving()
        layoutAtOnce()
        return true
    }

    // MARK: - Gestures

    private let tap = UITapGestureRecognizer()
    private let press = UILongPressGestureRecognizer()
    private let pan = UIPanGestureRecognizer()
    private let twoFingerPan = UIPanGestureRecognizer()
    private let pinch = UIPinchGestureRecognizer()

    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
        let caught = catchGlide()
        let stopped = onTouchDown?() == true || caught
        // The first finger of a touch says whether its tap only stopped the scroll.
        if stopped || event?.allTouches?.count == touches.count { stoppedFling = stopped }
        if let all = event?.allTouches, all.count == 2 {
            let p = all.map { $0.location(in: self) }
            fingersDown(p[0], p[1])
        }
        super.touchesBegan(touches, with: event)
    }

    /// The finger's (or fingers') speed on the picture, as the window's points a second.
    private func fling(_ g: UIPanGestureRecognizer, at p: CGPoint, sideways: Bool = true, upDown: Bool = true) {
        let v = g.velocity(in: self), k = Double(windowPointsPerScreenPoint())
        let (vx, vy) = rotated ? (Double(v.y), Double(-v.x)) : (Double(v.x), Double(v.y))
        onFling?(p, sideways ? vx * k : 0, upDown ? vy * k : 0)
    }

    private func installGestures() {
        tap.addTarget(self, action: #selector(handleTap(_:)))
        press.minimumPressDuration = 0.5 // as everywhere on the phone
        press.allowableMovement = 10
        press.addTarget(self, action: #selector(handlePress(_:)))
        pan.maximumNumberOfTouches = 1
        pan.addTarget(self, action: #selector(handlePan(_:)))
        twoFingerPan.minimumNumberOfTouches = 2
        twoFingerPan.addTarget(self, action: #selector(handleTwoFingerPan(_:)))
        pinch.addTarget(self, action: #selector(handlePinch(_:)))
        twoTap.numberOfTouchesRequired = 2
        twoTap.addTarget(self, action: #selector(handleTwoTap(_:)))
        for g in [tap, press, pan, twoFingerPan, pinch, twoTap] as [UIGestureRecognizer] {
            g.delegate = self
            addGestureRecognizer(g)
        }
    }

    func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool {
        (g === pinch && other === twoFingerPan) || (g === twoFingerPan && other === pinch)
    }

    /// The cursor moved by a finger's move on the picture, as on a trackpad.
    private func moveCursor(by t: CGPoint, velocity v: CGPoint) {
        guard var c = cursor else { return }
        let r = shownRect()
        guard r.width > 0, r.height > 0 else { return }
        let accel = 1 + min(2.5, hypot(v.x, v.y) / 900)
        let k = 1.3 * accel / max(zoom, 1)
        let (dx, dy) = rotated ? (t.y, -t.x) : (t.x, t.y)
        let (w, h) = rotated ? (r.height, r.width) : (r.width, r.height)
        c.x = min(1, max(0, c.x + dx * k / w))
        c.y = min(1, max(0, c.y + dy * k / h))
        cursor = c
        onCursor?(c, dragging)
    }

    @objc private func handleTwoTap(_ g: UITapGestureRecognizer) {
        guard !stoppedFling else { return }
        let at = pointer ? nil : windowPoint(g.location(in: self))
        guard pointer || at != nil else { return }
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        if let at { onRightClick?(at) } else { onPointerTap?(1) }
    }

    @objc private func handleTap(_ g: UITapGestureRecognizer) {
        guard !stoppedFling else { return } // it stopped the scroll: not a click
        if pointer {
            if let c = cursor { noteClick(at: c) }
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            onPointerTap?(0)
            return
        }
        let loc = g.location(in: self)
        let r = shownRect()
        if r.height > 0 { lastTapFraction = min(1, max(0, (loc.y - r.minY) / r.height)) }
        if let p = windowPoint(loc) { onTap?(p) }
    }

    private var dragging = false
    private var pressStart: CGPoint?

    @objc private func handlePress(_ g: UILongPressGestureRecognizer) {
        let loc = g.location(in: self)
        if pointer, let c = cursor {
            switch g.state {
            case .began:
                pressStart = loc
                dragging = true
                UIImpactFeedbackGenerator(style: .medium).impactOccurred()
                onDragBegin?(c)
            case .changed:
                guard dragging, let start = pressStart else { return }
                moveCursor(by: CGPoint(x: loc.x - start.x, y: loc.y - start.y), velocity: .zero)
                pressStart = loc
            case .ended, .cancelled, .failed:
                if dragging {
                    noteClick(at: c)
                    onDragEnd?(c)
                }
                dragging = false
                pressStart = nil
            default:
                break
            }
            return
        }
        switch g.state {
        case .began:
            guard let p = windowPoint(loc) else { return }
            pressStart = loc
            dragging = true
            UIImpactFeedbackGenerator(style: .medium).impactOccurred()
            onDragBegin?(p)
        case .changed:
            if dragging, let p = nearestPoint(loc) { onDragMove?(p) }
        case .ended, .cancelled, .failed:
            if dragging, let p = nearestPoint(loc) {
                noteClick(at: p)
                onDragEnd?(p)
            }
            dragging = false
            pressStart = nil
        default:
            break
        }
    }

    /// What this one-finger drag does, once it has gone far enough to tell.
    private var drag: ScreenDrag?
    private var panAnchor: CGPoint?
    private var panStart: CGPoint = .zero
    /// How far the finger had gone when the drag was noticed: it tells the way, but moves nothing.
    private var panSlop: CGPoint = .zero

    func decidePan(from start: CGPoint, by t: CGPoint) -> ScreenDrag {
        if pansBothAxes { return .movePicture }
        let r = shownRect()
        if rotated, ScreenDrag.edgePull(at: start.x, from: bounds.minX, to: bounds.maxX, along: t.y, across: t.x,
                                        startHidden: r.minX < bounds.minX - 1, endHidden: r.maxX > bounds.maxX + 1) {
            return .pullPicture
        }
        if !rotated, ScreenDrag.edgePull(at: start.y, from: bounds.minY, to: bounds.maxY, along: t.x, across: t.y,
                                         startHidden: r.minY < bounds.minY - 1, endHidden: r.maxY > bounds.maxY + 1) {
            return .pullPicture
        }
        return rotated
            ? .decide(along: t.y, across: t.x, wide: r.height > bounds.height + 1, zoomed: zoom > 1.01)
            : .decide(along: t.x, across: t.y, wide: r.width > bounds.width + 1, zoomed: zoom > 1.01)
    }

    @objc private func handlePan(_ g: UIPanGestureRecognizer) {
        var t = g.translation(in: self)
        if pointer {
            g.setTranslation(.zero, in: self)
            if g.state == .changed { moveCursor(by: t, velocity: g.velocity(in: self)) }
            return
        }
        switch g.state {
        case .began, .changed:
            if g.state == .began {
                drag = nil
                panStart = g.location(in: self)
                panAnchor = windowPoint(panStart)
                panSlop = t
            }
            if drag == nil {
                // Which way it goes is told from its first few points, not from one shaky move.
                guard hypot(t.x, t.y) >= 6 else { return }
                drag = decidePan(from: panStart, by: t)
                t = CGPoint(x: t.x - panSlop.x, y: t.y - panSlop.y)
            }
            g.setTranslation(.zero, in: self)
            if drag == .movePicture {
                pull(pansBothAxes ? t : rotated ? CGPoint(x: 0, y: t.y) : CGPoint(x: t.x, y: 0))
            } else if drag == .pullPicture {
                pull(rotated ? CGPoint(x: t.x, y: 0) : CGPoint(x: 0, y: t.y))
            } else if let at = panAnchor {
                let k = Double(windowPointsPerScreenPoint())
                // Content follows the finger, as on a phone; turned, the screen's axes swap.
                let (dx, dy) = rotated ? (Double(t.y), Double(-t.x)) : (Double(t.x), Double(t.y))
                onScroll?(at, drag == .scroll ? dx * k : 0, dy * k)
            }
        default:
            if g.state == .ended, let drag, drag != .movePicture, drag != .pullPicture, let at = panAnchor {
                fling(g, at: at, sideways: drag == .scroll)
            }
            if drag == .movePicture {
                let v = g.state == .ended ? g.velocity(in: self) : .zero
                letGo(pansBothAxes ? v : rotated ? CGPoint(x: 0, y: v.y) : CGPoint(x: v.x, y: 0))
            }
            if drag == .pullPicture {
                let v = g.state == .ended ? g.velocity(in: self) : .zero
                letGo(rotated ? CGPoint(x: v.x, y: 0) : CGPoint(x: 0, y: v.y))
            }
            drag = nil
            panAnchor = nil
        }
    }

    /// What the two fingers now down do, and where they came down.
    private(set) var two = TwoFingers()
    private var twoFrom: (middle: CGPoint, apart: CGFloat)?
    private(set) var twoScroll: CGPoint? // the point of the window they scroll at

    private static func measure(_ a: CGPoint, _ b: CGPoint) -> (middle: CGPoint, apart: CGFloat) {
        (CGPoint(x: (a.x + b.x) / 2, y: (a.y + b.y) / 2), hypot(a.x - b.x, a.y - b.y))
    }

    func fingersDown(_ a: CGPoint, _ b: CGPoint) {
        two = TwoFingers()
        twoFrom = Self.measure(a, b)
        twoScroll = nil
    }

    func fingersMoved(_ a: CGPoint, _ b: CGPoint) {
        guard let from = twoFrom else { return fingersDown(a, b) }
        let now = Self.measure(a, b), was = two.kind
        two.feed(x: now.middle.x - from.middle.x, y: now.middle.y - from.middle.y, spread: now.apart - from.apart)
        guard two.kind != was else { return }
        twoScroll = nil
        guard two.kind == .move else { return }
        // All joystick layouts show a cursor, even when one finger taps directly.
        if let cursor {
            twoScroll = cursor
            return
        }
        // A wide browser window can pan sideways but still needs vertical page scrolling.
        let r = shownRect()
        let canPanX = two.sideways && r.width > bounds.width + 1
        let canPanY = two.upDown && r.height > bounds.height + 1
        if !canPanX && !canPanY {
            twoScroll = windowPoint(from.middle)
        }
    }

    private func fingersMoved(_ g: UIGestureRecognizer) {
        guard g.numberOfTouches >= 2 else { return }
        fingersMoved(g.location(ofTouch: 0, in: self), g.location(ofTouch: 1, in: self))
    }

    @objc private func handleTwoFingerPan(_ g: UIPanGestureRecognizer) {
        let t = g.translation(in: self)
        g.setTranslation(.zero, in: self)
        fingersMoved(g)
        guard two.kind != nil else { return }
        if two.kind == .move, let at = twoScroll {
            let k = Double(windowPointsPerScreenPoint())
            let x = two.sideways ? t.x : 0, y = two.upDown ? t.y : 0
            let (dx, dy) = rotated ? (Double(y), Double(-x)) : (Double(x), Double(y))
            if dx != 0 || dy != 0 { onScroll?(at, dx * k, dy * k) }
            if g.state == .ended {
                fling(g, at: at, sideways: rotated ? two.upDown : two.sideways, upDown: rotated ? two.sideways : two.upDown)
            }
            return
        }
        if t != .zero { pull(t) } // also what comes with the end
        switch g.state {
        case .began, .changed: break
        // Apart or closer, the fingers leave at any speed: only moved together does it run on.
        case .ended where two.kind == .move: letGo(g.velocity(in: self))
        default: letGo()
        }
    }

    @objc private func handlePinch(_ g: UIPinchGestureRecognizer) {
        guard g.state == .changed || g.state == .ended else {
            if g.state == .cancelled, two.kind == .pinch { letGo() }
            return
        }
        fingersMoved(g)
        guard two.kind == .pinch else { // they scroll, or it isn't clear yet
            g.scale = 1
            return
        }
        // A quick pinch may be over by the first time it is told of: all of it comes with its end.
        if g.state == .changed || g.scale != 1 { pinched(g.scale, at: g.location(in: self)) }
        if g.state == .ended { letGo() }
        g.scale = 1
    }
}

/// The same for a picture on its way.
private final class GlideTick: NSObject {
    private weak var view: RemoteScreenUIView?
    init(_ view: RemoteScreenUIView) { self.view = view }
    @objc func tick(_ link: CADisplayLink) {
        guard let view else { return link.invalidate() }
        view.glide(min(0.05, link.targetTimestamp - link.timestamp))
    }
}

/// A display link's target that doesn't keep the view alive.
private final class FastTick: NSObject {
    private weak var view: RemoteScreenUIView?
    init(_ view: RemoteScreenUIView) { self.view = view }
    @objc func tick(_ link: CADisplayLink) {
        guard let view else { return link.invalidate() }
        view.fastTick(link)
    }
}

/// The remote window in SwiftUI.
struct RemoteScreen: UIViewRepresentable {
    @ObservedObject var session: StreamSession
    var pointerPicture: PointerPicture?
    @AppStorage(JoystickAction.key) private var joystickActionRaw = JoystickAction.dual.rawValue

    func makeUIView(context: Context) -> RemoteScreenUIView {
        let v = RemoteScreenUIView()
        let s = session
        s.onImage = { [weak v] img in v?.show(img) }
        s.onClickPoint = { [weak v] p in v?.noteClick(at: p) }
        v.pipLayer = s.pip?.layer
        v.onTap = { s.click(at: $0) }
        v.onRightClick = { s.click(at: $0, button: 1) }
        v.onDragBegin = { s.mouseDown(at: $0) }
        v.onDragMove = { s.mouseDrag(to: $0) }
        v.onDragEnd = { s.mouseUp(at: $0) }
        v.onScroll = { s.scroll(at: $0, dx: $1, dy: $2) }
        v.onFling = { s.fling(at: $0, vx: $1, vy: $2) }
        v.onTouchDown = { s.stopFling() }
        v.onViewport = { size in DispatchQueue.main.async { s.measured(size) } }
        v.onShownWidth = { w in s.shownWidth = w }
        v.onCursor = { c, dragging in
            s.cursor = c
            if dragging { s.mouseDrag(to: c) } else { s.mouseMove(to: c) }
        }
        v.onPointerTap = { button in s.click(at: s.cursor, button: button) }
        v.onHardwareKey = { usage, down in s.handleHardwareKey(usage: usage, isDown: down, typing: false, hasComposingText: false) }
        v.onReleaseHardwareKeys = { s.releasePhysicalModifiers() }
        return v
    }

    func updateUIView(_ v: RemoteScreenUIView, context: Context) {
        v.singleWindow = !session.target.isDesktop
        v.mode = session.mode
        v.turned = session.turned
        let w = session.liveWindow.bounds
        if w.width > 0, w.height > 0 { v.windowPoints = CGSize(width: w.width, height: w.height) }
        let action = JoystickAction(rawValue: joystickActionRaw) ?? .dual
        let trackpad = session.pointer || (session.controlMode == .joystick && action.usesTrackpadScreen)
        let showCursor = session.pointer || (session.controlMode == .joystick && !session.gameCamera)
        v.pointer = trackpad
        v.pointerPicture = pointerPicture
        v.cursor = showCursor ? session.cursor : nil
        v.keyboardUp = session.keyboardUp
        v.focusTick = session.textFocusTick
        v.syncHardwareKeyFocus()
    }
}
