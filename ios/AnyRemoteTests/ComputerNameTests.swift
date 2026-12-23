import XCTest
@testable import AnyRemote

// The same cases as the Android app's ComputerNameTest.kt.
final class ComputerNameTests: XCTestCase {
    func testWhatItCallsItselfComesBeforeTheAccount() {
        XCTAssertEqual(computerName(now: "plan", last: "plan.local", account: "Mac"), "plan")
        XCTAssertEqual(computerName(now: nil, last: "plan.local", account: "Mac"), "plan")
        XCTAssertEqual(computerName(now: "", last: "", account: "Mac"), "Mac")
        XCTAssertEqual(computerName(now: nil, last: "电脑", account: "miku"), "miku")
        XCTAssertEqual(computerName(now: nil, last: nil, account: ""), "电脑")
    }
}
