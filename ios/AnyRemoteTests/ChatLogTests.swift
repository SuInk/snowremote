import XCTest
@testable import AnyRemote

// The same cases as the Android app's ChatLogTest.kt.
final class ChatLogTests: XCTestCase {
    private func text(_ host: String, _ s: String) -> ChatItem { ChatItem(hostID: host, kind: .text, text: s) }

    func testNotificationPreferencesAreIndependent() throws {
        let name = "Notifications-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        let keys = [ChatNotifications.connectKey, ChatNotifications.messageKey, ChatNotifications.fileKey]
        XCTAssertEqual(keys.map { ChatNotifications.enabled($0, defaults: defaults) }, [false, true, true])
        for mask in 0..<8 {
            let choices = keys.indices.map { mask & (1 << $0) != 0 }
            for (key, value) in zip(keys, choices) { defaults.set(value, forKey: key) }
            XCTAssertEqual(keys.map { ChatNotifications.enabled($0, defaults: defaults) }, choices)
        }
    }

    func testTextJustSentDoesNotComeBackAsAnArrival() {
        var log = ChatLog()
        log.sent("a", "hi")
        _ = log.add(text("a", "hi"))
        XCTAssertFalse(log.arrived("a", "hi"))
        XCTAssertTrue(log.arrived("a", "other"))
        XCTAssertEqual(log.of("a").map(\.text), ["hi", "other"])
        XCTAssertFalse(log.arrived("a", "other")) // asked again: the same
        XCTAssertTrue(log.arrived("a", "hi")) // copied anew on the computer
    }

    func testEachComputerHasItsOwnConversation() {
        var log = ChatLog()
        XCTAssertTrue(log.arrived("a", "x"))
        XCTAssertTrue(log.arrived("b", "x"))
        XCTAssertEqual(log.of("a").count, 1)
        XCTAssertEqual(log.of("b").count, 1)
        XCTAssertFalse(log.arrived("a", " \n"))
    }

    func testTheOldestGoAndUpdatesFindTheirItem() {
        var log = ChatLog()
        var last = 0
        for i in 0..<(ChatLog.max + 5) { last = log.add(text("a", "\(i)")) }
        XCTAssertEqual(log.items.count, ChatLog.max)
        XCTAssertEqual(log.items.first?.text, "5")
        log.update(last) { $0.status = .done }
        XCTAssertEqual(log.items.filter { $0.status == .done }.count, 1)
    }

    func testDeletingAndClearing() {
        var log = ChatLog()
        XCTAssertTrue(log.arrived("a", "x"))
        let id = log.add(text("a", "mine"))
        XCTAssertTrue(log.arrived("b", "y"))
        log.remove(id)
        XCTAssertEqual(log.of("a").map(\.text), ["x"])
        log.clear("a")
        XCTAssertTrue(log.of("a").isEmpty)
        XCTAssertEqual(log.of("b").count, 1)
        XCTAssertFalse(log.arrived("a", "x")) // still on the clipboard: stays deleted
    }

    func testPaths() {
        XCTAssertEqual(shortHomePath("/Users/me/Downloads/SnowRemote/a.png"), "~/Downloads/SnowRemote/a.png")
        XCTAssertEqual(shortHomePath("/tmp/a"), "/tmp/a")
    }

    func testAFileThatArrivesIsKeptBesideTheOneOfItsName() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: dir) }
        let from = dir.appendingPathComponent("from"), to = dir.appendingPathComponent("to")
        try FileManager.default.createDirectory(at: from, withIntermediateDirectories: true)
        var names: [String] = []
        for s in ["1", "2"] {
            let f = from.appendingPathComponent("照片.jpg")
            try Data(s.utf8).write(to: f)
            names.append(try ChatModel.keep(f, in: to).lastPathComponent)
        }
        XCTAssertEqual(names, ["照片.jpg", "照片 (2).jpg"])
        XCTAssertEqual(try String(contentsOf: to.appendingPathComponent("照片.jpg"), encoding: .utf8), "1")
        XCTAssertFalse(ChatItem(hostID: "a", kind: .got).mine)
        XCTAssertEqual(ChatModel.gotLine(from: "Mac", name: "a.txt", count: 1), "Mac 发来 a.txt")
        XCTAssertEqual(ChatModel.gotLine(from: "Mac", name: "a.txt", count: 3), "Mac 发来 3 个文件")
    }

    @MainActor func testClipboardSyncCanBeTurnedOff() throws {
        let d = try XCTUnwrap(UserDefaults(suiteName: "clipSyncTest"))
        defer { d.removePersistentDomain(forName: "clipSyncTest") }
        d.removePersistentDomain(forName: "clipSyncTest")
        XCTAssertTrue(AppModel.takesClip("a", sync: true, d))
        XCTAssertFalse(AppModel.takesClip("a", sync: true, d)) // the same again
        XCTAssertFalse(AppModel.takesClip("b", sync: false, d))
        XCTAssertFalse(AppModel.takesClip("b", sync: true, d)) // copied while it was off
        XCTAssertTrue(AppModel.takesClip("c", sync: true, d))
    }

    @MainActor func testClipboardDoesNotReplayAcrossHostsOrEchoOwnSend() throws {
        let suite = UUID().uuidString
        let d = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { d.removePersistentDomain(forName: suite) }
        XCTAssertTrue(AppModel.takesClip("first", sync: true, d, host: "A"))
        XCTAssertTrue(AppModel.takesClip("second", sync: true, d, host: "B"))
        XCTAssertFalse(AppModel.takesClip("first", sync: true, d, host: "A"))
        XCTAssertFalse(AppModel.takesClip("second", sync: true, d, host: "C"))
        AppModel.noteOwnClip("mine", host: "A", d)
        XCTAssertFalse(AppModel.takesClip("mine", sync: true, d, host: "A"))
        XCTAssertTrue(AppModel.takesClip("new", sync: true, d, host: "A"))
        XCTAssertTrue(AppModel.takesClip("first", sync: true, d, host: "A"))
    }

    @MainActor func testExplicitMessagesBypassClipboardSuppressionAndKeepIntentionalRepeats() {
        let chat = ChatModel()
        chat.connected("a")
        chat.suppressClipboardPull()
        XCTAssertTrue(chat.receivedMessage("hi", from: "a", foreground: true))
        XCTAssertTrue(chat.unread)
        chat.opened()
        chat.isOpen = true
        XCTAssertFalse(chat.receivedMessage("hi", from: "a", foreground: true))
        XCTAssertFalse(chat.unread)
        XCTAssertTrue(chat.receivedMessage("hi", from: "a", foreground: false))
        chat.arrived("hi", from: "a")
        XCTAssertFalse(chat.receivedMessage("  ", from: "a", foreground: false))
        XCTAssertEqual(chat.log.of("a").map(\.text), ["hi", "hi", "hi"])
    }

    @MainActor func testBackgroundClipboardPullDoesNotInjectIntoChat() {
        let chat = ChatModel()
        chat.suppressClipboardPull()
        chat.arrived("copied on mac", from: "a")
        XCTAssertTrue(chat.log.of("a").isEmpty)
        XCTAssertFalse(chat.unread)
    }
}
