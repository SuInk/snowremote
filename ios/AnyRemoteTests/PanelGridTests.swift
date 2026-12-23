import XCTest
@testable import AnyRemote

final class PanelGridTests: XCTestCase {
    private func height(_ count: Int, compact: Bool = false) -> CGFloat? {
        PanelGrid<Never>.scrollHeight(count: count, compact: compact)
    }

    func testAllRowsShowWhileTheyFit() {
        XCTAssertNil(height(1))
        XCTAssertNil(height(12))
        XCTAssertNil(height(4, compact: true))
    }

    func testMoreRowsScrollWithHalfOfOneInSight() {
        XCTAssertEqual(height(13), 3 * 78 + 35)
        XCTAssertEqual(height(40), height(13))
        XCTAssertEqual(height(5, compact: true), 78 + 35)
    }
}
