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

    func testTheModeIsForDesktopAndWindows() {
        var e = was
        e.mode = .fitWidth
        var want = ComputerPrefs()
        want.mode = PortraitMode.fitWidth.rawValue
        want.windowMode = PortraitMode.fitWidth.rawValue
        XCTAssertEqual(e.applied(to: ComputerPrefs(), from: was), want)
    }
}
