import XCTest
@testable import AnyRemote

@MainActor final class CardSwipeTests: XCTestCase {
    func testOnlyASidewaysDragMovesTheCard() {
        XCTAssertTrue(CardSwipe.sideways(CGSize(width: -20, height: 5)))
        XCTAssertFalse(CardSwipe.sideways(CGSize(width: -16, height: 14)))
        XCTAssertFalse(CardSwipe.sideways(CGSize(width: 0, height: 20)))
    }

    func testVerticalPullNeverBeginsCardSwipe() {
        // Pull down or scroll up over a card must let the List handle it.
        XCTAssertFalse(CardSwipe.shouldBegin(velocity: CGPoint(x: 0, y: 300), translation: CGPoint(x: 0, y: 12), isOpen: false))
        XCTAssertFalse(CardSwipe.shouldBegin(velocity: CGPoint(x: -40, y: 200), translation: CGPoint(x: -4, y: 15), isOpen: false))
        XCTAssertFalse(CardSwipe.shouldBegin(velocity: CGPoint(x: 0, y: -300), translation: CGPoint(x: 0, y: -12), isOpen: true))
        // Rightward swipe when closed stays free; leftward opens; rightward when open closes.
        XCTAssertFalse(CardSwipe.shouldBegin(velocity: CGPoint(x: 300, y: 10), translation: CGPoint(x: 15, y: 1), isOpen: false))
        XCTAssertTrue(CardSwipe.shouldBegin(velocity: CGPoint(x: -300, y: 10), translation: CGPoint(x: -15, y: 1), isOpen: false))
        XCTAssertTrue(CardSwipe.shouldBegin(velocity: CGPoint(x: 300, y: 10), translation: CGPoint(x: 15, y: 1), isOpen: true))
        // Fallback to translation when velocity is zero.
        XCTAssertTrue(CardSwipe.shouldBegin(velocity: .zero, translation: CGPoint(x: -20, y: 2), isOpen: false))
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
