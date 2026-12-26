import XCTest
@testable import AnyRemote

final class LiveWordsTests: XCTestCase {
    private func words(_ said: [(String, Bool)]) -> String {
        var w = LiveWords()
        for (s, pause) in said { w.hear(s, pause: pause) }
        return w.text
    }

    func testGrowsAndCorrects() {
        XCTAssertEqual(words([("把", false), ("把结账", false), ("把结账页改好", false)]), "把结账页改好")
        XCTAssertEqual(words([("再加一个微信", false), ("在加一个微信支付", false)]), "在加一个微信支付") // its first word corrected
        XCTAssertEqual(words([("再加一个微信支付", false), ("", false)]), "再加一个微信支付")
    }

    func testKeepsWhatWasSaidBeforeAPause() {
        XCTAssertEqual(words([("把结账页改好，", true), ("手机", false), ("手机上也要好看", false)]), "把结账页改好，手机上也要好看")
        XCTAssertEqual(words([("把结账页改好手机上也要", false), ("好看", false)]), "把结账页改好手机上也要好看") // began again unannounced
        XCTAssertEqual(words([("run the tests", true), ("then push", false)]), "run the tests then push")
    }

    func testGoesOnAfterAPauseWithoutRepeating() {
        XCTAssertEqual(words([("把结账页改好", true), ("把结账页改好，手机上也要好看", false)]), "把结账页改好，手机上也要好看")
    }

    func testListensForChineseWhereItIsSpoken() {
        XCTAssertEqual(VoiceInput.spoken(["en-SG", "zh-Hans-SG"]), ["zh-Hans-SG", "en-SG"])
        XCTAssertEqual(VoiceInput.spoken(["en-US", "ja-JP"]), ["en-US", "ja-JP"])
        XCTAssertEqual(VoiceInput.toTry("", phone: ["en-SG", "zh-Hans-SG"]).first, "zh-Hans-SG")
        XCTAssertEqual(VoiceInput.toTry("en-US", phone: ["zh-Hans-SG"]), ["en-US", "zh-Hans-SG"])
        XCTAssertEqual(VoiceInput.toTry("yue-CN", phone: ["en-SG"]), ["yue-CN", "zh-HK", "en-SG"])
    }

    func testAnotherRecognitionFollows() {
        var w = LiveWords()
        w.hear("先跑测试")
        w.settle()
        XCTAssertEqual(w.text, "先跑测试")
        w.hear("先跑一遍构建")
        XCTAssertEqual(w.text, "先跑测试先跑一遍构建")
    }
}
