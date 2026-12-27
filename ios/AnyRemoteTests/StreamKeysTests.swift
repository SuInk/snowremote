import XCTest
@testable import AnyRemote

// The same cases as the Android app's StreamKeysTest.kt.
final class StreamKeysTests: XCTestCase {
    func testDesktopShortcutModifiersMatchTheirLabels() {
        for (kind, user, os, modifier) in [("rdp", "user", "windows", "ctrl"),
                                           ("vnc", "user", "darwin", "cmd"),
                                           ("vnc", "", "linux", "ctrl")] {
            var host = SSHHost()
            host.kind = kind
            host.user = user
            XCTAssertEqual(host.desktopOS, os)
            let copy = StreamKey.all(os: host.desktopOS).first { $0.name == "c" }!
            XCTAssertEqual(host.desktopModifiers(copy.modifiers), [modifier])
            XCTAssertEqual(host.desktopModifiers(["cmd", "shift"]), [modifier, "shift"])
            XCTAssertEqual(host.desktopModifiers(["ctrl", "alt"]), ["ctrl", "alt"])
        }
    }

    func testCommandIsThirdAndShortcutsComeLast() {
        for (os, command) in [("darwin", "⌘"), ("windows", "Ctrl"), ("linux", "Ctrl")] {
            let all = StreamKey.all(os: os)
            XCTAssertEqual(all.prefix(3).map(\.label), ["Esc", "Tab", command])
            XCTAssertEqual(all.filter(\.isCommand).count, 1)
            XCTAssertEqual(Set(all.map(\.label)).count, all.count)
            let first = all.firstIndex { !$0.modifiers.isEmpty }!
            XCTAssertTrue(all[first...].allSatisfy { !$0.modifiers.isEmpty })
        }
    }

    func testAPCHasItsOwnKeys() {
        let windows = StreamKey.all(os: "windows"), linux = StreamKey.all(os: "linux")
        XCTAssertFalse((windows + linux).contains { $0.label.contains("⌘") })
        XCTAssertEqual(windows.first { $0.label == "Alt+Tab" }?.modifiers, ["alt"])
        XCTAssertEqual(windows.last, StreamKey(label: "Win", name: "escape", modifiers: ["ctrl"]))
        XCTAssertFalse(linux.contains { $0.label == "Win" })
        XCTAssertEqual(StreamKey.all(os: nil), StreamKey.all(os: "darwin"))
        XCTAssertEqual(StreamKey.all(os: ""), StreamKey.all(os: "darwin"))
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
