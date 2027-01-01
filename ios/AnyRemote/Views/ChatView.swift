import SwiftUI

/// 会话 in a computer's menus, with a mark when something arrived.
struct ChatButton: View {
    let model: AppModel
    @ObservedObject var chat: ChatModel

    init(model: AppModel) {
        self.model = model
        chat = model.chat
    }

    var body: some View {
        Button { model.chatSheet = true } label: {
            Label(chat.unread ? "会话（有新内容）" : "会话", systemImage: "bubble.left.and.bubble.right")
        }
    }
}

/// 会话: the conversation with the connected computer, and the box to send from.
struct ChatView: View {
    @EnvironmentObject private var model: AppModel
    @ObservedObject var chat: ChatModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var phase
    @State private var draft = ""
    @State private var clearing = false
    @State private var selecting = false
    @State private var selected: Set<Int> = []
    @State private var deletingSelected = false

    private var connected: Bool { model.connection.phase == .connected }
    private var items: [ChatItem] { chat.log.of(model.connection.host.hostID) }
    private var selectableItems: [ChatItem] { items.filter { $0.status != .sending } }

    var body: some View {
        NavigationStack {
            Group {
                if items.isEmpty { empty } else { list }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .safeAreaInset(edge: .bottom) {
                if selecting { selectBar } else { composer }
            }
            .navigationTitle(selecting ? (selected.isEmpty ? "管理消息" : "已选 \(selected.count) 条") : "会话")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if selecting {
                    ToolbarItem(placement: .topBarLeading) {
                        let every = !selectableItems.isEmpty && selectableItems.allSatisfy { selected.contains($0.id) }
                        Button(every ? "全不选" : "全选") {
                            selected = every ? [] : Set(selectableItems.map(\.id))
                        }
                        .disabled(selectableItems.isEmpty)
                    }
                    ToolbarItem(placement: .confirmationAction) {
                        Button("完成") {
                            withAnimation { selecting = false; selected = [] }
                        }
                        .fontWeight(.semibold)
                    }
                } else {
                    ComputerPageBar(title: "会话", computer: model.connection.host.hostname + (connected ? " · 已连接" : " · 未连接")) { dismiss() }
                    if !items.isEmpty {
                        ToolbarItemGroup(placement: .topBarTrailing) {
                            Button {
                                withAnimation { selecting = true; selected = [] }
                            } label: {
                                Image(systemName: "checklist")
                            }
                            .accessibilityLabel("多选")
                            Button("清空") { clearing = true }
                        }
                    }
                }
            }
            .alert("清空会话记录？", isPresented: $clearing) {
                Button("取消", role: .cancel) {}
                Button("清空", role: .destructive) {
                    chat.clear(model.connection.host.hostID)
                    selecting = false
                    selected = []
                }
            } message: {
                Text("已保存的文件不会被删除。")
            }
            .alert("删除选中的 \(selected.count) 条消息？", isPresented: $deletingSelected) {
                Button("取消", role: .cancel) {}
                Button("删除", role: .destructive) {
                    let targets = items.filter { selected.contains($0.id) && $0.status != .sending }
                    withAnimation {
                        targets.forEach { chat.delete($0) }
                        selecting = false
                        selected = []
                    }
                }
            } message: {
                Text("已保存的文件不会被删除。")
            }
        }
        .modelPrompts(when: true)
        .onAppear { chat.isOpen = true }
        .onDisappear { chat.isOpen = false }
        .task(id: connected ? model.connection.host.hostID : "") {
            guard connected else { return }
            chat.opened()
            ChatNotifications.clear(model.connection.host.hostID)
            if ChatNotifications.enabled(ChatNotifications.messageKey) || ChatNotifications.enabled(ChatNotifications.fileKey) {
                await ChatNotifications.requestAccess()
            }
        }
        .onChange(of: phase) { _, phase in
            if phase == .active, connected {
                chat.opened()
                ChatNotifications.clear(model.connection.host.hostID)
            }
        }
    }

    private var empty: some View {
        VStack(spacing: 8) {
            Text("和这台电脑互传文字、图片和文件").fontWeight(.semibold)
            Text("接收的文件保存在电脑的 下载/SnowRemote")
                .font(.footnote).foregroundStyle(Color.secondary)
        }
        .multilineTextAlignment(.center)
        .padding(.horizontal, 40)
    }

    private var list: some View {
        ScrollViewReader { scroller in
            ScrollView {
                LazyVStack(spacing: 12) {
                    ForEach(Array(items.enumerated()), id: \.element.id) { i, item in
                        VStack(spacing: 10) {
                            if i == 0 || item.at.timeIntervalSince(items[i - 1].at) > 600 {
                                Text(item.at, style: .time).font(.caption2).foregroundStyle(Color.secondary)
                            }
                            ChatRow(
                                item: item,
                                selecting: selecting,
                                isSelected: selected.contains(item.id),
                                toggleSelect: {
                                    guard item.status != .sending else { return }
                                    if selected.remove(item.id) == nil { selected.insert(item.id) }
                                },
                                startSelect: {
                                    guard item.status != .sending else { return }
                                    withAnimation { selecting = true; selected = [item.id] }
                                },
                                copy: { chat.copy(item) },
                                delete: { withAnimation { chat.delete(item) } }
                            )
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

    private var selectBar: some View {
        HStack(spacing: 12) {
            Button(role: .destructive) { clearing = true } label: {
                Label("清空全部", systemImage: "trash.slash")
                    .frame(maxWidth: .infinity, minHeight: 44)
            }
            .buttonStyle(.bordered)
            .disabled(items.isEmpty)

            Button(role: .destructive) { deletingSelected = true } label: {
                Label(selected.isEmpty ? "删除" : "删除 (\(selected.count))", systemImage: "trash")
                    .frame(maxWidth: .infinity, minHeight: 44)
            }
            .buttonStyle(.borderedProminent)
            .tint(.red)
            .disabled(selected.isEmpty)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
        .background(.bar)
    }

    /// The box at the bottom: attach, type, send.
    private var composer: some View {
        let empty = draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        return HStack(alignment: .bottom, spacing: 8) {
            AttachMenu(tile: AnyView(Self.circleButton("plus", foreground: .primary, background: Color(.tertiarySystemFill)))) {
                chat.send(files: $0, model)
            }
            .environment(\.inGlassBar, true)
            TextField("输入消息", text: $draft, axis: .vertical)
                .lineLimit(1...4)
                .padding(.horizontal, 14)
                .padding(.vertical, 8)
                .frame(minHeight: Self.side)
                .background(Color(.secondarySystemBackground), in: RoundedRectangle(cornerRadius: 18, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 18, style: .continuous)
                        .strokeBorder(Color.primary.opacity(0.08), lineWidth: 0.5)
                )
            Button {
                chat.send(text: draft, model)
                draft = ""
            } label: {
                Self.circleButton(
                    "arrow.up",
                    foreground: empty ? Color(.tertiaryLabel) : .white,
                    background: empty ? Color(.tertiarySystemFill) : .accentColor
                )
            }
            .buttonStyle(.bouncyIcon)
            .disabled(empty)
            .accessibilityLabel("发送")
        }
        .disabled(!connected)
        .opacity(connected ? 1 : 0.5)
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .background(.bar)
    }

    /// Its buttons are the same circle, as tall as the box with one line.
    private static let side: CGFloat = 36

    private static func circleButton(_ symbol: String, foreground: Color, background: Color) -> some View {
        Image(systemName: symbol)
            .font(.system(size: 16, weight: .semibold))
            .foregroundStyle(foreground)
            .frame(width: side, height: side)
            .background(background, in: Circle())
            .contentShape(Circle())
    }
}

private struct ChatRow: View {
    let item: ChatItem
    let selecting: Bool
    let isSelected: Bool
    let toggleSelect: () -> Void
    let startSelect: () -> Void
    let copy: () -> Void
    let delete: () -> Void

    var body: some View {
        HStack(alignment: .center, spacing: 10) {
            if selecting {
                Image(systemName: isSelected ? "checkmark.circle.fill" : "circle")
                    .font(.title3)
                    .foregroundStyle(item.status == .sending ? Color(.quaternaryLabel) : (isSelected ? Color.accentColor : Color(.tertiaryLabel)))
            }
            VStack(alignment: item.mine ? .trailing : .leading, spacing: 4) {
                switch item.kind {
                case .clip:
                    Text(item.text)
                        .padding(.horizontal, 14).padding(.vertical, 10)
                        .background(Color(.secondarySystemBackground), in: RoundedRectangle(cornerRadius: 18))
                        .contextMenu { if !selecting { textMenu } }
                case .text:
                    HStack(alignment: .center, spacing: 6) {
                        if item.status == .sending {
                            ProgressView().controlSize(.mini)
                        }
                        Text(item.text)
                            .foregroundStyle(.white)
                            .padding(.horizontal, 14).padding(.vertical, 10)
                            .background(Color.accentColor, in: RoundedRectangle(cornerRadius: 18))
                            .contextMenu { if !selecting { textMenu } }
                    }
                    if case .failed(let why) = item.status {
                        note("发送失败：" + why).foregroundStyle(.red)
                    }
                case .file, .got:
                    if !selecting, item.kind == .got, item.status == .done, let url = item.local {
                        ShareLink(item: url) { mediaContent }
                            .buttonStyle(.plain)
                            .contextMenu {
                                ShareLink(item: url) { Label("存储或分享", systemImage: "square.and.arrow.up") }
                                selectMenuItem
                                deleteMenuItem
                            }
                    } else {
                        mediaContent
                            .contextMenu {
                                if !selecting, item.status != .sending {
                                    selectMenuItem
                                    deleteMenuItem
                                }
                            }
                    }
                    mediaStatus
                }
            }
            .frame(maxWidth: 300, alignment: item.mine ? .trailing : .leading)
            .frame(maxWidth: .infinity, alignment: item.mine ? .trailing : .leading)
        }
        .contentShape(Rectangle())
        .onTapGesture {
            if selecting { toggleSelect() }
        }
    }

    private static func imageSize(for img: UIImage) -> CGSize {
        let w = max(img.size.width, 1)
        let h = max(img.size.height, 1)
        let ratio = min(max(w / h, 0.45), 2.2)
        let maxW: CGFloat = 240
        let maxH: CGFloat = 300
        if ratio >= 1 {
            return CGSize(width: maxW, height: min(maxH, maxW / ratio))
        } else {
            let height = min(maxH, maxW / ratio)
            return CGSize(width: min(maxW, height * ratio), height: height)
        }
    }

    @ViewBuilder private var mediaContent: some View {
        if let picture = item.picture {
            let sz = Self.imageSize(for: picture)
            Image(uiImage: picture)
                .resizable()
                .scaledToFill()
                .frame(width: sz.width, height: sz.height)
                .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 14, style: .continuous)
                        .strokeBorder(Color.primary.opacity(0.08), lineWidth: 0.5)
                )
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
            .frame(width: 260)
            .background(Color(.secondarySystemBackground), in: RoundedRectangle(cornerRadius: 16))
        }
    }

    @ViewBuilder private var mediaStatus: some View {
        switch item.status {
        case .sending:
            let verb = item.kind == .got ? "正在接收" : "正在发送"
            note(item.size > 0 && item.sent > 0 ? "\(verb)… \(item.sent * 100 / item.size)%" : "\(verb)…")
        case .done:
            EmptyView()
        case .failed(let why):
            let verb = item.kind == .got ? "接收失败：" : "发送失败："
            note(verb + why).foregroundStyle(.red)
        }
    }

    @ViewBuilder private var textMenu: some View {
        Button {
            copy()
        } label: {
            Label("拷贝", systemImage: "doc.on.doc")
        }
        if item.status != .sending {
            selectMenuItem
            deleteMenuItem
        }
    }

    private var selectMenuItem: some View {
        Button(action: startSelect) {
            Label("多选", systemImage: "checklist")
        }
    }

    private var deleteMenuItem: some View {
        Button(role: .destructive, action: delete) {
            Label("删除", systemImage: "trash")
        }
    }

    private func note(_ s: String) -> some View {
        Text(s).font(.caption2).foregroundStyle(.secondary).lineLimit(2)
    }
}
