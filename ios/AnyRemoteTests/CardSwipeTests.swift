import XCTest
@testable import AnyRemote

@MainActor final class CardSwipeTests: XCTestCase {
    func testDeviceActionsHaveTheSameOrderAndTapTargets() {
        var tapped: [String] = []
        let actions = CardAction.manage(edit: { tapped.append("edit") }, delete: { tapped.append("confirm") })
        XCTAssertEqual(actions.map(\.symbol), ["pencil", "trash"])
        XCTAssertEqual(actions.map(\.color), [.gray, .red])
        XCTAssertTrue(tapped.isEmpty)
        actions.forEach { $0.run() }
        XCTAssertEqual(tapped, ["edit", "confirm"])
        XCTAssertEqual(CardAction.manage(edit: {}, delete: nil).map(\.symbol), ["pencil"])
    }

    func testOnlyASidewaysDragMovesTheCard() {
        XCTAssertTrue(CardSwipe.sideways(CGSize(width: -20, height: 5)))
        XCTAssertFalse(CardSwipe.sideways(CGSize(width: -16, height: 14)))
        XCTAssertFalse(CardSwipe.sideways(CGSize(width: 0, height: 20)))
        XCTAssertTrue(CardSwipe.sideways(CGSize(width: -7, height: 5))) // a thumb's bow
        XCTAssertLessThan(CardSwipe.slack, 10) // before the list scrolls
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
