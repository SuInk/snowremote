import XCTest
@testable import AnyRemote

final class ComputerMenuTests: XCTestCase {
    private func menu(live: Bool, failed: Bool = false, gui: Bool = true, power: Bool = false, wakes: Bool = false, saved: Bool = true) -> [[ComputerMenuItem]] {
        ComputerMenuItem.sections(live: live, failed: failed, gui: gui, power: power, wakes: wakes, saved: saved)
    }

    func testTheSameConnectedOrNot() {
        let on = menu(live: true), off = menu(live: false)
        XCTAssertEqual(on.dropLast(), off.dropLast())
        XCTAssertEqual(on.last, [.disconnect])
        XCTAssertEqual(off.last, [.delete])
        XCTAssertEqual(on.first, [.desktop, .windows, .terminals, .send, .chat, .browse, .forwards])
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
