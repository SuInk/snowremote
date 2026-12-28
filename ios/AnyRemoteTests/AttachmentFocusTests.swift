import XCTest
@testable import AnyRemote

final class AttachmentFocusTests: XCTestCase {
    func testProgressUpdatesAreLimitedButCompletionIsImmediate() {
        var upload = Upload(name: "photo.jpg")
        let start = ContinuousClock.now
        XCTAssertTrue(upload.recordProgress(sent: 1, total: 4, now: start))
        XCTAssertFalse(upload.recordProgress(sent: 2, total: 4, now: start + .milliseconds(10)))
        XCTAssertTrue(upload.recordProgress(sent: 3, total: 4, now: start + .milliseconds(100)))
        XCTAssertTrue(upload.recordProgress(sent: 4, total: 4, now: start + .milliseconds(101)))
        XCTAssertEqual(upload.fraction, 1)
    }

    func testASelectionRequestsTypingOnlyAfterDismissal() {
        var focus = AttachmentFocus(window: 7)
        focus.selected()
        XCTAssertNil(focus.ready)
        focus.dismissed()
        XCTAssertEqual(focus.ready, 7)
    }

    func testSlowPhotoAndCancellation() {
        var focus = AttachmentFocus(window: 7)
        focus.dismissed()
        XCTAssertNil(focus.ready)
        focus.selected()
        XCTAssertEqual(focus.ready, 7)

        var existing = AttachmentFocus(window: 8, resume: true)
        existing.dismissed()
        XCTAssertEqual(existing.ready, 8)
    }

    func testLateSelectionCannotRestoreAClearedTarget() {
        var focus = AttachmentFocus()
        focus.dismissed()
        focus.selected()
        XCTAssertNil(focus.ready)
    }

    @MainActor func testTypingAfterPickerDoesNotInterruptComposition() async throws {
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 320, height: 480))
        let field = KeyCatcher(frame: CGRect(x: 0, y: 0, width: 200, height: 40))
        window.addSubview(field)
        window.makeKeyAndVisible()
        defer { window.isHidden = true }
        var sent: [String] = []
        field.onText = { sent.append($0) }
        XCTAssertTrue(field.becomeFirstResponder())
        field.setTyping(false)
        XCTAssertFalse(field.isFirstResponder)
        XCTAssertFalse(field.canBecomeFirstResponder)
        field.setTyping(true)
        await nextMainTurn()
        XCTAssertTrue(field.isFirstResponder)
        field.insertText("a")
        field.setMarkedText("nihao", selectedRange: NSRange(location: 5, length: 0))
        field.setTyping(true)
        await nextMainTurn()
        XCTAssertNotNil(field.markedTextRange)
        XCTAssertEqual(sent, ["a"])
        field.insertText("你好")
        XCTAssertEqual(sent, ["a", "你好"])
        field.setTyping(false)
    }

    @MainActor func testStaleKeyboardHideDoesNotCancelPendingRefocus() async throws {
        let field = KeyCatcher(frame: CGRect(x: 0, y: 0, width: 200, height: 40))
        var resigned = 0
        field.onResign = { resigned += 1 }
        field.setTyping(true)
        // Simulate a late keyboardDidHide from a dismissing system picker before field becomes first responder.
        NotificationCenter.default.post(name: UIResponder.keyboardDidHideNotification, object: nil)
        XCTAssertTrue(field.allowsFocus)
        XCTAssertEqual(resigned, 0)
        field.setTyping(false)
    }

    @MainActor func testLazyMenuButtonBuildsMenuOnDemand() throws {
        let button = LazyMenuUIButton(type: .custom)
        var calls = 0
        button.menuBuilder = {
            calls += 1
            return UIMenu(title: "", children: [UIAction(title: "Item \(calls)") { _ in }])
        }
        XCTAssertEqual(calls, 0)
        let interaction = UIContextMenuInteraction(delegate: button)
        let config = button.contextMenuInteraction(interaction, configurationForMenuAtLocation: .zero)
        XCTAssertNotNil(config)
        XCTAssertEqual(calls, 0)
    }

    @MainActor private func nextMainTurn() async {
        await withCheckedContinuation { continuation in
            DispatchQueue.main.async { continuation.resume() }
        }
    }
}
