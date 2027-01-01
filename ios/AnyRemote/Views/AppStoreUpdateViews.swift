import SwiftUI

struct TestFlightMigrationCard: View {
    @EnvironmentObject private var updates: AppStoreUpdates
    let invite: URL

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Label(say("请前往官网下载 SnowRemote", "Get SnowRemote from the website"), systemImage: "airplane")
                .font(.subheadline.weight(.semibold))
            Text(say("请从官网安装 SnowRemote。新版会单独安装，不会自动删除旧版。确认新版能连接电脑后，请手动删除旧版 AnyRemote，保留 SnowRemote。",
                     "SnowRemote installs separately and leaves the old app in place. Once you can connect to your computer with SnowRemote, delete the old AnyRemote app and keep SnowRemote."))
                .font(.footnote).foregroundStyle(.secondary)
            HStack {
                Link(say("前往官网下载", "Visit the download page"), destination: AppStoreRelease.downloadURL)
                Spacer()
                Button(say("不再提醒", "Dismiss")) { updates.dismissMigration(invite) }
                    .foregroundStyle(.secondary)
            }
            .font(.subheadline).buttonStyle(.borderless).frame(minHeight: 44)
        }
        .padding(12)
        .deviceCard()
    }
}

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
        if case .migrate = updates.status {
            Link(say("前往官网单独安装新版 SnowRemote", "Install the new SnowRemote from the website"), destination: AppStoreRelease.downloadURL)
        }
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
        if requested, !updates.checking, updates.refreshFailed, updates.status != .failed {
            Text(say("暂时无法刷新，显示上次查到的更新。", "Couldn’t refresh. Showing the last known update.")).font(.footnote).foregroundStyle(.secondary)
        } else if requested, !updates.checking, let message {
            Text(message).font(.footnote).foregroundStyle(.secondary)
            if updates.status == .noBeta, Bundle.main.bundleIdentifier == AppStoreRelease.legacyBundle {
                Link(say("打开 TestFlight", "Open TestFlight"), destination: AppStoreRelease.testFlightURL)
            }
        }
    }

    private var message: String? {
        switch updates.status {
        case .unlisted:
            say("当前地区的 App Store 暂无正式版。",
                "No public release in your App Store region yet.")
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
