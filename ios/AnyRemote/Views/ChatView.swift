import SwiftUI
import UniformTypeIdentifiers

/// 聊天 in a computer's menus, with a mark when something arrived.
struct ChatButton: View {
    let model: AppModel
    @ObservedObject var chat: ChatModel

    init(model: AppModel) {
        self.model = model
        chat = model.chat
    }

    var body: some View {
        Button { model.chatSheet = true } label: {
            Label(chat.unread ? "聊天（有新内容）" : "聊天", systemImage: "bubble.left.and.bubble.right")
        }
    }
}

/// 聊天: the conversation with the connected computer, and the box to send from.
struct ChatView: View {
    @EnvironmentObject private var model: AppModel
    @ObservedObject var chat: ChatModel
    @Environment(\.dismiss) private var dismiss
    @State private var draft = ""

    private var connected: Bool { model.connection.phase == .connected }
    private var items: [ChatItem] { chat.log.of(model.connection.host.hostID) }

    var body: some View {
        NavigationStack {
            Group {
                if items.isEmpty { empty } else { list }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .safeAreaInset(edge: .bottom) { composer }
            .navigationTitle("聊天")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .principal) {
                    VStack(spacing: 0) {
                        Text("聊天").font(.headline)
                        Text(model.connection.host.hostname + (connected ? "" : "（未连接）"))
                            .font(.caption).foregroundStyle(Color.secondary).lineLimit(1)
                    }
                }
                ToolbarItem(placement: .confirmationAction) { Button("完成") { dismiss() } }
            }
        }
        .modelPrompts(when: true)
        .onAppear { chat.isOpen = true }
        .onDisappear { chat.isOpen = false }
        .task(id: connected) {
            guard connected else { return }
            chat.opened(model)
            // The computer tells of a new copy by itself only while a window is shown: ask.
            while (try? await Task.sleep(for: .seconds(3))) != nil { model.requestComputerClipboard() }
        }
    }

    private var empty: some View {
        VStack(spacing: 8) {
            Text("和这台电脑互传文字、图片和文件").fontWeight(.semibold)
            Text("发出的文字会放到电脑的剪贴板，文件存到电脑的 下载/AnyRemote。电脑上复制的文字会出现在这里。")
                .font(.footnote).foregroundStyle(Color.secondary)
        }
        .multilineTextAlignment(.center)
        .padding(.horizontal, 40)
    }

    private var list: some View {
        ScrollViewReader { scroller in
            ScrollView {
                LazyVStack(spacing: 14) {
                    ForEach(Array(items.enumerated()), id: \.element.id) { i, item in
                        VStack(spacing: 10) {
                            if i == 0 || item.at.timeIntervalSince(items[i - 1].at) > 600 {
                                Text(item.at, style: .time).font(.caption2).foregroundStyle(Color.secondary)
                            }
                            ChatRow(item: item, host: model.connection.host.hostname) { chat.copy(item) }
                        }
                        .id(item.id)
                    }
                }
                .padding(16)
            }
            .scrollDismissesKeyboard(.interactively)
            .onAppear { if let last = items.last { scroller.scrollTo(last.id, anchor: .bottom) } }
            .onChange(of: items.last?.id) { _, last in
                if let last { withAnimation { scroller.scrollTo(last, anchor: .bottom) } }
            }
        }
    }

    /// The box at the bottom: attach, send the clipboard, type.
    private var composer: some View {
        HStack(alignment: .bottom, spacing: 8) {
            AttachMenu { chat.send(files: $0, model) }
            PasteButton(supportedContentTypes: [.image, .plainText]) { providers in
                chat.send(pasted: providers, model)
            }
            .labelStyle(.iconOnly)
            .buttonBorderShape(.circle)
            .accessibilityLabel("发送剪贴板")
            TextField("发到电脑的剪贴板", text: $draft, axis: .vertical)
                .lineLimit(1...4)
                .padding(.horizontal, 14).padding(.vertical, 8)
                .background(Color(.secondarySystemBackground), in: RoundedRectangle(cornerRadius: 20))
            Button {
                chat.send(text: draft, model)
                draft = ""
            } label: {
                Image(systemName: "arrow.up.circle.fill").font(.system(size: 34))
            }
            .disabled(draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            .accessibilityLabel("发送")
        }
        .disabled(!connected)
        .padding(.horizontal, 12).padding(.vertical, 8)
        .background(.bar)
    }
}

private struct ChatRow: View {
    let item: ChatItem
    let host: String
    let copy: () -> Void
    @State private var copied = false

    var body: some View {
        VStack(alignment: item.mine ? .trailing : .leading, spacing: 4) {
            switch item.kind {
            case .clip:
                Text("\(host) 的剪贴板").font(.caption2).foregroundStyle(Color.secondary)
                Text(item.text)
                    .font(.callout.monospaced())
                    .textSelection(.enabled)
                    .padding(.horizontal, 14).padding(.vertical, 10)
                    .background(Color(.secondarySystemBackground), in: RoundedRectangle(cornerRadius: 16))
                Button(copied ? "已拷贝" : "拷贝") {
                    copy()
                    copied = true
                }
                .font(.footnote)
            case .text:
                Text(item.text)
                    .textSelection(.enabled)
                    .foregroundStyle(.white)
                    .padding(.horizontal, 14).padding(.vertical, 10)
                    .background(Color.accentColor, in: RoundedRectangle(cornerRadius: 16))
                status("已放到电脑的剪贴板")
            case .file:
                if let picture = item.picture {
                    Image(uiImage: picture).resizable().scaledToFill()
                        .frame(width: 240, height: 160)
                        .clipShape(RoundedRectangle(cornerRadius: 12))
                        .accessibilityLabel(item.name)
                } else {
                    HStack(spacing: 12) {
                        Image(systemName: "doc.fill").font(.title2).foregroundStyle(.tint)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(item.name).lineLimit(1).truncationMode(.middle)
                            if item.size > 0 {
                                Text(item.size.formatted(.byteCount(style: .file))).font(.caption2).foregroundStyle(Color.secondary)
                            }
                        }
                        Spacer(minLength: 0)
                        if item.status == .sending { ProgressView().controlSize(.small) }
                    }
                    .padding(12)
                    .frame(width: 280)
                    .background(Color(.secondarySystemBackground), in: RoundedRectangle(cornerRadius: 16))
                }
                status(item.savedAs.isEmpty ? "已存到电脑的 下载/AnyRemote" : "已存到电脑：" + shortHomePath(item.savedAs))
            }
        }
        .frame(maxWidth: 300, alignment: item.mine ? .trailing : .leading)
        .frame(maxWidth: .infinity, alignment: item.mine ? .trailing : .leading)
    }

    @ViewBuilder private func status(_ done: String) -> some View {
        switch item.status {
        case .sending:
            note(item.size > 0 && item.sent > 0 ? "正在发送… \(item.sent * 100 / item.size)%" : "正在发送…")
        case .done: note(done)
        case .failed(let why): note("没发出去：" + why).foregroundStyle(.red)
        }
    }

    private func note(_ s: String) -> some View {
        Text(s).font(.caption2).foregroundStyle(.secondary).lineLimit(2)
    }
}
