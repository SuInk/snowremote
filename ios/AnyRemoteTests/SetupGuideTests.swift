import XCTest
@testable import AnyRemote

/// The same cases as the Android app's SetupGuideTest.kt.
final class SetupGuideTests: XCTestCase {
    func testChineseAnywhereInTheLanguagesIsChinese() {
        XCTAssertFalse(Say.inEnglish(["zh-Hans-CN"]))
        XCTAssertFalse(Say.inEnglish(["en-SG", "zh-Hans"]))
        XCTAssertFalse(Say.inEnglish([]))
        XCTAssertTrue(Say.inEnglish(["en-US"]))
        XCTAssertTrue(Say.inEnglish(["fr-FR", "en-US"]))
    }

    func testWayFollowsTheSignIn() {
        XCTAssertEqual(SetupSteps.way(signedIn: false, tailscale: false), .wifi)
        XCTAssertEqual(SetupSteps.way(signedIn: true, tailscale: false), .account)
        XCTAssertEqual(SetupSteps.way(signedIn: true, tailscale: true), .account)
        XCTAssertEqual(SetupSteps.way(signedIn: false, tailscale: true), .tailscale)
    }

    func testSecondStep() {
        XCTAssertEqual(SetupSteps(way: .wifi).second(false), "电脑和手机连同一个 Wi-Fi")
        XCTAssertEqual(SetupSteps(way: .wifi).second(true), "Put both on the same Wi-Fi")
        for way in [SetupSteps.Way.account, .tailscale] {
            // Signed in or not, the same Wi-Fi does it too.
            XCTAssertTrue(SetupSteps(way: way).second(false).contains("同一个 Wi-Fi"))
            XCTAssertTrue(SetupSteps(way: way).second(true).contains("same Wi-Fi"))
        }
    }

    /// Whoever used a computer before there was the hint isn't taught it; whoever is new is, once.
    func testGestureHintOnlyForTheNew() {
        let d = UserDefaults.standard, was = d.object(forKey: GestureHint.key)
        defer { d.set(was, forKey: GestureHint.key) }
        d.removeObject(forKey: GestureHint.key)
        GestureHint.skipIfUsed(false)
        XCTAssertFalse(d.bool(forKey: GestureHint.key))
        GestureHint.skipIfUsed(true)
        XCTAssertTrue(d.bool(forKey: GestureHint.key))
    }
}
