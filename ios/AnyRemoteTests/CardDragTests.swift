import XCTest
@testable import AnyRemote

// The same cases as the Android app's CardDragTest.kt.
final class CardDragTests: XCTestCase {
    private let rows: [(group: String?, ids: [String])] = [("家里", ["a", "b"]), ("公司", []), (nil, ["c"])]

    private func moved(_ id: String, to group: String?, after: String?) -> [String] {
        CardDrag.placed(rows, moving: id, to: group, after: after).map { "\($0.group ?? "-"):\($0.id)" }
    }

    func testWithinAGroup() {
        XCTAssertEqual(moved("a", to: "家里", after: "b"), ["家里:b", "家里:a", "-:c"])
        XCTAssertEqual(moved("b", to: "家里", after: nil), ["家里:b", "家里:a", "-:c"])
    }

    func testToAnotherGroup() {
        XCTAssertEqual(moved("a", to: nil, after: "c"), ["家里:b", "-:c", "-:a"])
        XCTAssertEqual(moved("c", to: "公司", after: nil), ["家里:a", "家里:b", "公司:c"])
    }

    /// Moved to another group, the new row shows before the old one goes: its place must stay known.
    @MainActor func testPlaceOutlivesTheOldRow() {
        let frames = CardFrames(), old = UUID(), new = UUID()
        frames.set("c:a", CGRect(x: 0, y: 0, width: 1, height: 1), by: old)
        frames.set("c:a", CGRect(x: 0, y: 9, width: 1, height: 1), by: new)
        frames.remove("c:a", by: old)
        XCTAssertEqual(frames["c:a"]?.minY, 9)
        frames.remove("c:a", by: new)
        XCTAssertNil(frames["c:a"])
    }
}
