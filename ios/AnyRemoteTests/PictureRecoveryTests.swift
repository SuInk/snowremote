import XCTest
@testable import AnyRemote

final class PictureRecoveryTests: XCTestCase {
    @MainActor func testBoundedRecovery() async {
        var actions: [PictureRecovery.Action] = []
        var delays: [Int] = []
        await PictureRecovery.run(sleep: { delays.append($0) }, pending: { true }, perform: { actions.append($0) })
        XCTAssertEqual(actions, [.keyframe, .keyframe, .restart, .restart, .manual])
        XCTAssertEqual(delays, [1, 2, 3, 5, 8])
    }

    @MainActor func testPictureArrivesDuringWait() async {
        var waiting = true
        await PictureRecovery.run(sleep: { _ in waiting = false }, pending: { waiting }, perform: { _ in XCTFail() })
    }
}
