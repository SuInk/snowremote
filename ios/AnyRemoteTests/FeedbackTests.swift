import XCTest
@testable import AnyRemote

final class FeedbackTests: XCTestCase {
    #if DEBUG
    func testAttachmentChecksRemainingBudgetAndUsesOnlyFileName() throws {
        let url = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString + ".txt")
        defer { try? FileManager.default.removeItem(at: url) }
        let data = Data("test".utf8)
        try data.write(to: url)
        let file = try FeedbackView.readAttachment(url, remaining: data.count)
        XCTAssertEqual(file.name, url.lastPathComponent)
        XCTAssertEqual(file.data, data)
        XCTAssertThrowsError(try FeedbackView.readAttachment(url, remaining: data.count - 1)) {
            XCTAssertEqual(($0 as? CocoaError)?.code, .fileReadTooLarge)
        }
        try Data().write(to: url)
        XCTAssertThrowsError(try FeedbackView.readAttachment(url, remaining: 10))
    }
    #endif

    func testSignedOutItTakesAnEmail() {
        for (contact, ok) in [("", false), ("微信 abc", false), ("a@b", false), (" a@example.com ", true)] {
            XCTAssertEqual(FeedbackView.contactOK(contact, signedIn: false), ok, contact)
        }
        XCTAssertTrue(FeedbackView.contactOK("", signedIn: true))
    }

    func testReportGoesAfterTheWords() {
        XCTAssertEqual(FeedbackView.text("想要深色图标", report: ""), "想要深色图标")
        XCTAssertEqual(FeedbackView.text("连不上电脑。", report: "还没连上"), "连不上电脑。\n\n—— 诊断日志 ——\n还没连上")
    }

    func testDraftIsKeptUntilSent() throws {
        let name = "FeedbackTests-\(UUID().uuidString)"
        let d = try XCTUnwrap(UserDefaults(suiteName: name))
        defer { d.removePersistentDomain(forName: name) }
        XCTAssertNil(FeedbackDraft.load(from: d))
        let draft = FeedbackDraft(category: 0, message: "连不上电脑。", contact: "", report: "还没连上")
        FeedbackDraft.save(draft, to: d)
        XCTAssertEqual(FeedbackDraft.load(from: d), draft)
        FeedbackDraft.save(nil, to: d)
        XCTAssertNil(FeedbackDraft.load(from: d))
    }

    /// 反馈 is offered where nobody can tell what to do, and not where the panel says it.
    func testOfferedOnlyWhenPuzzling() {
        for (code, offered) in [("network", true), ("wrong_host", true), ("denied", false),
                                ("not_on_account", false), ("self", false), ("host_disconnected", false)] {
            let s = try! JSONDecoder().decode(ConnectionState.self, from: Data("""
                {"phase":"failed","host":{"host_id":"","hostname":""},"p2p":false,"error_code":"\(code)","error_message":"连不上：没有回应"}
                """.utf8))
            XCTAssertEqual(ConnectFailure(s, signedOut: false).offerFeedback, offered, code)
        }
    }
}
