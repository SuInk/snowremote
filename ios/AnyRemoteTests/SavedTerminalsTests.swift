import XCTest
@testable import AnyRemote

// The same cases as the Android app's SavedTerminalsTest.kt.
final class SavedTerminalsTests: XCTestCase {
    private func session(_ id: String, _ title: String, running: Bool = true) -> TermSession {
        try! JSONDecoder().decode(TermSession.self, from: Data("{\"session_id\":\"\(id)\",\"title\":\"\(title)\",\"running\":\(running)}".utf8))
    }

    func testRunningOnesAreKeptAndSameNamesNumbered() {
        let got = SavedTerminals.from([session("a", "终端"), session("b", "Claude"), session("c", "旧的", running: false), session("d", "")], kept: ["a", "b", "c", "d"])
        XCTAssertEqual(got.map(\.id), ["a", "b", "d"])
        XCTAssertEqual(got.map(\.name), ["终端 1", "Claude", "终端 2"])
    }

    func testOnlyTheAddedAreKept() {
        let now = [session("a", "终端"), session("b", "终端"), session("c", "Claude")]
        XCTAssertEqual(SavedTerminals.from(now, kept: []), [])
        // Named as the list names it while connected; one that ended elsewhere is gone.
        XCTAssertEqual(SavedTerminals.from(now, kept: ["b", "ended"]), [SavedTerminal(id: "b", name: "终端 2")])
    }

    func testOnlyAddedAppsAreListedWhileNotConnected() {
        func raw(_ ids: [String]) -> String {
            String(data: try! JSONEncoder().encode(ids.map { RemoteAppLink(hostID: "h", hostName: "Mac", appID: $0, appName: $0) }), encoding: .utf8)!
        }
        let c = Computer(id: "h", name: "Mac", reach: .tailscale)
        XCTAssertEqual(PinnedApps.listed("[]", raw(["qq", "word"]), c).map(\.appID), [])
        XCTAssertEqual(PinnedApps.listed(raw(["word"]), raw(["qq"]), c).map(\.appID), ["word"])
        // + offers both, each once.
        XCTAssertEqual(PinnedApps.pickable(raw(["word"]), raw(["qq", "word"]), host: "h").map(\.appID), ["qq", "word"])
        XCTAssertEqual(PinnedApps.pickable(raw(["word"]), raw(["qq"]), host: "other"), [])
        XCTAssertEqual(PinnedApps.listed("[]", raw(["qq", "word"]), c, query: "qq").map(\.appID), ["qq"]) // a search still finds it
    }

    func testLastOpenComesBeforeTheTitle() {
        XCTAssertEqual(PinnedApps.lastOpen(""), "上次开着")
        XCTAssertEqual(PinnedApps.lastOpen("收件箱"), "上次开着 · 收件箱")
    }

    func testAFoldedComputerIsFoldedOnThatPageOnly() {
        var raw = "[]"
        FoldedLists.setOpen(&raw, ManualOrder.windows("h"), false)
        XCTAssertEqual(FoldedLists.decode(raw), [ManualOrder.windows("h")])
        FoldedLists.setOpen(&raw, ManualOrder.terminals("h"), false)
        FoldedLists.setOpen(&raw, ManualOrder.windows("h"), true)
        XCTAssertEqual(FoldedLists.decode(raw), [ManualOrder.terminals("h")])
        XCTAssertEqual(FoldedLists.decode(""), [])
    }
}
