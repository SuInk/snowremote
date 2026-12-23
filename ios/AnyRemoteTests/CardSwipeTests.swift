import XCTest
@testable import AnyRemote

@MainActor final class CardSwipeTests: XCTestCase {
    func testOnlyASidewaysDragMovesTheCard() {
        XCTAssertTrue(CardSwipe.sideways(CGSize(width: -20, height: 5)))
        XCTAssertFalse(CardSwipe.sideways(CGSize(width: -16, height: 14)))
        XCTAssertFalse(CardSwipe.sideways(CGSize(width: 0, height: 20)))
    }

    func testStaysWithinItsButtons() {
        XCTAssertEqual(CardSwipe.shift(rest: 0, drag: 50, open: 152), 0) // never to the right
        XCTAssertEqual(CardSwipe.shift(rest: 0, drag: -60, open: 152), -60)
        XCTAssertEqual(CardSwipe.shift(rest: -152, drag: -500, open: 152), -182)
    }

    func testOpensOrGoesBack() {
        XCTAssertTrue(CardSwipe.staysOpen(shift: -100, flick: 0, open: 152))
        XCTAssertFalse(CardSwipe.staysOpen(shift: -40, flick: 0, open: 152))
        XCTAssertTrue(CardSwipe.staysOpen(shift: -40, flick: -200, open: 152))
        XCTAssertFalse(CardSwipe.staysOpen(shift: -120, flick: 200, open: 152))
    }
}
