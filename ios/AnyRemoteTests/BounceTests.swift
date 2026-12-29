import XCTest
@testable import AnyRemote

final class BounceTests: XCTestCase {
    func testPulledFurtherItFollowsLess() {
        XCTAssertEqual(Bounce.rubber(0, room: 400), 0)
        let one = Bounce.rubber(50, room: 400), two = Bounce.rubber(100, room: 400)
        XCTAssertGreaterThan(one, 20)
        XCTAssertLessThan(one, 50)
        XCTAssertLessThan(two - one, one)
        XCTAssertLessThan(Bounce.rubber(100_000, room: 400), 400)
        XCTAssertEqual(Bounce.rubber(-50, room: 400), -one)
        for x: CGFloat in [-300, -20, 0, 5, 700] {
            XCTAssertEqual(Bounce.unrubber(Bounce.rubber(x, room: 400), room: 400), x, accuracy: 0.01)
        }
    }

    func testPinchedTooFarItGivesABit() {
        XCTAssertEqual(ZoomGive.shown(2, from: 1, to: 5), 2)
        XCTAssertGreaterThan(ZoomGive.shown(8, from: 1, to: 5), 5)
        XCTAssertLessThan(ZoomGive.shown(100, from: 1, to: 5), 7.5)
        XCTAssertLessThan(ZoomGive.shown(0.6, from: 1, to: 5), 1)
        XCTAssertGreaterThan(ZoomGive.shown(0.01, from: 1, to: 5), 0.66)
        for z: CGFloat in [0.5, 1, 3, 9] {
            XCTAssertEqual(ZoomGive.raw(ZoomGive.shown(z, from: 1, to: 5), from: 1, to: 5), z, accuracy: 0.01)
        }
    }

    private func run(_ g: inout EdgeGlide, fps: CGFloat = 60) -> (far: [CGFloat], seconds: CGFloat) {
        var all = [g.at], t: CGFloat = 0
        while !g.done, t < 10 {
            g.step(1 / fps)
            all.append(g.at)
            t += 1 / fps
        }
        return (all, t)
    }

    func testAFlickRunsOnAndStops() {
        var g = EdgeGlide(at: -500, v: 600, from: -1000, to: 0)
        XCTAssertTrue(g.coasting)
        let (all, t) = run(&g)
        XCTAssertEqual(g.at, -500 + 600 * 0.325, accuracy: 6)
        XCTAssertLessThan(t, 2)
        XCTAssertEqual(all, all.sorted())
        XCTAssertTrue(EdgeGlide(at: -500, v: 20, from: -1000, to: 0).done) // put down, not flicked
    }

    func testIntoTheEndItGoesPastAndComesBack() {
        for fps: CGFloat in [60, 120] {
            var g = EdgeGlide(at: -100, v: 3000, from: -1000, to: 0)
            let (all, t) = run(&g, fps: fps)
            XCTAssertEqual(g.at, 0)
            XCTAssertGreaterThan(all.max()!, 10)
            XCTAssertLessThan(all.max()!, 80)
            XCTAssertLessThan(t, 1.2)
        }
    }

    func testPulledOutItSpringsBack() {
        var g = EdgeGlide(at: 60, v: 0, from: -1000, to: 0)
        XCTAssertFalse(g.coasting) // a finger put down doesn't stop it there
        let (all, t) = run(&g)
        XCTAssertEqual(g.at, 0)
        XCTAssertLessThan(all.min()!, 0) // a little further
        XCTAssertGreaterThan(all.min()!, -6)
        XCTAssertLessThan(t, 0.9)
    }

    @MainActor private func zoomed() -> RemoteScreenUIView {
        let c = CGContext(data: nil, width: 800, height: 1600, bitsPerComponent: 8, bytesPerRow: 0, space: CGColorSpaceCreateDeviceRGB(),
                          bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
        let v = RemoteScreenUIView(frame: CGRect(x: 0, y: 0, width: 400, height: 800))
        v.layoutIfNeeded()
        v.show(Picture(c.makeImage()!))
        v.zoomForTesting(2)
        return v
    }

    @MainActor private func rest(_ v: RemoteScreenUIView) {
        var n = 0
        while v.glideForTesting(1 / 60), n < 600 { n += 1 }
        XCTAssertLessThan(n, 600)
    }

    @MainActor func testFitWidthKeyboardKeepsZoomAndPan() {
        let v = zoomed()
        v.pullForTesting(CGPoint(x: 90, y: 175))
        v.letGoForTesting()
        rest(v)
        let before = v.rectForTesting
        for _ in 0..<2 {
            v.keyboardUp = true
            v.frame.size.height = 460
            v.layoutIfNeeded()
            XCTAssertLessThan(v.rectForTesting.minY, before.minY) // make room for typing
            v.keyboardUp = false
            v.frame.size.height = 800
            v.layoutIfNeeded()
            XCTAssertEqual(v.rectForTesting, before)
        }
    }

    @MainActor func testFitWidthKeepsGesturesMadeWhileTyping() {
        let v = zoomed()
        v.keyboardUp = true
        v.frame.size.height = 460
        v.layoutIfNeeded()
        v.pinchForTesting(1.5, at: CGPoint(x: 200, y: 230))
        v.pullForTesting(CGPoint(x: 110, y: 550))
        v.letGoForTesting()
        rest(v)
        let adjusted = v.rectForTesting
        XCTAssertEqual(adjusted.width, 1200)
        v.frame.size.height = 800
        v.layoutIfNeeded()
        v.keyboardUp = false
        XCTAssertEqual(v.rectForTesting, adjusted.offsetBy(dx: 0, dy: 170))
    }

    @MainActor func testFitWidthAfterModeChangeKeepsPanThroughKeyboardAnimation() {
        let v = zoomed()
        v.mode = .reflow
        v.mode = .fitWidth
        v.turned = true
        v.zoomForTesting(2)
        v.pullForTesting(CGPoint(x: 130, y: 0))
        v.letGoForTesting()
        rest(v)
        let before = v.rectForTesting
        NotificationCenter.default.post(name: UIResponder.keyboardWillShowNotification, object: nil)
        v.keyboardUp = true
        v.frame.size.height = 250
        v.layoutIfNeeded()
        v.keyboardUp = false
        v.frame.size.height = 800
        NotificationCenter.default.post(name: UIResponder.keyboardDidHideNotification, object: nil)
        v.layoutIfNeeded()
        XCTAssertEqual(v.rectForTesting, before)
    }

    @MainActor func testThePictureComesBackToItsEdge() throws {
        try XCTSkipIf(Bounce.still)
        let v = zoomed()
        XCTAssertEqual(v.rectForTesting, CGRect(x: -200, y: -400, width: 800, height: 1600))
        v.pullForTesting(CGPoint(x: 300, y: 0)) // 100 past its left edge
        let gap = v.rectForTesting.minX
        XCTAssertEqual(gap, Bounce.rubber(100, room: 400), accuracy: 0.01)
        v.pullForTesting(.zero) // a finger that holds still moves nothing
        XCTAssertEqual(v.rectForTesting.minX, gap, accuracy: 0.01)
        v.letGoForTesting()
        rest(v)
        XCTAssertEqual(v.rectForTesting.minX, 0)
        // And one pulled out and back is where it was.
        v.pullForTesting(CGPoint(x: 80, y: 0))
        v.pullForTesting(CGPoint(x: -120, y: 0))
        XCTAssertEqual(v.rectForTesting.minX, -40, accuracy: 0.01)
    }

    @MainActor func testPinchedTooFarThePictureComesBack() throws {
        try XCTSkipIf(Bounce.still)
        let v = zoomed()
        var told: CGFloat = 0
        v.onShownWidth = { told = $0 }
        for _ in 0..<20 { v.pinchForTesting(0.9, at: CGPoint(x: 100, y: 200)) }
        XCTAssertLessThan(v.rectForTesting.width, 395)
        XCTAssertEqual(v.rectForTesting.midX, 200, accuracy: 0.01) // smaller than the screen: in its middle
        XCTAssertEqual(told, 400, accuracy: 0.01) // no other size is asked for meanwhile
        v.letGoForTesting()
        rest(v)
        XCTAssertEqual(v.rectForTesting, CGRect(x: 0, y: 0, width: 400, height: 800))
        for _ in 0..<30 { v.pinchForTesting(1.1, at: CGPoint(x: 100, y: 200)) }
        XCTAssertGreaterThan(v.rectForTesting.width, 2000)
        v.letGoForTesting()
        rest(v)
        XCTAssertEqual(v.rectForTesting.width, 2000, accuracy: 0.01)
        XCTAssertEqual(v.rectForTesting.minX, 100 - 0.25 * 2000, accuracy: 1) // about the fingers
    }

    @MainActor func testANewSpaceEndsTheSpring() throws {
        try XCTSkipIf(Bounce.still)
        let v = zoomed()
        v.pullForTesting(CGPoint(x: 300, y: 0))
        v.letGoForTesting()
        v.frame.size.height = 500 // the keyboard
        v.layoutIfNeeded()
        XCTAssertLessThanOrEqual(v.rectForTesting.minX, 0)
        XCTAssertFalse(v.glideForTesting(1 / 60))
    }
}
