@testable import AnyRemote
import XCTest

/// The same cases as the Android app's DisplayRatioTest.kt.
final class DisplayRatioTests: XCTestCase {
    func testEachIsOfItsShapeAndCanBeMade() {
        for r in DisplayRatio.all {
            let (w, h) = DisplayRatio.parse(r.size)!
            let p = r.title.split(separator: ":").map { Double($0)! }
            XCTAssertEqual(Double(w) / Double(h), p[0] / p[1], accuracy: 0.01, r.title)
            XCTAssertEqual(DisplayRatio.typed(String(w), String(h)), r.size)
        }
    }

    func testNames() {
        XCTAssertEqual(DisplayRatio.name(nil), "原来的")
        XCTAssertEqual(DisplayRatio.name("1280x720"), "16:9")
        XCTAssertEqual(DisplayRatio.name("1440x900"), "1440×900")
        XCTAssertTrue(DisplayRatio.isCustom("1440x900"))
        XCTAssertFalse(DisplayRatio.isCustom("1280x720"))
        XCTAssertFalse(DisplayRatio.isCustom(nil))
    }

    func testTyped() {
        XCTAssertEqual(DisplayRatio.typed("1501", "1001"), "1500x1000")
        XCTAssertNil(DisplayRatio.typed("300", "900"))
        XCTAssertNil(DisplayRatio.typed("", "900"))
    }

    func testAWindowKeepsTheShapeOnASmallerScreen() {
        let (w, h) = DisplayRatio.window("720x1280", on: CGSize(width: 1440, height: 900))!
        XCTAssertEqual(h, 800)
        XCTAssertEqual(w / h, 9.0 / 16, accuracy: 0.01)
        let (a, b) = DisplayRatio.window("1280x720", on: CGSize(width: 1920, height: 1080))!
        XCTAssertEqual([a, b], [1280, 720])
    }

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

    func testTurnedOnlyWhereItIsUpright() {
        let upright = CGSize(width: 393, height: 700), wide = CGSize(width: 800, height: 340)
        XCTAssertTrue(StreamSession.turns(true, .reflow, in: upright))
        XCTAssertFalse(StreamSession.turns(true, .reflow, in: wide))
        XCTAssertFalse(StreamSession.turns(true, .handheld, in: upright))
        XCTAssertFalse(StreamSession.turns(false, .reflow, in: upright))
    }
}
