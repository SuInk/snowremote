import Foundation
import ImageIO
import Mobilecore
import SwiftUI
import UIKit
import UserNotifications

// 会话: everything that goes between this phone and the connected computer, as a conversation: text
// typed here lands on the computer's clipboard; photos and files are saved in its 下载/SnowRemote;
// what the computer copies arrives here, ready to copy. The Mac app has the same (mac_chat.go), and
// the Android app (Chat.kt). Kept in memory only: what was copied is never saved.

struct ChatItem: Identifiable {
    /// text and file were sent from here; clip is the computer's clipboard and got a file it sent,
    /// arrived here.
    enum Kind { case text, clip, file, got }
    enum Status: Equatable { case sending, done, failed(String) }

    var id = 0
    var hostID: String
    var kind: Kind
    var at = Date()
    var text = ""
    var name = ""
    var size: Int64 = 0
    var sent: Int64 = 0
    /// Where the computer put a file.
    var savedAs = ""
    /// A file that arrived, on this phone.
    var local: URL?
    var picture: UIImage?
    var status = Status.sending

    var mine: Bool { kind != .clip && kind != .got }
}

/// protocol.FileOffer: a file the computer sends.
struct FileOffer: Decodable {
    var id: String
    var name: String
    var size: Int64
    var path: String
}

/// The conversations' rules, apart from the app and the core.
struct ChatLog {
    static let max = 200
    private(set) var items: [ChatItem] = []
    private var nextID = 1
    private var lastText: [String: String] = [:]

    func of(_ hostID: String) -> [ChatItem] { items.filter { $0.hostID == hostID } }

    /// Adds an item under an id of its own, which it answers; the oldest go past max.
    mutating func add(_ item: ChatItem) -> Int {
        var item = item
        item.id = nextID
        nextID += 1
        items.append(item)
        if items.count > Self.max { items.removeFirst(items.count - Self.max) }
        return item.id
    }

    mutating func update(_ id: Int, _ change: (inout ChatItem) -> Void) {
        if let i = items.firstIndex(where: { $0.id == id }) { change(&items[i]) }
    }

    /// Takes one away. What the clipboards held stays known, so that it doesn't arrive again.
    mutating func remove(_ id: Int) { items.removeAll { $0.id == id } }

    mutating func clear(_ hostID: String) { items.removeAll { $0.hostID == hostID } }

    /// The last text either side put on a clipboard, so that an echo isn't shown as an arrival.
    mutating func sent(_ hostID: String, _ text: String) { lastText[hostID] = text }

    /// Whether what the computer copied is anything new.
    func isNew(_ hostID: String, _ text: String) -> Bool {
        lastText[hostID] != text && !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    /// What the computer copied; answers whether it was anything new.
    mutating func arrived(_ hostID: String, _ text: String, at: Date = Date()) -> Bool {
        guard isNew(hostID, text) else { return false }
        sent(hostID, text)
        _ = add(ChatItem(hostID: hostID, kind: .clip, at: at, text: text, status: .done))
        return true
    }
}

@MainActor
final class ChatModel: ObservableObject {
    @Published private(set) var log = ChatLog()
    /// Something arrived while 会话 wasn't open.
    @Published private(set) var unread = false
    var isOpen = false
    private var hostID = ""
    /// Until then an arrival is the answer to being asked, copied before: no news.
    private var quietUntil = Date.distantPast
    /// While pulling the computer's clipboard in the background, don't inject it into 会话.
    private var suppressPullUntil = Date.distantPast
    /// Files go one after another.
    private var queue: Task<Void, Never>?
    /// The upload under way and its item.
    private var uploading: (id: String, item: Int)?
    /// Files on their way here and their items, by offer.
    private var taking: [String: Int] = [:]
    /// What arrived lately, for one notice.
    private var gotLately: (count: Int, last: Date) = (0, .distantPast)

    /// A computer connected.
    func connected(_ id: String) {
        guard !id.isEmpty else { return }
        if id != hostID { unread = false }
        hostID = id
        quietUntil = Date().addingTimeInterval(3)
    }

    /// 会话 came on screen, or the computer connected with it open.
    func opened() {
        unread = false
    }

    /// Background clipboard sync asked the computer for its clipboard; ignore that reply in 会话.
    func suppressClipboardPull() {
        suppressPullUntil = Date().addingTimeInterval(2.5)
    }

    /// An explicit send is not a clipboard refresh, even right after connecting or
    /// when the sender deliberately repeats the same text.
    func receivedMessage(_ text: String, from id: String, foreground: Bool) -> Bool {
        guard !id.isEmpty, !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return false }
        log.sent(id, text)
        _ = log.add(ChatItem(hostID: id, kind: .clip, text: text, status: .done))
        guard !isOpen || !foreground else { return false }
        unread = true
        return true
    }

    func arrived(_ text: String, from id: String) {
        guard Date() > suppressPullUntil else {
            log.sent(id, text)
            return
        }
        guard log.isNew(id, text) else { return }
        if log.arrived(id, text), !isOpen, Date() > quietUntil { unread = true }
    }

    /// Puts text on the computer's clipboard.
    func send(text: String, _ model: AppModel) {
        guard let core = model.core, !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        let host = model.connection.host.hostID
        log.sent(host, text)
        let item = log.add(ChatItem(hostID: host, kind: .text, text: text))
        do {
            try core.sendChatText(text)
            AppModel.noteOwnClip(text, host: host)
            log.update(item) { $0.status = .done }
        } catch {
            log.update(item) { $0.status = .failed(error.localizedDescription) }
        }
    }

    /// Sends photos and files to the computer's 下载/SnowRemote, one item each.
    func send(files: [URL], _ model: AppModel) {
        guard let core = model.core, model.connection.phase == .connected else {
            model.alert = "请先连接电脑，再发送文件"
            return
        }
        let host = model.connection.host.hostID
        for url in files {
            let name = url.lastPathComponent
            let item = log.add(ChatItem(hostID: host, kind: .file, name: name))
            let before = queue
            queue = Task { [weak self, weak model] in
                await before?.value
                let scoped = url.startAccessingSecurityScopedResource()
                defer {
                    if scoped { url.stopAccessingSecurityScopedResource() }
                    // Only the copies made for sending (PickedFile.copyOut), each in a folder of its own.
                    if url.path.contains("/outgoing/") { try? FileManager.default.removeItem(at: url.deletingLastPathComponent()) }
                }
                let picture = await Task.detached { Self.thumbnail(url) }.value
                guard let self else { return }
                self.log.update(item) { $0.picture = picture }
                // Another computer was picked while it waited: it isn't for that one.
                guard let model, model.connection.phase == .connected, model.connection.host.hostID == host else {
                    self.log.update(item) { $0.status = .failed("连接已断开") }
                    return
                }
                let id = UUID().uuidString
                self.uploading = (id, item)
                let result: Result<FileResult, Error> = await Task.detached {
                    do {
                        var err: NSError?
                        let json = core.sendFile(id, path: url.path, name: name, windowID: 0, paste: false, error: &err)
                        if let err { throw err }
                        return .success(try JSONDecoder().decode(FileResult.self, from: Data(json.utf8)))
                    } catch {
                        return .failure(error)
                    }
                }.value
                self.uploading = nil
                self.log.update(item) {
                    switch result {
                    case .success(let r):
                        $0.status = .done
                        $0.savedAs = r.path
                    case .failure(let e):
                        $0.status = .failed(e.localizedDescription)
                    }
                }
            }
        }
    }

    /// How far an upload is; answers whether it is one of 会话's.
    func progress(_ id: String, sent: Int64, total: Int64) -> Bool {
        guard let item = taking[id] ?? (uploading?.id == id ? uploading?.item : nil) else { return false }
        log.update(item) {
            $0.sent = sent
            $0.size = total
        }
        return true
    }

    /// The computer sends a file: it goes in the app's folder in 文件, and a notice says so.
    func offered(_ data: Data, _ model: AppModel) {
        guard let core = model.core, let o = try? JSONDecoder().decode(FileOffer.self, from: data) else { return }
        let host = model.connection.host.hostID, from = model.connection.host.hostname
        let item = log.add(ChatItem(hostID: host, kind: .got, name: o.name, size: o.size))
        taking[o.id] = item
        Task { [weak self, weak model] in
            let result: Result<(URL, UIImage?), Error> = await Task.detached {
                do {
                    let part = FileManager.default.temporaryDirectory.appendingPathComponent("incoming/\(UUID().uuidString)", isDirectory: true)
                    defer { try? FileManager.default.removeItem(at: part) }
                    var err: NSError?
                    let path = core.takeOffer(o.id, remotePath: o.path, name: o.name, localDir: part.path, error: &err)
                    if let err { throw err }
                    let kept = try Self.keep(URL(fileURLWithPath: path))
                    return .success((kept, Self.thumbnail(kept)))
                } catch {
                    return .failure(error)
                }
            }.value
            guard let self else { return }
            self.taking[o.id] = nil
            self.log.update(item) {
                switch result {
                case .success(let (url, picture)):
                    $0.status = .done
                    $0.local = url
                    $0.name = url.lastPathComponent
                    $0.picture = picture
                case .failure(let e):
                    $0.status = .failed(e.localizedDescription)
                }
            }
            let foreground = UIApplication.shared.applicationState == .active
            guard !self.isOpen || !foreground else { return }
            self.unread = true
            switch result {
            case .success(let (url, _)):
                if !foreground {
                    ChatNotifications.post(host: host, name: from, file: true)
                    return
                }
                self.gotLately = (Date().timeIntervalSince(self.gotLately.last) < 60 ? self.gotLately.count + 1 : 1, Date())
                model?.gotNotice = Self.gotLine(from: from, name: url.lastPathComponent, count: self.gotLately.count)
                UINotificationFeedbackGenerator().notificationOccurred(.success)
            case .failure:
                model?.gotNotice = "接收 \(from) 发来的 \(o.name) 失败"
            }
        }
    }

    nonisolated static func gotLine(from: String, name: String, count: Int) -> String {
        count > 1 ? "\(from) 发来 \(count) 个文件" : "\(from) 发来 \(name)"
    }

    /// Moves a file that arrived into the app's folder in 文件, beside any of that name there.
    nonisolated static func keep(_ file: URL, in folder: URL? = nil) throws -> URL {
        let dir = folder ?? FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0]
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let ext = file.pathExtension, base = file.deletingPathExtension().lastPathComponent
        var to = dir.appendingPathComponent(file.lastPathComponent)
        var n = 2
        while FileManager.default.fileExists(atPath: to.path) {
            to = dir.appendingPathComponent(ext.isEmpty ? "\(base) (\(n))" : "\(base) (\(n)).\(ext)")
            n += 1
        }
        try FileManager.default.moveItem(at: file, to: to)
        return to
    }

    /// 删除 and 清空: only what is listed here. Files stay on the computer.
    func delete(_ item: ChatItem) { log.remove(item.id) }
    func clear(_ hostID: String) { log.clear(hostID) }

    /// 拷贝: an arrived text onto this phone's clipboard.
    func copy(_ item: ChatItem) { UIPasteboard.general.string = item.text }

    /// A small copy of a picture, to show in its place; nil for other files.
    nonisolated private static func thumbnail(_ url: URL) -> UIImage? {
        guard let src = CGImageSourceCreateWithURL(url as CFURL, nil),
              let img = CGImageSourceCreateThumbnailAtIndex(src, 0, [
                  kCGImageSourceCreateThumbnailFromImageAlways: true,
                  kCGImageSourceCreateThumbnailWithTransform: true,
                  kCGImageSourceThumbnailMaxPixelSize: 1024,
              ] as CFDictionary) else { return nil }
        return UIImage(cgImage: img)
    }
}

/// Keep conversation contents, filenames and clipboard text out of notification history.
enum ChatNotifications {
    static let hostKey = "chatHost"
    static let connectKey = "notifyConnect"
    static let messageKey = "notifyMessage"
    static let fileKey = "notifyFile"
    static let connectionID = "device-connected"

    static func enabled(_ key: String, defaults: UserDefaults = .standard) -> Bool {
        defaults.object(forKey: key) as? Bool ?? (key != connectKey)
    }

    static func connected() {
        guard enabled(connectKey) else { return }
        let content = UNMutableNotificationContent()
        content.title = "SnowRemote"
        content.body = say("已连接到电脑", "Connected to computer")
        content.sound = .default
        let request = UNNotificationRequest(identifier: connectionID, content: content, trigger: nil)
        UNUserNotificationCenter.current().add(request, withCompletionHandler: nil)
    }

    static func requestAccess() async {
        let center = UNUserNotificationCenter.current()
        guard await center.notificationSettings().authorizationStatus == .notDetermined else { return }
        _ = try? await center.requestAuthorization(options: [.alert, .sound])
    }

    static func post(host: String, name: String, file: Bool) {
        guard !host.isEmpty, enabled(file ? fileKey : messageKey) else { return }
        let content = UNMutableNotificationContent()
        content.title = name.isEmpty ? "SnowRemote" : name
        content.body = file ? "收到一个新文件" : "收到一条新消息"
        content.sound = .default
        content.threadIdentifier = "chat-" + host
        content.userInfo = [hostKey: host]
        let request = UNNotificationRequest(identifier: content.threadIdentifier, content: content, trigger: nil)
        UNUserNotificationCenter.current().add(request, withCompletionHandler: nil)
    }

    static func clear(_ host: String) {
        UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: ["chat-" + host])
    }
}

/// /Users/x/Downloads/… as ~/Downloads/…
func shortHomePath(_ p: String) -> String {
    let parts = p.split(separator: "/", omittingEmptySubsequences: false)
    guard parts.count > 3, parts[1] == "Users" || parts[1] == "home" else { return p }
    return "~/" + parts.dropFirst(3).joined(separator: "/")
}
