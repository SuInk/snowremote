import XCTest
@testable import AnyRemote

/// The languages' cases are the same as the Android app's SayTest.kt.
final class GestureHintTests: XCTestCase {
    func testChineseAnywhereInTheLanguagesIsChinese() {
        XCTAssertFalse(Say.inEnglish(["zh-Hans-CN"]))
        XCTAssertFalse(Say.inEnglish(["en-SG", "zh-Hans"]))
        XCTAssertFalse(Say.inEnglish([]))
        XCTAssertTrue(Say.inEnglish(["en-US"]))
        XCTAssertTrue(Say.inEnglish(["fr-FR", "en-US"]))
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
