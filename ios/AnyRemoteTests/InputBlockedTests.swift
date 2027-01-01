import XCTest
@testable import AnyRemote

final class InputBlockedTests: XCTestCase {
    func testReadsWhatBlocksTheInput() throws {
        let read = { (json: String) in try JSONDecoder().decode(HostInfo.self, from: Data(json.utf8)).inputBlockedBy }
        XCTAssertEqual(try read(#"{"host_id":"a","input_blocked_by":"白银之城"}"#), "白银之城")
        XCTAssertEqual(try read(#"{"host_id":"a"}"#), "") // an older computer, or nothing in the way
    }

    func testSaysWhichWindow() {
        XCTAssertTrue(InputBlockedNotice.reason("白银之城").contains("白银之城"))
        XCTAssertFalse(InputBlockedNotice.reason("?").contains("?"))
        XCTAssertEqual(InputBlockedNotice.short(String(repeating: "长", count: 40)).count, 24)
    }
}
