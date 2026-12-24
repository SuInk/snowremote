import XCTest
@testable import AnyRemote

final class CaretSlideTests: XCTestCase {
    /// The keys for a slide from the origin through these points.
    private func keys(_ points: [CGPoint]) -> [String] {
        var slide = CaretSlide(at: .zero)
        return points.flatMap { slide.move(to: $0) }
    }

    func testASlowSlideAndAQuickOneGoAsFar() {
        let slow = keys((1...90).map { CGPoint(x: Double($0), y: 0) })
        XCTAssertEqual(slow, Array(repeating: "right", count: 10))
        XCTAssertEqual(keys([CGPoint(x: 90, y: 0)]), slow)
        XCTAssertEqual(keys([CGPoint(x: -45, y: 0)]), Array(repeating: "left", count: 5))
    }

    func testBackWhereItStarted() {
        let all = keys([CGPoint(x: 50, y: 0), CGPoint(x: 0, y: 0)])
        XCTAssertEqual(all.filter { $0 == "right" }.count, all.filter { $0 == "left" }.count)
    }

    func testUpAndDownByLines() {
        XCTAssertEqual(keys([CGPoint(x: 0, y: -50)]), ["up", "up"])
        XCTAssertEqual(keys((1...50).map { CGPoint(x: 0, y: Double($0)) }), ["down", "down"])
    }

    func testASlantingSlideStaysOnItsLine() {
        let slant = keys((1...200).map { CGPoint(x: Double($0), y: Double($0) * 0.3) })
        XCTAssertEqual(Set(slant), ["right"])
        let down = keys((1...200).map { CGPoint(x: Double($0) * 0.2, y: Double($0)) })
        XCTAssertEqual(Set(down), ["down"])
    }

    func testAShakingFingerMovesNothing() {
        XCTAssertEqual(keys([CGPoint(x: 4, y: 3), CGPoint(x: -4, y: -3), CGPoint(x: 5, y: 8)]), [])
    }

    /// The keyboard's slide on the empty field goes to the computer as keys, until the finger lifts.
    @MainActor func testTheTypingFieldSendsItOn() {
        let field = KeyCatcher()
        var got: [String] = []
        field.onKey = { got.append($0) }
        field.updateFloatingCursor(at: CGPoint(x: 90, y: 0)) // none begun
        XCTAssertEqual(got, [])
        field.beginFloatingCursor(at: CGPoint(x: 100, y: 10))
        field.updateFloatingCursor(at: CGPoint(x: 81, y: 10))
        XCTAssertEqual(got, ["left", "left"])
        field.endFloatingCursor()
        field.updateFloatingCursor(at: CGPoint(x: 0, y: 10))
        XCTAssertEqual(got, ["left", "left"])
    }

    /// In a pinyin word still being chosen, the slide is the word's own.
    @MainActor func testNotWhileChoosingAWord() {
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 300, height: 300))
        let field = KeyCatcher(frame: CGRect(x: 0, y: 0, width: 200, height: 40))
        window.addSubview(field)
        window.makeKeyAndVisible()
        field.becomeFirstResponder()
        var got: [String] = []
        field.onKey = { got.append($0) }
        field.setMarkedText("nihao", selectedRange: NSRange(location: 5, length: 0))
        XCTAssertNotNil(field.markedTextRange)
        field.beginFloatingCursor(at: CGPoint(x: 100, y: 10))
        field.updateFloatingCursor(at: CGPoint(x: 10, y: 10))
        field.endFloatingCursor()
        XCTAssertEqual(got, [])
        XCTAssertEqual(field.text, "nihao")
        field.resignFirstResponder()
    }
}
