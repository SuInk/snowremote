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
        XCTAssertEqual(plan.note, "下次要重新连接。")
    }

    func testTheOneConnectedAndThoseOnlyNearbyStay() {
        let plan = DeletePlan(picked: [computer("a"), computer("b"), computer("c", saved: false)], current: "a")
        XCTAssertEqual(plan.computers.map(\.id), ["b"])
        XCTAssertTrue(plan.note.hasSuffix("另有 2 台正连着或没存在手机里，不删。"))
    }

    func testSavedPasswordsGoWithThem() {
        let picked = [computer("a"), computer("b")]
        XCTAssertTrue(DeletePlan(picked: picked, current: "", passwords: ["b"]).note.contains("开机密码也会删掉。"))
        // That of one which stays isn't said to go.
        XCTAssertFalse(DeletePlan(picked: picked, current: "b", passwords: ["b"]).note.contains("开机密码"))
    }

    func testOneIsAskedAbout() {
        XCTAssertEqual(DeletePlan.note(for: computer("a"), password: false), "下次要重新连接。")
        XCTAssertEqual(DeletePlan.note(for: computer("a", onAccount: true), password: true),
                       "开机密码也会删掉。它在你的账号或设备组里，仍会显示。")
    }

    func testNoneToDeleteSaysWhy() {
        let plan = DeletePlan(picked: [computer("a", saved: false)], current: "")
        XCTAssertEqual(plan.title, "没有可删除的电脑")
        XCTAssertEqual(plan.note, "正连着或没存在手机里的电脑不能删。")
    }

    func testOnesOnTheAccountStayListed() {
        XCTAssertTrue(DeletePlan(picked: [computer("a", onAccount: true)], current: "").note.contains("账号或设备组里的仍会显示。"))
    }
}
