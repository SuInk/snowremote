import XCTest
@testable import AnyRemote

// The same cases as the Android app's SavedTerminalsTest.kt and the Mac's last_terminals_test.go.
final class SavedTerminalsTests: XCTestCase {
    private func session(_ id: String, _ title: String, running: Bool = true) -> TermSession {
        try! JSONDecoder().decode(TermSession.self, from: Data("{\"session_id\":\"\(id)\",\"title\":\"\(title)\",\"running\":\(running)}".utf8))
    }

    func testRunningOnesAreKeptAndSameNamesNumbered() {
        let got = SavedTerminals.from([session("a", "终端"), session("b", "Claude"), session("c", "旧的", running: false), session("d", "")])
        XCTAssertEqual(got.map(\.id), ["a", "b", "d"])
        XCTAssertEqual(got.map(\.name), ["终端 1", "Claude", "终端 2"])
    }

    func testOnlyTheNewestAreKept() {
        let got = SavedTerminals.from("abcdefghij".map { session(String($0), String($0)) })
        XCTAssertEqual(got.map(\.id).joined(), "cdefghij")
    }
}
