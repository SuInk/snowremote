import XCTest
@testable import AnyRemote

final class HoldMenuTests: XCTestCase {
    /// A hand isn't quite still: a small wobble is still a hold.
    func testASmallWobbleIsStillAHold() {
        XCTAssertFalse(HoldRule.moves(CGSize(width: 5, height: -7)))
    }

    /// Moving the finger, as a scroll or a pull does, ends the hold.
    func testMovingIsNotAHold() {
        XCTAssertTrue(HoldRule.moves(CGSize(width: 0, height: 13)))
        XCTAssertTrue(HoldRule.moves(CGSize(width: -11, height: 11)))
    }

    /// The menu opens only when the finger waited long enough and was let go without moving.
    func testOnlyAStillHoldLetGoOpens() {
        XCTAssertTrue(HoldRule.opens(ready: true, moved: false))
        XCTAssertFalse(HoldRule.opens(ready: true, moved: true))
        XCTAssertFalse(HoldRule.opens(ready: false, moved: false))
    }
}
