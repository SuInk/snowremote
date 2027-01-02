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
        e.clipboard = false
        want.clipboard = false
        XCTAssertEqual(e.applied(to: own, from: was), want)
    }

    func testFollowClearsOverridesAndResetClearsAll() {
        var custom = was
        custom.controlMode = .joystick
        custom.joystickAction = .wasd
        custom.quality = .hd
        custom.sound = false
        XCTAssertEqual(custom.overrideCount, 4)
        let saved = custom.applied(to: ComputerPrefs(), from: was)
        var expected = ComputerPrefs()
        expected.controlMode = ControlMode.joystick.rawValue
        expected.joystickAction = JoystickAction.wasd.rawValue
        expected.quality = StreamQuality.hd.rawValue
        expected.sound = false
        XCTAssertEqual(saved, expected)
        var cleared = custom
        cleared.clearOverrides()
        XCTAssertEqual(cleared.overrideCount, 0)
        XCTAssertEqual(cleared.applied(to: saved, from: custom), ComputerPrefs())
    }

    func testTheModeIsForDesktopAndWindows() {
        var e = was
        e.mode = .fitWidth
        var want = ComputerPrefs()
        want.mode = PortraitMode.fitWidth.rawValue
        want.windowMode = PortraitMode.fitWidth.rawValue
        XCTAssertEqual(e.applied(to: ComputerPrefs(), from: was), want)
    }
}
