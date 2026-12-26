import XCTest
@testable import AnyRemote

final class EasyPullTests: XCTestCase {
    /// About 80 points of the finger do it; the system's own takes some 300.
    func testAShortPullRefreshes() {
        XCTAssertTrue(PullRule.refreshes(shown: Bounce.rubber(85, room: 874), busy: false))
        XCTAssertFalse(PullRule.refreshes(shown: Bounce.rubber(40, room: 874), busy: false))
    }

    func testNotTwiceAtOnce() {
        XCTAssertFalse(PullRule.refreshes(shown: 200, busy: true))
    }
}
