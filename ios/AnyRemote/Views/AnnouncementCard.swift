import SwiftUI

/// The newest announcement, atop the computers, until closed.
struct AnnouncementCard: View {
    @EnvironmentObject private var model: AnnouncementsModel
    let announcement: Announcement

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "megaphone.fill").font(.footnote).foregroundStyle(Color.accentColor).padding(.top, 2)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 4) {
                Text(announcement.title).font(.subheadline.weight(.semibold))
                if !announcement.body.isEmpty {
                    Text(announcement.body).font(.footnote).foregroundStyle(Color.secondary)
                }
                if let link = announcement.link, let url = URL(string: link), url.scheme == "https" {
                    Link("查看详情", destination: url).font(.footnote.weight(.medium)).buttonStyle(.borderless).padding(.top, 2)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Button { withAnimation { model.close(announcement) } } label: {
                Image(systemName: "xmark").font(.caption.weight(.semibold)).foregroundStyle(Color.secondary)
                    .frame(width: 32, height: 32).contentShape(Rectangle())
            }
            .buttonStyle(.borderless)
            .accessibilityLabel("关闭公告")
        }
        .padding(.leading, 14).padding(.vertical, 10).padding(.trailing, 4)
        .background(Color.accentColor.opacity(0.1), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
    }
}
