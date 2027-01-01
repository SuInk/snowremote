import XCTest
@testable import AnyRemote

final class AnnouncementTests: XCTestCase {
    func testNewestNotClosedNorOver() throws {
        let raw = #"[{"id":"a","title":"A","body":"","notify":true,"created_at":3,"expires_at":100},{"id":"b","title":"B","body":"x","link":"https://example.com","notify":false,"created_at":2},{"id":"c","title":"C","body":"","notify":false,"created_at":1}]"#
        let list = try JSONDecoder().decode([Announcement].self, from: Data(raw.utf8))
        let shown = { (closed: [String], at: TimeInterval) in
            Announcement.shown(list, closed: Set(closed), now: Date(timeIntervalSince1970: at))?.id
        }
        XCTAssertEqual(shown([], 99), "a")
        XCTAssertEqual(shown([], 100), "b")
        XCTAssertEqual(shown(["a", "b"], 50), "c")
        XCTAssertNil(shown(["b", "c"], 100))
        XCTAssertNil(list[1].blocks)
    }

    func testPrivateReplyIsReadableWithoutMarkdown() throws {
        let raw = #"{"id":"reply-1","is_reply":true,"title":"反馈回复","body":"已修复","created_at":77}"#
        let reply = try JSONDecoder().decode(Announcement.self, from: Data(raw.utf8))
        XCTAssertEqual(reply.isReply, true)
        XCTAssertEqual(reply.createdAt, 77)
        XCTAssertNil(reply.blocks)
        XCTAssertNil(Announcement.shown([reply], closed: [reply.id], now: Date()))
    }

    func testAlertCategories() throws {
        let raw = #"[{"id":"reply","title":"","body":"","is_reply":true},{"id":"news","title":"","body":""}]"#
        let list = try JSONDecoder().decode([Announcement].self, from: Data(raw.utf8))
        XCTAssertEqual(Announcement.shown(list, closed: [], now: Date(), replies: false)?.id, "news")
        XCTAssertEqual(Announcement.shown(list, closed: [], now: Date(), announcements: false)?.id, "reply")
        XCTAssertNil(Announcement.shown(list, closed: [], now: Date(), announcements: false, replies: false))
    }

    func testBlocks() throws {
        let raw = #"{"id":"a","title":"A","body":"看 说明","md":"x","blocks":[{"kind":"text","indent":1,"marker":"•","runs":[{"text":"看","bold":true},{"text":" "},{"text":"说明","url":"https://example.com"},{"text":"坏","url":"javascript:x"}]},{"kind":"image","url":"https://example.com/a.png"},{"kind":"later"}]}"#
        let blocks = try XCTUnwrap(JSONDecoder().decode(Announcement.self, from: Data(raw.utf8)).blocks)
        XCTAssertEqual(blocks.map(\.kind), ["text", "image", "later"])
        let text = blocks[0].styled
        XCTAssertEqual(String(text.characters), "看 说明坏")
        XCTAssertEqual(text.runs.compactMap(\.link?.absoluteString), ["https://example.com"])
        XCTAssertEqual(text.runs.first?.inlinePresentationIntent, .stronglyEmphasized)
    }
}
