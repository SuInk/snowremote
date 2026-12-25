@testable import AnyRemote
import XCTest

/// The same cases as the Android app's ComputerEditTest.kt.
final class ComputerEditTests: XCTestCase {
    private let was = ComputerEditView.Edit()

    func testOnlyWhatChangedIsKept() {
        var own = ComputerPrefs()
        own.quality = StreamQuality.hd.rawValue
        XCTAssertEqual(was.applied(to: own, from: was), own)
        var e = was
        e.sound = false
        var want = own
        want.sound = false
        XCTAssertEqual(e.applied(to: own, from: was), want)
    }

    func testTheModeIsForDesktopAndWindows() {
        var e = was
        e.mode = .fitWidth
        e.size = "1440x900"
        var want = ComputerPrefs()
        want.mode = PortraitMode.fitWidth.rawValue
        want.windowMode = PortraitMode.fitWidth.rawValue
        want.screen = "1440x900"
        want.windowScreen = "1440x900"
        let picked = e.applied(to: ComputerPrefs(), from: was)
        XCTAssertEqual(picked, want)
        // Phone-shaped again: no resolution of its own.
        var back = e
        back.mode = .reflow
        XCTAssertNil(back.applied(to: picked, from: e).screen)
        XCTAssertNil(back.applied(to: picked, from: e).windowScreen)
    }
}
