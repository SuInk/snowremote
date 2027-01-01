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

    func testFitWidthContainsEntireMonitorInRealLandscapeViewport() {
        let landscapePhone = CGSize(width: 852, height: 339)
        let scale = PortraitMode.fitWidth.scale(w: 1920, h: 1080, in: landscapePhone, pad: false)
        XCTAssertEqual(scale, 339.0 / 1080.0, accuracy: 0.0001)

        let portraitPhone = CGSize(width: 393, height: 700)
        let portraitScale = PortraitMode.fitWidth.scale(w: 1920, h: 1080, in: portraitPhone, pad: false)
        XCTAssertEqual(portraitScale, 393.0 / 1920.0, accuracy: 0.0001)
    }

    func testRetinaMacWindowMatchesPortraitPhonePixels() throws {
        var prefs = ComputerPrefs()
        XCTAssertEqual(ScreenRoom.of(prefs, macWindowScale: 0), .large)
        XCTAssertEqual(ScreenRoom.of(prefs, macWindowScale: 2), .large)
        let room = ScreenRoom.of(prefs, macWindowScale: 3)
        XCTAssertEqual(room, .wide)
        for width in [360, 393, 430] {
            let area = CGSize(width: width, height: 760)
            let (w, h) = room.windowReflow(for: area, macWindowScale: 3)
            let pixels = CGSize(width: w * 2, height: h * 2)
            XCTAssertEqual(Int(pixels.width), StreamSession.widthCap(pixels: area.width * 3))
            XCTAssertNotNil(PixelFit.rect(picture: pixels, in: CGRect(origin: .zero, size: area), scale: 3))
        }
        prefs.room = "large"
        XCTAssertEqual(ScreenRoom.of(prefs, macWindowScale: 3), .large)
        XCTAssertEqual(ScreenRoom.large.windowReflow(for: CGSize(width: 393, height: 760), macWindowScale: 3).0, 420)
        XCTAssertEqual(room.windowReflow(for: CGSize(width: 240, height: 400), macWindowScale: 3).0, 600)
    }

    func testScreenRoomShapesSingleWindowReflowAndWideFill() {
        let portrait = CGSize(width: 393, height: 760)
        let largeP = ScreenRoom.large.windowReflow(for: portrait)
        let mediumP = ScreenRoom.medium.windowReflow(for: portrait)
        let wideP = ScreenRoom.wide.windowReflow(for: portrait)
        XCTAssertEqual(largeP.0, 420)
        XCTAssertEqual(mediumP.0, 500)
        XCTAssertEqual(wideP.0, 600)
        XCTAssertLessThan(largeP.1, mediumP.1)
        XCTAssertLessThan(mediumP.1, wideP.1)

        let landscape = CGSize(width: 852, height: 393)
        let largeL = ScreenRoom.large.windowReflow(for: landscape)
        let mediumL = ScreenRoom.medium.windowReflow(for: landscape)
        let wideL = ScreenRoom.wide.windowReflow(for: landscape)
        XCTAssertEqual(largeL.1, 520)
        XCTAssertEqual(mediumL.1, 600)
        XCTAssertEqual(wideL.1, 720)
        XCTAssertLessThan(largeL.0, mediumL.0)
        XCTAssertLessThan(mediumL.0, wideL.0)

        let largeFill = WideFill.height(width: 800, screen: portrait, room: .large)
        let mediumFill = WideFill.height(width: 800, screen: portrait, room: .medium)
        let wideFill = WideFill.height(width: 800, screen: portrait, room: .wide)
        XCTAssertLessThan(largeFill, mediumFill)
        XCTAssertLessThan(mediumFill, wideFill)
    }
}
