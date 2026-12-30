import SwiftUI

struct AppStoreUpdateCard: View {
    @EnvironmentObject private var updates: AppStoreUpdates
    let release: AppStoreRelease

    private var title: String {
        switch release.destination {
        case .testFlight: say("测试版 \(release.displayVersion)", "Beta \(release.displayVersion)")
        case .appStore: say("SnowRemote \(release.version) 已发布", "SnowRemote \(release.version) is available")
        }
    }

    var body: some View {
        HStack(spacing: 0) {
            Link(destination: release.url) {
                HStack(spacing: 12) {
                    Image(systemName: "arrow.down.circle.fill")
                        .font(.title2).frame(width: 32).accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(title)
                            .font(.subheadline.weight(.semibold)).foregroundStyle(Color.primary)
                        Text(say("前往 \(release.channel) 更新", "Update via \(release.channel)")).font(.footnote)
                    }
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .padding(.leading, 12).padding(.vertical, 10).contentShape(Rectangle())
            }
            Button { withAnimation { updates.skip(release) } } label: {
                Text(say("跳过此版", "Skip version"))
                    .font(.footnote).foregroundStyle(Color.secondary)
                    .padding(.horizontal, 12).frame(minHeight: 44).contentShape(Rectangle())
            }
        }
        .buttonStyle(.borderless)
        .deviceCard()
    }
}

struct AppStoreUpdateRow: View {
    @EnvironmentObject private var updates: AppStoreUpdates
    @State private var requested = false

    var body: some View {
        if case .available(let app) = updates.status {
            Link(destination: app.url) {
                Label(say("前往 \(app.channel) 更新至 \(app.displayVersion)", "Update to \(app.displayVersion) via \(app.channel)"),
                      systemImage: "arrow.up.right.square")
            }
        }
        Button {
            requested = true
            Task { await updates.check(manual: true) }
        } label: {
            HStack {
                Label(say("检查更新", "Check for Updates"), systemImage: "arrow.clockwise")
                Spacer()
                if updates.checking { ProgressView() }
            }
        }
        .disabled(updates.checking)
        if requested, !updates.checking, let message {
            Text(message).font(.footnote).foregroundStyle(.secondary)
            if updates.status == .noBeta {
                Link(say("打开 TestFlight", "Open TestFlight"), destination: AppStoreRelease.testFlightURL)
            }
        }
    }

    private var message: String? {
        switch updates.status {
        case .unlisted:
            say("当前地区的 App Store 暂无正式版。测试版请在 TestFlight 中检查更新。",
                "No public release in your App Store region yet. Check TestFlight for beta updates.")
        case .noBeta:
            say("暂无新测试版提醒，可在 TestFlight 中查看可用构建。", "No beta update announced. Check TestFlight for available builds.")
        case .current:
            say("暂无可用更新。", "No updates available.")
        case .incompatible:
            say("新版需要更高的系统版本。", "The update requires a newer system version.")
        case .failed:
            say("暂时无法检查更新，请稍后重试。", "Unable to check for updates. Try again later.")
        default:
            nil
        }
    }
}
