@testable import AnyRemote
import XCTest

/// The same cases as the Android app's DisplayModeTest.kt.
final class DisplayModeTests: XCTestCase {
    func testWhatWas90DegreesIsNowADirection() {
        var own = ComputerPrefs()
        own.mode = "rotate"
        XCTAssertEqual(PortraitMode.desktop(own), .fitWidth)
        XCTAssertTrue(PortraitMode.turned(own, desktop: true))
        own.turned = false
        XCTAssertFalse(PortraitMode.turned(own, desktop: true))
        own.mode = "columns"
        XCTAssertEqual(PortraitMode.desktop(own), .fitWidth)
    }

    func testARatioFromBeforeIsTheComputersOwnShape() throws {
        // Up to 0.2.11 there were sizes to pick; their settings still open.
        let own = try JSONDecoder().decode(ComputerPrefs.self, from: Data(#"{"mode":"fitWidth","screen":"1440x900","windowScreen":"1280x720","turned":true}"#.utf8))
        XCTAssertEqual(PortraitMode.desktop(own), .fitWidth)
        XCTAssertEqual(PortraitMode.fitWidth.title, "跟随电脑")
        XCTAssertEqual(own.turned, true)
    }

    func testTurnedOnlyWhereItIsUpright() {
        let upright = CGSize(width: 393, height: 700), wide = CGSize(width: 800, height: 340)
        XCTAssertTrue(StreamSession.turns(true, in: upright))
        XCTAssertFalse(StreamSession.turns(true, in: wide))
        XCTAssertFalse(StreamSession.turns(false, in: upright))
    }

    func testAWayThatIsGoneFollowsThePhone() {
        var own = ComputerPrefs()
        own.mode = "handheld"
        own.windowMode = "handheld"
        XCTAssertEqual(PortraitMode.desktop(own), .reflow)
        XCTAssertEqual(PortraitMode.window(own), .standard())
    }

    func testASizeOfOnesOwn() {
        var own = ComputerPrefs()
        XCTAssertEqual(ScreenSize.of(own), ScreenSize(width: 1440, height: 900))
        own.size = "1501x1000"
        XCTAssertEqual(ScreenSize.of(own), ScreenSize(width: 1500, height: 1000)) // even, as the computer makes them
        XCTAssertEqual(ScreenSize("560", "1920")?.saved, "560x1920")
        for (w, h) in [("559", "900"), ("1440", "1921"), ("", "900"), ("1e3", "900")] { XCTAssertNil(ScreenSize(w, h)) }
        own.size = "9x9"
        XCTAssertEqual(ScreenSize.of(own), .standard)
    }
}
