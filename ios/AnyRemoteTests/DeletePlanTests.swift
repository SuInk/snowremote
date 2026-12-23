import XCTest
@testable import AnyRemote

// The same cases as the Android app's DeletePlanTest.kt.
final class DeletePlanTests: XCTestCase {
    private func computer(_ id: String, saved: Bool = true, onAccount: Bool = false) -> Computer {
        Computer(id: id, name: id, reach: .offline, onAccount: onAccount,
                 saved: saved ? SavedComputer(hostID: id, name: id, endpoints: "", lastConnected: .now) : nil)
    }

    func testTheOnesRememberedAreDeleted() {
        let plan = DeletePlan(picked: [computer("a"), computer("b")], current: "")
        XCTAssertEqual(plan.computers.map(\.id), ["a", "b"])
        XCTAssertEqual(plan.note, "手机不再记住这些电脑，下次要重新连接。")
    }

    func testTheOneConnectedAndThoseOnlyNearbyStay() {
        let plan = DeletePlan(picked: [computer("a"), computer("b"), computer("c", saved: false)], current: "a")
        XCTAssertEqual(plan.computers.map(\.id), ["b"])
        XCTAssertTrue(plan.note.hasSuffix("另有 2 台正连着或没存在手机里，这次不删。"))
    }

    func testNoneToDeleteSaysWhy() {
        let plan = DeletePlan(picked: [computer("a", saved: false)], current: "")
        XCTAssertEqual(plan.title, "没有可删除的电脑")
        XCTAssertEqual(plan.note, "选中的电脑正连着，或只是在附近找到、没存在手机里。")
    }

    func testOnesOnTheAccountStayListed() {
        XCTAssertTrue(DeletePlan(picked: [computer("a", onAccount: true)], current: "").note.contains("在你账号里的仍会显示在列表中。"))
    }
}
