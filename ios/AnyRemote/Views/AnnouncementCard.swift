import SwiftUI

/// The newest announcement, atop the computers, until closed: two lines, and a tap opens it in full.
struct AnnouncementCard: View {
    @EnvironmentObject private var model: AnnouncementsModel
    let announcement: Announcement
    @State private var reading = false
    @State private var done = false

    var body: some View {
        HStack(spacing: 0) {
            Button { done = false; reading = true } label: {
                HStack(spacing: 12) {
                    Image(systemName: announcement.isReply == true ? "bubble.left.fill" : "megaphone.fill").font(.footnote).foregroundStyle(Color.accentColor)
                        .frame(width: 32, height: 32)
                        .background(Color.accentColor.opacity(0.18), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                        .accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(announcement.title).font(.subheadline.weight(.semibold)).foregroundStyle(Color.primary)
                        if announcement.isReply != true && !announcement.body.isEmpty {
                            Text(announcement.body.split(whereSeparator: \.isNewline).joined(separator: " "))
                                .font(.footnote).foregroundStyle(Color.secondary)
                        }
                    }
                    .lineLimit(1)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .padding(.leading, 12).padding(.vertical, 10).contentShape(Rectangle())
            }
            .buttonStyle(.borderless)
            .accessibilityHint("打开公告全文")
            Button { withAnimation { model.close(announcement) } } label: {
                Image(systemName: "xmark").font(.footnote.weight(.semibold)).foregroundStyle(Color.secondary)
                    .frame(width: 48).frame(minHeight: 48, maxHeight: .infinity).contentShape(Rectangle())
            }
            .buttonStyle(.borderless)
            .accessibilityLabel("关闭公告")
        }
        .fixedSize(horizontal: false, vertical: true)
        .background(Color(uiColor: .secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
        // Closed only once the sheet is gone: closing takes away this card, which holds the sheet.
        .sheet(isPresented: $reading, onDismiss: { if done { withAnimation { model.close(announcement) } } }) {
            AnnouncementSheet(announcement: announcement) { done = true; reading = false }
        }
    }
}

struct MessageCenterView: View {
    @EnvironmentObject private var messages: AnnouncementsModel
    @EnvironmentObject private var model: AppModel
    @State private var selected: Announcement?

    var body: some View {
        List {
            if messages.failed {
                Button(say("刷新失败，点此重试", "Refresh failed. Retry")) { Task { await messages.refresh(model) } }
            }
            ForEach(messages.list) { item in
                Button {
                    selected = item
                    messages.close(item)
                } label: {
                    HStack(alignment: .top, spacing: 12) {
                        Image(systemName: item.isReply == true ? "bubble.left.fill" : "megaphone.fill")
                            .foregroundStyle(Color.accentColor).frame(width: 22)
                        VStack(alignment: .leading, spacing: 5) {
                            HStack {
                                Text(item.title).font(.headline).foregroundStyle(.primary)
                                Spacer()
                                if messages.isUnread(item) { Circle().fill(Color.accentColor).frame(width: 8, height: 8).accessibilityLabel("未读") }
                            }
                            if !item.body.isEmpty { Text(item.body.split(whereSeparator: \.isNewline).joined(separator: " ")).lineLimit(2).font(.subheadline).foregroundStyle(.secondary) }
                            if let at = item.createdAt {
                                Text(Date(timeIntervalSince1970: Double(at)).formatted(date: .abbreviated, time: .shortened))
                                    .font(.caption).foregroundStyle(.secondary)
                            }
                        }
                    }.padding(.vertical, 6).contentShape(Rectangle())
                }.buttonStyle(.plain)
            }
        }
        .overlay {
            if messages.list.isEmpty && !messages.failed {
                ContentUnavailableView(say("暂无消息", "No messages"), systemImage: "bell")
            }
        }
        .navigationTitle(say("消息中心", "Messages"))
        .toolbar {
            Button(say("全部已读", "Mark all read")) { messages.markAllRead() }.disabled(messages.unread == 0)
        }
        .task { await messages.refresh(model) }
        .refreshable { await messages.refresh(model) }
        .onChange(of: AnnouncementsModel.identity(model)) { _, _ in selected = nil }
        .sheet(item: $selected) { item in
            AnnouncementSheet(announcement: item) { selected = nil }
        }
    }
}

/// An announcement in full. 知道了 closes it for good; swiped away, its card stays.
private struct AnnouncementSheet: View {
    let announcement: Announcement
    let close: () -> Void

    var body: some View {
        VStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    Text(announcement.title).font(.title3.weight(.semibold)).accessibilityAddTraits(.isHeader)
                    if let blocks = announcement.blocks {
                        ForEach(Array(blocks.enumerated()), id: \.offset) { AnnouncementBlockView(block: $0.element) }
                    } else if !announcement.body.isEmpty {
                        Text(announcement.body).font(.body).lineSpacing(3).textSelection(.enabled)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 24).padding(.top, 32).padding(.bottom, 16)
            }
            VStack(spacing: 4) {
                Button(action: close) { Text("知道了").fontWeight(.semibold).frame(maxWidth: .infinity) }
                    .buttonStyle(.borderedProminent).controlSize(.large)
                if let link = announcement.link, let url = URL(string: link), url.scheme == "https" {
                    Link(destination: url) { Text("查看详情").frame(maxWidth: .infinity, minHeight: 44) }
                }
            }
            .padding(.horizontal, 24).padding(.vertical, 12)
        }
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
    }
}

private struct AnnouncementBlockView: View {
    let block: Announcement.Block

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            if let indent = block.indent, indent > 0 {
                Text(block.marker ?? "").foregroundStyle(Color.secondary).monospacedDigit()
                    .frame(minWidth: 18, alignment: .trailing).padding(.leading, CGFloat(indent - 1) * 22)
            }
            content
        }
        .foregroundStyle(block.quote == true ? Color.secondary : Color.primary)
        .padding(.leading, block.quote == true ? 14 : 0)
        .overlay(alignment: .leading) {
            if block.quote == true { Capsule().fill(Color.secondary.opacity(0.4)).frame(width: 3) }
        }
    }

    @ViewBuilder private var content: some View {
        switch block.kind {
        case "text":
            Text(block.styled).font(.body).lineSpacing(3).textSelection(.enabled)
        case "heading":
            Text(block.styled).font((block.level ?? 1) <= 2 ? .title3.weight(.semibold) : .headline)
                .padding(.top, 4).accessibilityAddTraits(.isHeader)
        case "code":
            ScrollView(.horizontal, showsIndicators: false) {
                Text(block.text ?? "").font(.footnote.monospaced()).textSelection(.enabled).padding(12)
            }
            .background(Color.secondary.opacity(0.12), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
        case "image":
            if let url = block.url.flatMap(URL.init(string:)) {
                AsyncImage(url: url) { phase in
                    if let image = phase.image {
                        image.resizable().scaledToFit()
                    } else {
                        RoundedRectangle(cornerRadius: 10, style: .continuous).fill(Color.secondary.opacity(0.12)).frame(height: 160)
                            .overlay {
                                if phase.error == nil { ProgressView() } else {
                                    Label(block.text.flatMap { $0.isEmpty ? nil : $0 } ?? "图片加载失败", systemImage: "photo")
                                        .font(.footnote).foregroundStyle(Color.secondary)
                                }
                            }
                    }
                }
                .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                .accessibilityLabel(block.text ?? "图片")
            }
        case "rule":
            Divider()
        default: // from a newer service
            EmptyView()
        }
    }
}

extension Announcement.Block {
    /// The runs as one text; a tap on a link in it opens the browser.
    var styled: AttributedString {
        var out = AttributedString()
        for run in runs ?? [] {
            var part = AttributedString(run.text)
            var looks: InlinePresentationIntent = []
            if run.bold == true { looks.insert(.stronglyEmphasized) }
            if run.italic == true { looks.insert(.emphasized) }
            if run.strike == true { looks.insert(.strikethrough) }
            if run.code == true { looks.insert(.code) }
            if !looks.isEmpty { part.inlinePresentationIntent = looks }
            if let url = run.url.flatMap(URL.init(string:)), ["https", "http", "mailto"].contains(url.scheme ?? "") { part.link = url }
            out += part
        }
        return out
    }
}
