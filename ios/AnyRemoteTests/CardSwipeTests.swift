import XCTest
@testable import AnyRemote

@MainActor final class CardSwipeTests: XCTestCase {
    func testOnlyASidewaysDragMovesTheCard() {
        XCTAssertTrue(CardSwipe.sideways(CGSize(width: -20, height: 5)))
        XCTAssertFalse(CardSwipe.sideways(CGSize(width: -16, height: 14)))
        XCTAssertFalse(CardSwipe.sideways(CGSize(width: 0, height: 20)))
        XCTAssertTrue(CardSwipe.sideways(CGSize(width: -7, height: 5))) // a thumb's bow
        XCTAssertLessThan(CardSwipe.slack, 10) // before the list scrolls
    }

    func testACardThatGoesAwayLetsTheListScrollAgain() {
        let all = CardSwipes(), one = UUID(), other = UUID()
        all.drag(one, sideways: true)
        XCTAssertTrue(all.dragging)
        all.drag(other, sideways: false) // another one going away changes nothing
        XCTAssertTrue(all.dragging)
        all.drag(one, sideways: false)
        XCTAssertFalse(all.dragging)
    }

    func testStaysWithinItsButtons() {
        XCTAssertEqual(CardSwipe.shift(rest: 0, drag: 50, open: 152), 0) // never to the right
        XCTAssertEqual(CardSwipe.shift(rest: 0, drag: -60, open: 152), -60)
        XCTAssertEqual(CardSwipe.shift(rest: -152, drag: 40, open: 152), -112)
        // Past them it follows less and less.
        let one = CardSwipe.shift(rest: -152, drag: -50, open: 152), two = CardSwipe.shift(rest: -152, drag: -100, open: 152)
        XCTAssertLessThan(one, -165)
        XCTAssertGreaterThan(one, -202)
        XCTAssertLessThan(two, one)
        XCTAssertLessThan(one - two, -152 - one)
        XCTAssertGreaterThan(CardSwipe.shift(rest: -152, drag: -5000, open: 152), -152 - CardSwipe.room)
    }

    func testOpensOrGoesBack() {
        XCTAssertTrue(CardSwipe.staysOpen(shift: -100, flick: 0, open: 152))
        XCTAssertFalse(CardSwipe.staysOpen(shift: -40, flick: 0, open: 152))
        XCTAssertTrue(CardSwipe.staysOpen(shift: -40, flick: -200, open: 152))
        XCTAssertFalse(CardSwipe.staysOpen(shift: -120, flick: 200, open: 152))
    }
}
