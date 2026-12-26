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
/// The text itself is never logged or saved; only a hash of the last text from the computer is kept.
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
        core?.requestClipboard()
    }

    /// Checks whether the phone's clipboard changed while away without reading its contents (zero prompt).
    func checkPhoneClipboardChanged() {
        let pb = UIPasteboard.general
        let count = pb.changeCount
        defer { lastSeenPasteboardChangeCount = count }
        guard let prev = lastSeenPasteboardChangeCount else { return }
        let syncOn = UserDefaults.standard.object(forKey: Self.clipSyncKey) as? Bool ?? true
        guard syncOn, connection.phase == .connected, count != prev, pb.hasStrings else { return }
        clipOffer = true
    }

    func computerClipboard(_ data: Data) {
        guard let r = try? JSONDecoder().decode([String: String].self, from: data),
              let text = r["text"], !text.isEmpty else { return }
        chat.arrived(text, from: connection.host.hostID)
        guard Self.takesClip(text, sync: clipSync(of: connection.host.hostID)) else { return }
        UIPasteboard.general.string = text
        lastSeenPasteboardChangeCount = UIPasteboard.general.changeCount
        clipNotice = "已拿到电脑上复制的文字"
    }

    /// Sends text handed over by a system PasteButton directly to the connected computer's clipboard.
    func sendPhoneClipboardToComputer(_ text: String?) {
        guard let core, connection.phase == .connected else { return }
        guard let text, !text.isEmpty else {
            clipNotice = "手机剪贴板里没有文字"
            return
        }
        do {
            try core.sendClipboard(text)
            Self.noteOwnClip(text)
            clipNotice = "已放到电脑剪贴板"
        } catch {
            clipNotice = "没发出去：\(error.localizedDescription)"
        }
    }

    /// Whether text the computer copied goes on this phone's clipboard: only once, and not with
    /// 剪贴板同步 off. It counts as seen then too: turned on again, only what is copied from then on goes there.
    static func takesClip(_ text: String, sync: Bool, _ d: UserDefaults = .standard) -> Bool {
        let h = clipHash(text)
        guard d.string(forKey: lastClipKey) != h else { return false }
        d.set(h, forKey: lastClipKey)
        return sync
    }

    /// Text sent from this phone: when the computer reports it, it isn't put back here.
    static func noteOwnClip(_ text: String) { UserDefaults.standard.set(clipHash(text), forKey: lastClipKey) }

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

/// Top capsule shown when new text was copied outside the app: native PasteButton sends with zero iOS prompt.
struct ClipOfferCapsule: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        HStack(spacing: 10) {
            Text("发现新复制的文字")
                .font(.footnote.weight(.medium))
                .lineLimit(1)
            PasteButton(payloadType: String.self) { strings in
                let text = strings.joined(separator: "\n")
                DispatchQueue.main.async {
                    model.clipOffer = false
                    model.sendPhoneClipboardToComputer(text)
                }
            }
            .labelStyle(.titleOnly)
            .buttonBorderShape(.capsule)
            .controlSize(.mini)
            Button {
                model.clipOffer = false
            } label: {
                Image(systemName: "xmark")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.secondary)
                    .frame(width: 24, height: 24)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("忽略")
        }
        .padding(.leading, 14)
        .padding(.trailing, 8)
        .padding(.vertical, 7)
        .background(.ultraThinMaterial, in: Capsule())
        .transition(.move(edge: .top).combined(with: .opacity))
    }
}
