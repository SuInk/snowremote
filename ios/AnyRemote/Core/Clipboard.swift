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
/// Phone → computer: only when the user taps 粘贴到电脑, the system's paste button, which hands over
/// the copied text without iOS asking the user about it; nothing else reads the phone's clipboard.
/// The text itself is never logged or saved; only a hash of the last text from the computer is kept.
extension AppModel {
    private static let lastClipKey = "clipboard.lastFromComputer"

    /// Asks the computer what it has copied; the answer comes as EventClipboard.
    func requestComputerClipboard() {
        guard connection.phase == .connected else { return }
        core?.requestClipboard()
    }

    func computerClipboard(_ data: Data) {
        guard let r = try? JSONDecoder().decode([String: String].self, from: data),
              let text = r["text"], !text.isEmpty else { return }
        chat.arrived(text, from: connection.host.hostID)
        let h = Self.clipHash(text)
        let d = UserDefaults.standard
        guard d.string(forKey: Self.lastClipKey) != h else { return }
        d.set(h, forKey: Self.lastClipKey)
        UIPasteboard.general.string = text
        clipNotice = "已拿到电脑上复制的文字"
    }

    /// 粘贴到电脑: puts text copied on the phone (from the paste button) on the computer's
    /// clipboard, then runs paste (⌘V into the window shown), if given.
    func pasteClipboardToComputer(_ text: String?, paste: (() -> Void)? = nil) {
        guard let core, connection.phase == .connected else {
            alert = "先连接一台电脑"
            return
        }
        guard let text, !text.isEmpty else {
            clipNotice = "手机剪贴板里没有文字"
            return
        }
        do {
            try core.sendClipboard(text)
            // What the phone sends will come back from the computer: not news.
            Self.noteOwnClip(text)
            chat.sentElsewhere(text, to: connection.host.hostID)
            if let paste {
                // The computer's clipboard has it once the message arrives; the key comes after it.
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.15, execute: paste)
            }
            clipNotice = paste != nil ? "已粘贴到电脑" : "已放到电脑剪贴板"
        } catch {
            clipNotice = "没发出去：\(error.localizedDescription)"
        }
    }

    /// Text sent from this phone: when the computer reports it, it isn't put back here.
    static func noteOwnClip(_ text: String) { UserDefaults.standard.set(clipHash(text), forKey: lastClipKey) }

    private static func clipHash(_ s: String) -> String {
        SHA256.hash(data: Data(s.utf8)).map { String(format: "%02x", $0) }.joined()
    }
}

/// 粘贴到电脑: the system's paste button (no "allow paste" question), styled to sit among the chips.
struct PasteToComputerButton: View {
    @EnvironmentObject private var model: AppModel
    var compact = false // the icon alone, in the row under a remote screen
    var paste: (() -> Void)?

    @ViewBuilder
    var body: some View {
        if compact {
            button.labelStyle(.iconOnly).buttonBorderShape(.circle).controlSize(.mini).tint(.white.opacity(0.18))
        } else {
            button.labelStyle(.titleAndIcon).buttonBorderShape(.capsule).controlSize(.regular).tint(.white.opacity(0.18))
        }
    }

    private var button: some View {
        PasteButton(payloadType: String.self) { strings in
            let text = strings.joined(separator: "\n")
            DispatchQueue.main.async { model.pasteClipboardToComputer(text, paste: paste) }
        }
        .accessibilityLabel("把手机剪贴板粘贴到电脑")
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
