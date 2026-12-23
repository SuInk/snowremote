import XCTest
@testable import AnyRemote

// The same cases as the Android app's TerminalTabTest.kt.
final class TerminalTabTests: XCTestCase {
    private func session(_ id: String, _ title: String, running: Bool = true) -> TermSession {
        try! JSONDecoder().decode(TermSession.self, from: Data("{\"session_id\":\"\(id)\",\"title\":\"\(title)\",\"running\":\(running)}".utf8))
    }

    func testSameNamesAreNumbered() {
        let all = [session("a", "终端"), session("b", "Claude"), session("c", "")]
        XCTAssertEqual(TerminalTab.all(all, open: all[0]).map(\.name), ["终端 1", "Claude", "终端 2"])
    }

    func testEndedOnesAreLeftOutButTheOpenOneStays() {
        let all = [session("a", "A", running: false), session("b", "B", running: false), session("c", "C")]
        XCTAssertEqual(TerminalTab.all(all, open: all[1]).map(\.id), ["b", "c"])
        XCTAssertEqual(TerminalTab.all([], open: all[2]).map(\.id), ["c"])
    }

    func testEndingOneGoesToItsNeighbour() {
        let all = [session("a", "A"), session("b", "B"), session("c", "C")]
        let tabs = TerminalTab.all(all, open: all[0])
        XCTAssertEqual(TerminalTab.after(ending: "a", in: tabs)?.sessionID, "b")
        XCTAssertEqual(TerminalTab.after(ending: "c", in: tabs)?.sessionID, "b")
        XCTAssertNil(TerminalTab.after(ending: "a", in: Array(tabs.prefix(1))))
    }
}
