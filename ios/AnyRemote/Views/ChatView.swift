import SwiftUI
import UniformTypeIdentifiers

/// 传输 in a computer's menus, with a mark when something arrived.
struct ChatButton: View {
    let model: AppModel
    @ObservedObject var chat: ChatModel

    init(model: AppModel) {
        self.model = model
        chat = model.chat
    }

    var body: some View {
        Button { model.chatSheet = true } label: {
            Label(chat.unread ? "传输（有新内容）" : "传输", systemImage: "bubble.left.and.bubble.right")
        }
    }
}

/// 传输: the conversation with the connected computer, and the box to send from.
struct ChatView: View {
    @EnvironmentObject private var model: AppModel
    @ObservedObject var chat: ChatModel
    @Environment(\.dismiss) private var dismiss
    @State private var draft = ""
    @State private var clearing = false

    private var connected: Bool { model.connection.phase == .connected }
    private var items: [ChatItem] { chat.log.of(model.connection.host.hostID) }

    var body: some View {
        NavigationStack {
            Group {
                if items.isEmpty { empty } else { list }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .safeAreaInset(edge: .bottom) { composer }
            .navigationTitle("传输")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ComputerPageBar(title: "传输", computer: model.connection.host.hostname + (connected ? " · 已连接" : " · 未连接")) { dismiss() }
                if !items.isEmpty {
                    ToolbarItem(placement: .primaryAction) {
                        Button("清空") { clearing = true }
                            .alert("清空传输记录？", isPresented: $clearing) {
                                Button("取消", role: .cancel) {}
                                Button("清空", role: .destructive) { chat.clear(model.connection.host.hostID) }
                            } message: {
                                Text("存到电脑的文件还在。")
                            }
                    }
                }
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
            Text("发出的文字会放到电脑的剪贴板，文件存到电脑的 下载/AnyRemote。电脑上复制的文字和它发来的文件会出现在这里。")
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
                            ChatRow(item: item, copy: { chat.copy(item) }, delete: { withAnimation { chat.delete(item) } })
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
        let empty = draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        return HStack(spacing: 8) {
            AttachMenu(tile: AnyView(Self.round("plus", Color(.systemGray)))) { chat.send(files: $0, model) }
                .environment(\.inGlassBar, true) // the circle is the button: no other one around it
            // The system's own button (it pastes without asking first), over a circle like the others.
            PasteButton(supportedContentTypes: [.image, .plainText]) { providers in
                chat.send(pasted: providers, model)
            }
            .labelStyle(.iconOnly)
            .buttonBorderShape(.circle)
            .controlSize(.small)
            .tint(Color(.systemGray))
            .frame(width: Self.side, height: Self.side)
            .background(Color(.systemGray), in: Circle())
            .clipShape(Circle())
            .accessibilityLabel("发送剪贴板")
            TextField("发到电脑的剪贴板", text: $draft, axis: .vertical)
                .lineLimit(1...4)
                .padding(.horizontal, 14).padding(.vertical, 8)
                .frame(minHeight: Self.side)
                .background(Color(.secondarySystemBackground), in: RoundedRectangle(cornerRadius: 20))
            Button {
                chat.send(text: draft, model)
                draft = ""
            } label: {
                Self.round("arrow.up", empty ? Color(.systemGray3) : .accentColor)
            }
            .buttonStyle(.bouncyIcon)
            .disabled(empty)
            .accessibilityLabel("发送")
        }
        .disabled(!connected)
        .opacity(connected ? 1 : 0.5)
        .padding(.horizontal, 12).padding(.vertical, 8)
        .background(.bar)
    }

    /// Its three buttons are the same circle, as tall as the box with one line.
    private static let side: CGFloat = 40

    private static func round(_ symbol: String, _ color: Color) -> some View {
        Image(systemName: symbol).font(.system(size: 18, weight: .semibold)).foregroundStyle(.white)
            .frame(width: side, height: side).background(color, in: Circle()).contentShape(Circle())
    }
}

private struct ChatRow: View {
    let item: ChatItem
    let copy: () -> Void
    let delete: () -> Void
    @State private var copied = false

    var body: some View {
        VStack(alignment: item.mine ? .trailing : .leading, spacing: 4) {
            switch item.kind {
            case .clip:
                Text(item.text)
                    .textSelection(.enabled)
                    .padding(.horizontal, 14).padding(.vertical, 10)
                    .background(Color(.secondarySystemBackground), in: RoundedRectangle(cornerRadius: 16))
                HStack(spacing: 10) {
                    note("电脑的剪贴板")
                    Button(copied ? "已拷贝" : "拷贝") {
                        copy()
                        copied = true
                    }
                    .font(.footnote)
                    deleteButton
                }
            case .text:
                Text(item.text)
                    .textSelection(.enabled)
                    .foregroundStyle(.white)
                    .padding(.horizontal, 14).padding(.vertical, 10)
                    .background(Color.accentColor, in: RoundedRectangle(cornerRadius: 16))
                status("已放到电脑的剪贴板")
            case .file, .got:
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
                if item.kind == .got { gotStatus } else { status(item.savedAs.isEmpty ? "已存到电脑的 下载/AnyRemote" : "已存到电脑：" + shortHomePath(item.savedAs)) }
            }
        }
        .frame(maxWidth: 300, alignment: item.mine ? .trailing : .leading)
        .frame(maxWidth: .infinity, alignment: item.mine ? .trailing : .leading)
    }

    @ViewBuilder private var gotStatus: some View {
        switch item.status {
        case .sending: note(item.size > 0 && item.sent > 0 ? "正在接收… \(item.sent * 100 / item.size)%" : "正在接收…")
        case .done:
            note("已存到「文件」App 的 AnyRemote 文件夹")
            HStack(spacing: 16) {
                if let url = item.local { ShareLink("存储或分享", item: url).labelStyle(.titleOnly).font(.footnote) }
                deleteButton
            }
        case .failed(let why):
            HStack(spacing: 10) {
                note("没收下：" + why).foregroundStyle(.red)
                deleteButton
            }
        }
    }

    private var deleteButton: some View {
        Button("删除", action: delete).font(.footnote).tint(.secondary)
    }

    private func status(_ done: String) -> some View {
        HStack(spacing: 10) {
            state(done)
            if item.status != .sending { deleteButton }
        }
    }

    @ViewBuilder private func state(_ done: String) -> some View {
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
