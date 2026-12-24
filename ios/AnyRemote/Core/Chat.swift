import Foundation
import ImageIO
import Mobilecore
import SwiftUI
import UIKit

// 会话: everything that goes between this phone and the connected computer, as a conversation: text
// typed here lands on the computer's clipboard; photos and files are saved in its 下载/AnyRemote;
// what the computer copies arrives here, ready to copy. The Mac app has the same (mac_chat.go), and
// the Android app (Chat.kt). Kept in memory only: what was copied is never saved.

struct ChatItem: Identifiable {
    /// text and file were sent from here; clip is the computer's clipboard, arrived here.
    enum Kind { case text, clip, file }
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
    var picture: UIImage?
    var status = Status.sending

    var mine: Bool { kind != .clip }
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
    /// Files go one after another.
    private var queue: Task<Void, Never>?
    /// The upload under way and its item.
    private var uploading: (id: String, item: Int)?

    /// A computer connected.
    func connected(_ id: String) {
        guard !id.isEmpty else { return }
        if id != hostID { unread = false }
        hostID = id
        quietUntil = Date().addingTimeInterval(3)
    }

    /// 会话 came on screen, or the computer connected with it open.
    func opened(_ model: AppModel) {
        unread = false
        quietUntil = Date().addingTimeInterval(3)
        model.requestComputerClipboard()
    }

    func arrived(_ text: String, from id: String) {
        // Asked every few seconds: the same again must not publish, which would redraw 会话.
        guard log.isNew(id, text) else { return }
        if log.arrived(id, text), !isOpen, Date() > quietUntil { unread = true }
    }

    /// Text the phone put on the computer's clipboard some other way (粘贴到电脑).
    func sentElsewhere(_ text: String, to id: String) { log.sent(id, text) }

    /// Puts text on the computer's clipboard.
    func send(text: String, _ model: AppModel) {
        guard let core = model.core, !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        let host = model.connection.host.hostID
        log.sent(host, text)
        let item = log.add(ChatItem(hostID: host, kind: .text, text: text))
        do {
            try core.sendClipboard(text)
            AppModel.noteOwnClip(text)
            log.update(item) { $0.status = .done }
        } catch {
            log.update(item) { $0.status = .failed(error.localizedDescription) }
        }
    }

    /// Sends photos and files to the computer's 下载/AnyRemote, one item each.
    func send(files: [URL], _ model: AppModel) {
        guard let core = model.core, model.connection.phase == .connected else {
            model.alert = "先连接一台电脑，再发送文件"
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
                    self.log.update(item) { $0.status = .failed("连接断了") }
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
        guard let u = uploading, u.id == id else { return false }
        log.update(u.item) {
            $0.sent = sent
            $0.size = total
        }
        return true
    }

    /// 发送剪贴板: what the system's paste button hands over, pictures as files, else text.
    func send(pasted: [NSItemProvider], _ model: AppModel) {
        for p in pasted {
            if p.hasItemConformingToTypeIdentifier("public.image") {
                _ = p.loadFileRepresentation(forTypeIdentifier: "public.image") { [weak self, weak model] url, _ in
                    guard let url, let copy = try? PickedFile.copyOut(url) else { return }
                    Task { @MainActor in if let model { self?.send(files: [copy], model) } }
                }
            } else if p.canLoadObject(ofClass: String.self) {
                _ = p.loadObject(ofClass: String.self) { [weak self, weak model] text, _ in
                    guard let text else { return }
                    Task { @MainActor in if let model { self?.send(text: text, model) } }
                }
            }
        }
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

/// /Users/x/Downloads/… as ~/Downloads/…
func shortHomePath(_ p: String) -> String {
    let parts = p.split(separator: "/", omittingEmptySubsequences: false)
    guard parts.count > 3, parts[1] == "Users" || parts[1] == "home" else { return p }
    return "~/" + parts.dropFirst(3).joined(separator: "/")
}
