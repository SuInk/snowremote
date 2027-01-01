import CryptoKit
import Foundation
import SwiftUI
import UIKit

/// The clipboard shared with the connected computer, plain text only.
///
/// Computer → phone: as the phone connects or comes back to the front (and while a window streams,
/// whenever the computer copies), what the computer copied is put on the phone's clipboard. Writing
/// asks nothing of the user; only text not seen before is put there, so the phone's own newer copy
/// isn't overwritten by an old one each time the app comes back.
/// 剪贴板同步 in the computer's 编辑 turns that off; the text still shows in 会话.
/// Phone → computer: only from the conversation with it (Chat.swift), when the user sends something.
/// The text itself is never logged or saved; only fingerprints of the last text per computer are kept.
extension AppModel {
    private static let lastClipKey = "clipboard.lastFromComputer"
    /// 剪贴板同步 of a computer, on until turned off. It was one switch for all of them in 设置 before: off
    /// there stays off, until the computer has its own.
    func clipSync(of hostID: String) -> Bool {
        prefs(hostID).clipboard ?? UserDefaults.standard.object(forKey: "clipboardSync") as? Bool ?? true
    }

    /// Asks the computer what it has copied; the answer comes as EventClipboard.
    func requestComputerClipboard() {
        guard connection.phase == .connected else { return }
        chat.suppressClipboardPull()
        core?.requestClipboard()
    }

    func computerClipboard(_ data: Data) {
        struct Incoming: Decodable { let text: String; let chat: Bool? }
        guard let r = try? JSONDecoder().decode(Incoming.self, from: data), !r.text.isEmpty else { return }
        let text = r.text
        let host = connection.host.hostID
        guard !host.isEmpty, connection.phase == .connected else { return }
        if r.chat == true {
            let foreground = UIApplication.shared.applicationState == .active
            if chat.receivedMessage(text, from: host, foreground: foreground) {
                let name = computerNames[host] ?? connection.host.hostname
                if foreground {
                    gotNotice = name.isEmpty ? "收到一条新消息" : "\(name) 发来一条消息"
                    UINotificationFeedbackGenerator().notificationOccurred(.success)
                } else {
                    ChatNotifications.post(host: host, name: name, file: false)
                }
            }
        } else {
            chat.arrived(text, from: host)
        }
        guard Self.takesClip(text, sync: clipSync(of: host), host: host) else { return }
        UIPasteboard.general.string = text
        if r.chat != true { clipNotice = "已同步电脑剪贴板文本" }
    }

    /// Sends text handed over by a system PasteButton directly to the connected computer's clipboard.
    func sendPhoneClipboardToComputer(_ text: String?) {
        guard let core, connection.phase == .connected else { return }
        guard let text, !text.isEmpty else {
            clipNotice = "本机剪贴板无文本内容"
            return
        }
        do {
            try core.sendClipboard(text)
            Self.noteOwnClip(text, host: connection.host.hostID)
            clipNotice = "已发送到电脑剪贴板"
        } catch {
            clipNotice = "发送失败：\(error.localizedDescription)"
        }
    }

    /// Whether text the computer copied goes on this phone's clipboard: only once, and not with
    /// 剪贴板同步 off. It counts as seen then too: turned on again, only what is copied from then on goes there.
    static func takesClip(_ text: String, sync: Bool, _ d: UserDefaults = .standard, host: String = "") -> Bool {
        let hash = clipHash(text)
        let key = lastClipKey + "." + host
        guard d.string(forKey: key) != hash else { return false }
        d.set(hash, forKey: key)
        // A reconnect to A after using B must not replay A's old clipboard.
        guard sync, d.string(forKey: lastClipKey) != hash else { return false }
        d.set(hash, forKey: lastClipKey)
        return true
    }

    /// Text sent from this phone: when the computer reports it, it isn't put back here.
    static func noteOwnClip(_ text: String, host: String, _ d: UserDefaults = .standard) {
        let hash = clipHash(text)
        d.set(hash, forKey: lastClipKey + "." + host)
        d.set(hash, forKey: lastClipKey)
    }

    private static func clipHash(_ s: String) -> String {
        SHA256.hash(data: Data(s.utf8)).map { String(format: "%02x", $0) }.joined()
    }
}

/// A short line at the top saying what happened to the clipboard; it goes by itself.
struct ClipCapsule: View {
    let text: String
    var symbol = "doc.on.clipboard"

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: symbol).foregroundStyle(.tint)
            Text(text).lineLimit(1)
        }
        .font(.footnote.weight(.medium))
        .padding(.horizontal, 14).padding(.vertical, 10)
        .background(.ultraThinMaterial, in: Capsule())
        .transition(.move(edge: .top).combined(with: .opacity))
    }
}
