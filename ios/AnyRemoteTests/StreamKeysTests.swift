import XCTest
@testable import AnyRemote

// The same cases as the Android app's StreamKeysTest.kt.
final class StreamKeysTests: XCTestCase {
    func testCommandIsThirdAndShortcutsComeLast() {
        XCTAssertEqual(StreamKey.all.prefix(3).map(\.label), ["Esc", "Tab", "⌘"])
        let first = StreamKey.all.firstIndex { !$0.modifiers.isEmpty }!
        XCTAssertTrue(StreamKey.all[first...].allSatisfy { !$0.modifiers.isEmpty })
    }

    func testCommandGoesWithThePlainKeysOnly() {
        XCTAssertEqual(StreamKey.held([]), ["cmd"])
        XCTAssertEqual(StreamKey.held(["ctrl"]), ["ctrl"])
        XCTAssertEqual(StreamKey.held(["cmd"]), ["cmd"])
    }

    func testALetterTypedIsAKeyAndAWordIsNot() {
        XCTAssertEqual(StreamKey.typed("s")?.name, "s")
        XCTAssertEqual(StreamKey.typed("s")?.modifiers, ["cmd"])
        XCTAssertEqual(StreamKey.typed("Z")?.name, "z")
        XCTAssertEqual(StreamKey.typed("Z")?.modifiers, ["cmd", "shift"])
        XCTAssertEqual(StreamKey.typed(" ")?.name, "space")
        XCTAssertEqual(StreamKey.typed(",")?.name, ",")
        XCTAssertNil(StreamKey.typed("你"))
        XCTAssertNil(StreamKey.typed("ok"))
        XCTAssertNil(StreamKey.typed(""))
    }

    func testTheAppInFrontIsTheOneWithTheFocusedWindow() throws {
        func snapshot(_ front: Bool, focused: String) throws -> StateSnapshot {
            try JSONDecoder().decode(StateSnapshot.self, from: Data("""
            {"host":{"front_window":\(front)},"apps":[
             {"id":"a","name":"A","windows":[{"window_id":1,"focused":\(focused == "a")}]},
             {"id":"b","name":"B","windows":[{"window_id":2},{"window_id":3,"focused":\(focused == "b")}]}]}
            """.utf8))
        }
        XCTAssertEqual(try snapshot(true, focused: "b").frontApp?.id, "b")
        XCTAssertNil(try snapshot(true, focused: "").frontApp)
        XCTAssertNil(try snapshot(false, focused: "b").frontApp) // it doesn't say when that changes
    }
}
