import XCTest
@testable import AnyRemote

final class ComputerMenuTests: XCTestCase {
    func testOldComputerKeepsDirectAccessWithAnUpgradeHint() throws {
        let decoder = JSONDecoder()
        let old = try decoder.decode(HostInfo.self, from: Data(#"{"version":"3.0.0","host_id":"pc"}"#.utf8))
        let new = try decoder.decode(HostInfo.self, from: Data(#"{"version":"3.0.0","device_group":true}"#.utf8))
        XCTAssertTrue(old.upgradeForPairing)
        XCTAssertFalse(new.upgradeForPairing)
        XCTAssertFalse(HostInfo().upgradeForPairing)
    }

    func testUpdateIsNotShownAsAnOfflineComputer() {
        var state = ConnectionState()
        state.errorCode = "upgrade_required"
        state.errorMessage = "请升级远端电脑上的 SnowRemote，再重新连接。"
        let f = ConnectFailure(state, signedOut: true)
        XCTAssertEqual(f.reason, state.errorMessage)
        XCTAssertTrue(f.answered)
        XCTAssertFalse(f.offerSignIn || f.offerTailscale || f.offerFeedback)
    }

    func testOptionalAccountDoesNotDuplicateOrReplacePairedDevices() throws {
        let paired = GroupDevice(id: "a", name: "Mac", platform: "mac", online: true)
        let account = try JSONDecoder().decode([AccountDevice].self, from: Data(
            #"[{"device_id":"a","device_name":"Old"},{"device_id":"b","device_name":"Mac"}]"#.utf8
        ))
        let both = GroupDevice.merged([paired], account: account)
        XCTAssertEqual(both.map(\.id), ["a", "b"])
        XCTAssertEqual(both.first, paired)
        XCTAssertEqual(GroupDevice.merged([paired], account: []), [paired])
        XCTAssertEqual(GroupDevice.merged([], account: account).count, 2)
    }

    func testDevicesAlwaysStartWithOneLocalRow() {
        let local = GroupDevice(id: "me", name: "iPhone", platform: "ios", isSelf: true)
        let pc = GroupDevice(id: "desk", name: "Mac", platform: "darwin")
        let linked = GroupDevice(id: "me", name: "Phone", platform: "ios", isSelf: true)
        XCTAssertEqual(GroupDevice.ordered([], local: local), [local])
        XCTAssertEqual(GroupDevice.ordered([pc, linked], local: local), [linked, pc])
        XCTAssertEqual(GroupDevice.ordered([pc, local, linked], local: local), [local, pc])
    }

    func testMatchingCodeKeepsLeadingZerosAndAcceptsPastedSpaces() {
        XCTAssertEqual(DeviceGroup.matchingDigits("001 284"), "001284")
        XCTAssertEqual(DeviceGroup.matchingDigits("123-45 678"), "123456")
        XCTAssertEqual(DeviceGroup.matchingDigits("三a4"), "4")
        XCTAssertEqual(DeviceGroup.matchingDigits("００１ ２８４"), "001284")
        XCTAssertEqual(DeviceGroup.matchingDigits("٠١٢-٣٤٥"), "012345")
        XCTAssertEqual(DeviceGroup.matchingDigits("Ⅳ²万"), "")
    }

    private func menu(live: Bool, failed: Bool = false, gui: Bool = true, power: Bool = false, wakes: Bool = false, saved: Bool = true) -> [[ComputerMenuItem]] {
        ComputerMenuItem.sections(live: live, failed: failed, gui: gui, power: power, wakes: wakes, saved: saved)
    }

    func testTheSameConnectedOrNot() {
        let on = menu(live: true), off = menu(live: false)
        XCTAssertEqual(on.dropLast(), off.dropLast())
        XCTAssertEqual(on.last, [.disconnect])
        XCTAssertEqual(off.last, [.delete])
        XCTAssertEqual(on.first, [.desktop, .windows, .terminals, .chat, .browse, .forwards])
    }

    func testWakingIsWherePowerIs() {
        XCTAssertEqual(menu(live: true, power: true)[0].firstIndex(of: .power), menu(live: false, wakes: true)[0].firstIndex(of: .wake))
        XCTAssertFalse(menu(live: true, power: true, wakes: true)[0].contains(.wake))
    }

    func testReconnectingComesFirst() {
        XCTAssertEqual(menu(live: false, failed: true).first, [.reconnect])
        XCTAssertEqual(Array(menu(live: false, failed: true).dropFirst()), menu(live: false))
    }

    func testOneFoundButNeverConnectedHasNothingToDelete() {
        XCTAssertEqual(menu(live: false, saved: false).last, [.edit, .group])
        XCTAssertEqual(menu(live: false, gui: false)[0].first, .terminals)
    }

    /// Below ⋯ when it fits, the other side only when it doesn't.
    func testCardMenuSide() {
        func below(_ y: CGFloat) -> Bool { CardMenuSide.below(dots: y, height: 270, top: 60, bottom: 818) }
        XCTAssertTrue(below(270))
        XCTAssertTrue(below(460)) // in the lower half, where the system's menu goes up
        XCTAssertFalse(below(650))
        // A phone held sideways: on neither side, so where there is more room.
        XCTAssertTrue(CardMenuSide.below(dots: 150, height: 270, top: 0, bottom: 380))
        XCTAssertFalse(CardMenuSide.below(dots: 250, height: 270, top: 0, bottom: 380))
    }
}
