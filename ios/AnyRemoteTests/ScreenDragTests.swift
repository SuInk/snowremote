import XCTest
@testable import AnyRemote

// The same cases as the Android app's ScreenDragTest.kt.
final class ScreenDragTests: XCTestCase {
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

    func testAWideWindowGetsNoTallerThanReadable() {
        XCTAssertEqual(WideFill.height(width: 820, screen: CGSize(width: 390, height: 780)), 1200, accuracy: 0.1)
        XCTAssertEqual(WideFill.height(width: 820, screen: CGSize(width: 768, height: 960)), 1025, accuracy: 0.1) // a tablet: all of it
    }
}
