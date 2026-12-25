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
        XCTAssertTrue(StreamSession.turns(true, .reflow, in: upright))
        XCTAssertFalse(StreamSession.turns(true, .reflow, in: wide))
        XCTAssertFalse(StreamSession.turns(true, .handheld, in: upright))
        XCTAssertFalse(StreamSession.turns(false, .reflow, in: upright))
    }
}
