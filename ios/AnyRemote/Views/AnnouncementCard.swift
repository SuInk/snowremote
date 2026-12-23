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
                    Image(systemName: "megaphone.fill").font(.footnote).foregroundStyle(Color.accentColor)
                        .frame(width: 32, height: 32)
                        .background(Color.accentColor.opacity(0.18), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                        .accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(announcement.title).font(.subheadline.weight(.semibold)).foregroundStyle(Color.primary)
                        if !announcement.body.isEmpty {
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

/// An announcement in full. 知道了 closes it for good; swiped away, its card stays.
private struct AnnouncementSheet: View {
    let announcement: Announcement
    let close: () -> Void

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                Text(announcement.title).font(.title3.weight(.semibold)).accessibilityAddTraits(.isHeader)
                if !announcement.body.isEmpty {
                    Text(announcement.body).font(.body).lineSpacing(3).textSelection(.enabled)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 24).padding(.top, 32).padding(.bottom, 16)
        }
        .safeAreaInset(edge: .bottom) {
            VStack(spacing: 4) {
                Button(action: close) { Text("知道了").fontWeight(.semibold).frame(maxWidth: .infinity) }
                    .buttonStyle(.borderedProminent).controlSize(.large)
                if let link = announcement.link, let url = URL(string: link), url.scheme == "https" {
                    Link(destination: url) { Text("查看详情").frame(maxWidth: .infinity, minHeight: 44) }
                }
            }
            .padding(.horizontal, 24).padding(.bottom, 8)
        }
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
    }
}
