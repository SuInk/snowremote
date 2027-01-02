import XCTest
@testable import AnyRemote

// The same cases as the Android app's ScreenDragTest.kt.
final class ScreenDragTests: XCTestCase {
    @MainActor func testDesktopPansOnBothAxesOnlyInMagnifiedTouchMode() {
        let view = RemoteScreenUIView(frame: CGRect(x: 0, y: 0, width: 400, height: 800))
        view.mode = .custom
        view.layoutIfNeeded()
        view.panZoomedDesktop = true
        XCTAssertFalse(view.pansBothAxes)
        view.setDesktopZoom(1.5)
        XCTAssertTrue(view.pansBothAxes)
        view.setDesktopZoom(1)
        XCTAssertFalse(view.pansBothAxes)
        view.setDesktopZoom(2)
        XCTAssertTrue(view.pansBothAxes)
        view.pointer = true
        XCTAssertFalse(view.pansBothAxes)
        view.pointer = false
        view.panZoomedDesktop = false
        XCTAssertFalse(view.pansBothAxes)
    }

    @MainActor func testZoomedTrackpadScrollsAtCursorUntilPinch() {
        let v = RemoteScreenUIView(frame: CGRect(x: 0, y: 0, width: 400, height: 800))
        v.pointer = true
        v.cursor = CGPoint(x: 0.6, y: 0.4)
        v.layoutIfNeeded()
        v.zoomForTesting(2)
        v.fingersDown(CGPoint(x: 100, y: 400), CGPoint(x: 200, y: 400))
        v.fingersMoved(CGPoint(x: 100, y: 380), CGPoint(x: 200, y: 380))
        XCTAssertEqual(v.twoScroll, v.cursor)
        v.fingersMoved(CGPoint(x: 60, y: 380), CGPoint(x: 240, y: 380))
        XCTAssertEqual(v.two.kind, .pinch)
        XCTAssertNil(v.twoScroll)
    }

    @MainActor func testWideWindowScrollsVerticallyAndPansSideways() {
        let v = RemoteScreenUIView(frame: CGRect(x: 0, y: 0, width: 400, height: 800))
        v.mode = .reflow
        v.singleWindow = true
        v.layoutIfNeeded()
        v.show(picture(920, 1058))
        XCTAssertGreaterThan(v.rectForTesting.width, v.bounds.width)
        let a = CGPoint(x: 100, y: 400), b = CGPoint(x: 200, y: 400)
        let anchor = v.windowPoint(CGPoint(x: 150, y: 400))
        XCTAssertNotNil(anchor)
        for dy: CGFloat in [-20, 20] {
            v.fingersDown(a, b)
            v.fingersMoved(CGPoint(x: 102, y: 400 + dy), CGPoint(x: 202, y: 400 + dy))
            XCTAssertEqual(v.twoScroll, anchor)
        }
        v.fingersDown(a, b)
        v.fingersMoved(CGPoint(x: 80, y: 400), CGPoint(x: 180, y: 400))
        XCTAssertNil(v.twoScroll)
        v.zoomForTesting(1.5)
        v.fingersDown(a, b)
        v.fingersMoved(CGPoint(x: 100, y: 380), CGPoint(x: 200, y: 380))
        XCTAssertNil(v.twoScroll)
    }

    func testZoomedInSidewaysMovesThePicture() {
        XCTAssertEqual(ScreenDrag.decide(along: 12, across: 0, wide: true, zoomed: true), .movePicture)
        XCTAssertEqual(ScreenDrag.decide(along: -12, across: 5, wide: true, zoomed: true), .movePicture)
    }

    func testZoomedInUpAndDownScrollsWithoutDriftingSideways() {
        XCTAssertEqual(ScreenDrag.decide(along: 0, across: 12, wide: true, zoomed: true), .scrollUpDown)
        XCTAssertEqual(ScreenDrag.decide(along: 4, across: -12, wide: true, zoomed: true), .scrollUpDown)
    }

    func testASlantIsOneOrTheOther() {
        XCTAssertEqual(ScreenDrag.decide(along: 10, across: 10, wide: true, zoomed: true), .scrollUpDown)
        XCTAssertEqual(ScreenDrag.decide(along: 13, across: 10, wide: true, zoomed: true), .movePicture)
    }

    func testAPictureThatFitsScrollsTheComputerBothWays() {
        XCTAssertEqual(ScreenDrag.decide(along: 12, across: 0, wide: false, zoomed: false), .scroll)
        XCTAssertEqual(ScreenDrag.decide(along: 0, across: 12, wide: false, zoomed: false), .scroll)
        // Pinched larger, but still no wider than the screen: nothing to move to.
        XCTAssertEqual(ScreenDrag.decide(along: 12, across: 0, wide: false, zoomed: true), .scroll)
    }

    func testColumnsNotZoomedStayAsTheyWere() {
        XCTAssertEqual(ScreenDrag.decide(along: 12, across: 0, wide: true, zoomed: false), .movePicture)
        XCTAssertEqual(ScreenDrag.decide(along: 10, across: 10, wide: true, zoomed: false), .scroll)
    }

    func testStopsAtTheEdges() {
        // 300 long on a screen from 0 to 100: it may start anywhere from -200 to 0.
        XCTAssertEqual(ScreenDrag.held(-50, length: 300, from: 0, to: 100), -50)
        XCTAssertEqual(ScreenDrag.held(40, length: 300, from: 0, to: 100), 0)
        XCTAssertEqual(ScreenDrag.held(-260, length: 300, from: 0, to: 100), -200)
        // No longer than the screen: in the middle.
        XCTAssertEqual(ScreenDrag.held(35, length: 60, from: 0, to: 100), 20)
    }
}

final class CursorFollowTests: XCTestCase {
    func testWellInsideNothingMoves() {
        XCTAssertEqual(ScreenDrag.follow(200, from: 0, to: 400, margin: 36), 0)
    }

    func testPastAnEdgeThePictureComesAlong() {
        // The cursor 10 past the right edge's margin: the picture moves 10 to the left.
        XCTAssertEqual(ScreenDrag.follow(374, from: 0, to: 400, margin: 36), -10)
        XCTAssertEqual(ScreenDrag.follow(20, from: 0, to: 400, margin: 36), 16)
    }

    func testAScreenNarrowerThanTwoMarginsKeepsItInTheMiddle() {
        XCTAssertEqual(ScreenDrag.follow(10, from: 0, to: 40, margin: 36), 10)
    }
}

final class TailscaleAddressTests: XCTestCase {
    func testTailscaleAddresses() {
        XCTAssertTrue(AppModel.tailscaleAddress("100.101.102.103:7890"))
        XCTAssertTrue(AppModel.tailscaleAddress("ws://100.64.0.1:7890/ws"))
        XCTAssertFalse(AppModel.tailscaleAddress("100.128.0.1:7890"))
        XCTAssertFalse(AppModel.tailscaleAddress("ws://192.168.1.20:7890/ws"))
        XCTAssertFalse(AppModel.tailscaleAddress(""))
    }

    func testAnAppWiderThanThePhoneFillsItsHeight() {
        let phone = CGSize(width: 390, height: 780)
        XCTAssertNil(WideFill.scale(picture: CGSize(width: 1200, height: 2400), screen: phone)) // the phone's shape
        XCTAssertEqual(WideFill.scale(picture: CGSize(width: 1640, height: 2400), screen: phone)!, 780.0 / 2400, accuracy: 1e-6)
        XCTAssertNil(WideFill.scale(picture: CGSize(width: 1920, height: 1080), screen: phone)) // a monitor
        XCTAssertNil(WideFill.scale(picture: CGSize(width: 1640, height: 600), screen: CGSize(width: 780, height: 390))) // turned
        // One window that can't be sized (UU远程) is as readable as the others.
        XCTAssertEqual(WideFill.scale(picture: CGSize(width: 1840, height: 1360), screen: phone, window: true)!, 780.0 / 1360, accuracy: 1e-6)
        XCTAssertNil(WideFill.scale(picture: CGSize(width: 1200, height: 2400), screen: phone, window: true))
    }

    func testTwoFingersScrollOrPinchButNotBoth() {
        var two = TwoFingers()
        two.feed(x: 3, y: -5, spread: 6)
        XCTAssertNil(two.kind) // shaky fingers, still a tap
        two.feed(x: 2, y: -20, spread: 9)
        XCTAssertEqual(two.kind, .move)
        XCTAssertFalse(two.sideways) // straight up: doesn't drift sideways
        two.feed(x: 30, y: -160, spread: 60) // the fingers drift apart on a long scroll
        XCTAssertEqual(two.kind, .move)

        two = TwoFingers()
        two.feed(x: 6, y: 1, spread: 13) // one finger stays, the other goes
        XCTAssertEqual(two.kind, .pinch)
        two.feed(x: 90, y: 0, spread: 13)
        XCTAssertEqual(two.kind, .pinch)

        two = TwoFingers()
        two.feed(x: 7, y: 6, spread: 8)
        XCTAssertTrue(two.kind == .move && two.sideways && two.upDown) // slanting: both ways
        two.feed(x: 9, y: 9, spread: -40) // it was a pinch after all
        XCTAssertEqual(two.kind, .pinch)
    }

    @MainActor func testADragPastThePictureStaysAtItsEdge() {
        let v = RemoteScreenUIView(frame: CGRect(x: 0, y: 0, width: 400, height: 800))
        v.layoutIfNeeded()
        XCTAssertNil(v.windowPoint(CGPoint(x: 200, y: 900)))
        XCTAssertEqual(v.nearestPoint(CGPoint(x: 200, y: 900)), CGPoint(x: 0.5, y: 1))
        XCTAssertEqual(v.nearestPoint(CGPoint(x: -50, y: 400)), CGPoint(x: 0, y: 0.5))
    }

    func testLessHeightIsNoNewShapeForTheComputersScreen() {
        var shape = DesktopShape()
        let whole = CGSize(width: 402, height: 709)
        XCTAssertTrue(shape.take(whole))
        XCTAssertFalse(shape.take(CGSize(width: 402, height: 385))) // the keyboard: made it 626 × 600
        XCTAssertFalse(shape.take(.zero))
        XCTAssertEqual(shape.size, whole)
        XCTAssertTrue(shape.take(CGSize(width: 402, height: 760))) // a bar went
        XCTAssertTrue(shape.take(CGSize(width: 756, height: 330))) // the phone turned
        XCTAssertEqual(shape.size, CGSize(width: 756, height: 330))
        // First measured with the keyboard up: the whole, once that is gone.
        shape = DesktopShape()
        XCTAssertTrue(shape.take(CGSize(width: 402, height: 385)))
        XCTAssertTrue(shape.take(whole))
        // Known from before: the whole from the start, and nothing changes after.
        shape = DesktopShape()
        XCTAssertTrue(shape.take(CGSize(width: 402, height: 385), known: 709))
        XCTAssertEqual(shape.size, whole)
        XCTAssertFalse(shape.take(whole, known: 709))
    }

    func testHeightsAreKeptForThisVersion() {
        let store = UserDefaults(suiteName: "KnownHeightsTests")!
        defer { store.removePersistentDomain(forName: "KnownHeightsTests") }
        let one = KnownHeights(store: store, version: "1")
        XCTAssertEqual(one.height(at: 402), 0)
        one.keep(CGSize(width: 402, height: 709))
        one.keep(CGSize(width: 756, height: 330))
        XCTAssertEqual(one.height(at: 402), 709)
        XCTAssertEqual(one.height(at: 756), 330)
        XCTAssertEqual(KnownHeights(store: store, version: "2").height(at: 402), 0)
    }

    func testTheComputersScreenHasThePhonesPixels() {
        // iPhone 16: 1179 pixels across, two of the computer's to a point.
        let area = CGSize(width: 393, height: 793)
        XCTAssertTrue(ScreenRoom.large.screen(for: area, scale: 3) == (590, 1190))
        XCTAssertTrue(ScreenRoom.large.screen(for: CGSize(width: 793, height: 393), scale: 3) == (1190, 590))
        XCTAssertTrue(ScreenRoom.medium.screen(for: area, scale: 3) == (786, 1586))
        XCTAssertTrue(ScreenRoom.wide.screen(for: area, scale: 3) == (952, 1920)) // as tall as it can be, in the same shape
        XCTAssertTrue(ScreenRoom.large.screen(for: CGSize(width: 375, height: 600), scale: 2) == (600, 960)) // an iPhone SE
        XCTAssertTrue(ScreenRoom.large.screen(for: .zero, scale: 3) == (0, 0))
        // And the picture is sent with all of them: 1024 of 1179 blurred the text.
        XCTAssertEqual(StreamSession.widthCap(pixels: 1179), 1180)
    }

    func testAPictureOfThePhonesPixelsIsNotStretched() throws {
        let area = CGRect(x: 0, y: 0, width: 393, height: 793)
        let r = try XCTUnwrap(PixelFit.rect(picture: CGSize(width: 1180, height: 2380), in: area, scale: 3))
        XCTAssertEqual(r.width * 3, 1180, accuracy: 0.001)
        XCTAssertEqual(r.height * 3, 2380, accuracy: 0.001)
        XCTAssertEqual(r.minX * 3, (r.minX * 3).rounded(), accuracy: 0.001)
        XCTAssertLessThanOrEqual(r.minX, 0) // no gap at a side
        XCTAssertGreaterThanOrEqual(r.maxX, area.maxX - 0.001)
        XCTAssertNil(PixelFit.rect(picture: CGSize(width: 1024, height: 2066), in: area, scale: 3)) // fewer: stretched
    }

    @MainActor func testTheKeyboardSlidingOutIsNotMeasured() {
        let v = RemoteScreenUIView(frame: CGRect(x: 0, y: 0, width: 402, height: 709))
        var seen: [CGFloat] = []
        v.onViewport = { seen.append($0.height) }
        v.layoutIfNeeded()
        let c = NotificationCenter.default
        c.post(name: UIResponder.keyboardWillShowNotification, object: nil)
        v.frame.size.height = 385
        v.layoutIfNeeded()
        v.frame.size.height = 600 // on its way out
        v.layoutIfNeeded()
        v.frame.size.height = 709
        c.post(name: UIResponder.keyboardDidHideNotification, object: nil)
        v.layoutIfNeeded()
        XCTAssertEqual(seen, [709])
        // 分屏, without a keyboard: a window follows its pane.
        v.frame.size.height = 350
        v.layoutIfNeeded()
        XCTAssertEqual(seen, [709, 350])
    }

    @MainActor func testAScreenThatChangesShapeStartsFromTheWhole() {
        let v = RemoteScreenUIView(frame: CGRect(x: 0, y: 0, width: 402, height: 709))
        v.mode = .reflow
        var shown: CGFloat = 0
        v.onShownWidth = { shown = $0 }
        v.layoutIfNeeded()
        v.show(picture(600, 1058))
        XCTAssertEqual(shown, 402, accuracy: 0.1) // the phone's shape: all of it, edge to edge
        v.show(picture(920, 1058)) // UU远程 came to the front
        XCTAssertEqual(shown, 709 * 920 / 1058, accuracy: 0.1)
        v.zoomForTesting(0.1) // pinched out: all of it, with bars
        XCTAssertEqual(shown, 402, accuracy: 0.1)
        v.show(picture(460, 529)) // the same shape in fewer pixels
        XCTAssertEqual(shown, 402, accuracy: 0.1)
        v.show(picture(600, 1058)) // and went behind again: not left small
        XCTAssertEqual(shown, 402, accuracy: 0.1)
        v.show(picture(920, 1058))
        XCTAssertEqual(shown, 709 * 920 / 1058, accuracy: 0.1)
    }

    func testAWideWindowGetsNoTallerThanReadable() {
        XCTAssertEqual(WideFill.height(width: 820, screen: CGSize(width: 390, height: 780)), 1200, accuracy: 0.1)
        XCTAssertEqual(WideFill.height(width: 820, screen: CGSize(width: 768, height: 960)), 1025, accuracy: 0.1) // a tablet: all of it
    }

    func testKeyboardStartKeepsTopAddressBarUnlessBottomInputNeedsRoom() {
        // 730-point portrait browser in 380-point space above the keyboard.
        XCTAssertEqual(ScreenDrag.keyboardStart(before: 0, length: 730, from: 0, to: 380, tap: nil), 0)
        XCTAssertEqual(ScreenDrag.keyboardStart(before: 0, length: 730, from: 0, to: 380, tap: 0.06), 0) // address bar
        XCTAssertEqual(ScreenDrag.keyboardStart(before: 0, length: 730, from: 0, to: 380, tap: 0.40), 0) // upper-half search box
        // Mid-page input at 401.5pt shifts up just enough to sit 72pt above the 380pt keyboard top.
        XCTAssertEqual(ScreenDrag.keyboardStart(before: 0, length: 730, from: 0, to: 380, tap: 0.55), 308 - 401.5, accuracy: 0.01)
        // Bottom input shifts up to the bottom edge without showing a gap.
        XCTAssertEqual(ScreenDrag.keyboardStart(before: 0, length: 730, from: 0, to: 380, tap: 0.95), -350, accuracy: 0.01)
    }

    func testEdgePullBringsHiddenTopAddressBarBackWithoutStealingPageScroll() {
        // Top hidden above the viewport: pulling down from the top zone pulls the picture.
        XCTAssertTrue(ScreenDrag.edgePull(at: 24, from: 0, to: 380, along: 2, across: 20, startHidden: true, endHidden: false))
        // Dragging down in the middle of the page still scrolls the webpage.
        XCTAssertFalse(ScreenDrag.edgePull(at: 180, from: 0, to: 380, along: 2, across: 20, startHidden: true, endHidden: false))
        // When the top is already visible, pulling down from the top edge scrolls the webpage.
        XCTAssertFalse(ScreenDrag.edgePull(at: 24, from: 0, to: 380, along: 2, across: 20, startHidden: false, endHidden: true))
        // Bottom hidden behind the keyboard: pulling up from the bottom zone pushes the picture back.
        XCTAssertTrue(ScreenDrag.edgePull(at: 360, from: 0, to: 380, along: 2, across: -20, startHidden: false, endHidden: true))
    }

    @MainActor func testFollowPhoneKeyboardKeepsAddressBarAndPullsBackFromBottomInput() {
        let v = RemoteScreenUIView(frame: CGRect(x: 0, y: 0, width: 390, height: 780))
        v.mode = .reflow
        v.layoutIfNeeded()
        v.show(picture(780, 1560))

        // Trackpad click on the browser's address bar at the top: address bar stays at y = 0.
        v.pointer = true
        v.cursor = CGPoint(x: 0.5, y: 0.06)
        v.noteClick(at: v.cursor!)
        v.keyboardUp = true
        v.frame.size.height = 390
        v.layoutIfNeeded()
        XCTAssertEqual(v.rectForTesting.minY, 0, accuracy: 0.5)

        // Clicking a bottom webpage input shifts up; moving the cursor back to the top pulls the address bar back.
        v.keyboardUp = false
        v.frame.size.height = 780
        v.layoutIfNeeded()
        v.cursor = CGPoint(x: 0.5, y: 0.90)
        v.noteClick(at: v.cursor!)
        v.keyboardUp = true
        v.frame.size.height = 390
        v.layoutIfNeeded()
        XCTAssertLessThan(v.rectForTesting.minY, -300)
        v.cursor = CGPoint(x: 0.5, y: 0.03)
        XCTAssertGreaterThan(v.rectForTesting.minY, -30)

        // In touch mode, a one-finger pull down from the top edge decides .pullPicture, while middle scrolls.
        v.pointer = false
        v.cursor = nil
        v.keyboardUp = false
        v.frame.size.height = 780
        v.layoutIfNeeded()
        v.noteClick(at: CGPoint(x: 0.5, y: 0.90))
        v.keyboardUp = true
        v.frame.size.height = 390
        v.layoutIfNeeded()
        XCTAssertLessThan(v.rectForTesting.minY, -300)
        XCTAssertEqual(v.decidePan(from: CGPoint(x: 195, y: 20), by: CGPoint(x: 0, y: 18)), .pullPicture)
        XCTAssertEqual(v.decidePan(from: CGPoint(x: 195, y: 200), by: CGPoint(x: 0, y: 18)), .scroll)

        // Pulling down brings the top address bar back to y = 0, and clicking the address bar while
        // the keyboard is already open keeps it at y = 0 instead of jumping back down.
        v.pullForTesting(CGPoint(x: 0, y: 400))
        v.letGoForTesting()
        while v.glideForTesting(1 / 60) {}
        XCTAssertEqual(v.rectForTesting.minY, 0, accuracy: 0.5)
        v.noteClick(at: CGPoint(x: 0.5, y: 0.05))
        v.focusTick += 1
        XCTAssertEqual(v.rectForTesting.minY, 0, accuracy: 0.5)

        // Clicking an input half-hidden near the keyboard while already open shifts just enough to clear it.
        v.noteClick(at: CGPoint(x: 0.5, y: 0.48))
        v.focusTick += 1
        XCTAssertLessThan(v.rectForTesting.minY, -40)
        XCTAssertGreaterThan(v.rectForTesting.minY, -80)

        // Even if the system keyboard shrinks the view frame BEFORE keyboardUp turns true,
        // clicking an upper-half box still keeps the top address bar at y = 0.
        v.keyboardUp = false
        v.frame.size.height = 390 // frame already shrunk by system keyboard
        v.layoutIfNeeded()
        v.noteClick(at: CGPoint(x: 0.5, y: 0.26))
        v.keyboardUp = true
        v.layoutIfNeeded()
        XCTAssertEqual(v.rectForTesting.minY, 0, accuracy: 0.5)
    }
}

private func picture(_ w: Int, _ h: Int) -> Picture {
    let c = CGContext(data: nil, width: w, height: h, bitsPerComponent: 8, bytesPerRow: 0, space: CGColorSpaceCreateDeviceRGB(),
                      bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
    return Picture(c.makeImage()!)
}
