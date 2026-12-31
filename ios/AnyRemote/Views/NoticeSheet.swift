import SwiftUI
import MarketplaceKit

/// What the phone has to say, in a panel from the bottom: every notice with nothing to choose looks
/// like this, and a computer that couldn't be connected to (FailureSheet) the same.
struct NoticeSheet: View {
    @Environment(\.dismiss) private var dismiss
    var title = ""
    var text = ""
    @State private var height: CGFloat = 200

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                if !title.isEmpty { Text(title).font(.title2.weight(.bold)) }
                if !text.isEmpty { Text(text).padding(.top, title.isEmpty ? 0 : 14) }
                Button { dismiss() } label: {
                    Text(say("好", "OK")).font(.headline).frame(maxWidth: .infinity, minHeight: 40)
                }
                .buttonStyle(.borderedProminent)
                .padding(.top, 24)
            }
            .modifier(PanelContent(height: $height))
        }
        .modifier(BottomPanel(height: height))
    }
}

private struct DesktopDownloadLink: View {
    var body: some View {
        Link(destination: URL(string: "https://snowremote.com/#download")!) {
            Label(say("前往官网下载电脑端", "Download the desktop app"), systemImage: "arrow.up.right.square")
        }
    }
}

private struct ClientUpdateLink: View {
    @State private var url: URL?

    var body: some View {
        VStack(alignment: .leading) {
            if let url {
                let title = url == AppStoreRelease.downloadURL ? say("前往官网下载", "Visit the download page")
                    : url == AppStoreRelease.storeURL ? say("前往 App Store 更新", "Update in the App Store")
                    : say("打开 TestFlight", "Open TestFlight")
                Link(title, destination: url)
            }
        }
        .task {
            let channel = try? await AppDistributor.current
            url = AppStoreRelease.updateURL(for: channel, bundleID: Bundle.main.bundleIdentifier)
        }
    }
}

/// Address entry already has a sheet open. Show the same guidance here.
struct AddressConnectionFailure: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        let failure = ConnectFailure(model.connection, signedOut: model.signedOut, onTailscale: model.onTailscale)
        if failure.offerDesktopUpdate || failure.offerClientUpdate {
            VStack(alignment: .leading, spacing: 6) {
                Text(failure.reason).foregroundStyle(.red)
                if !failure.tip.isEmpty { Text(failure.tip) }
                if failure.offerDesktopUpdate { DesktopDownloadLink() }
                if failure.offerClientUpdate { ClientUpdateLink() }
            }
        } else {
            Text(model.connection.errorMessage).foregroundStyle(.red)
        }
    }
}

/// Why a computer couldn't be connected to, what to do about it, and 重新连接.
struct FailureSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let name: String
    let failure: ConnectFailure
    /// What it was wanted for: 没能打开「…」.
    var note = ""
    let retry: () -> Void
    @State private var feedback = false
    @State private var manualAdd = false
    @State private var height: CGFloat = 320

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 6) {
                    Circle().fill(Color.orange).frame(width: 8, height: 8)
                    Text(failure.label).font(.subheadline.weight(.semibold)).foregroundStyle(.secondary)
                }
                if !name.isEmpty { Text(name).font(.title2.weight(.bold)).padding(.top, 4) }
                if !note.isEmpty { Text(note).padding(.top, 14) }
                if !failure.reason.isEmpty { Text(failure.reason).padding(.top, note.isEmpty ? 14 : 8) }
                if !failure.tip.isEmpty {
                    Text(failure.tip).font(.subheadline).foregroundStyle(.secondary).padding(.top, 8)
                }
                if failure.offerDesktopUpdate {
                    DesktopDownloadLink().font(.subheadline.weight(.semibold)).padding(.top, 12)
                }
                if failure.offerClientUpdate {
                    ClientUpdateLink().font(.subheadline.weight(.semibold)).padding(.top, 12)
                }
                if failure.offerSignIn {
                    Button {
                        dismiss()
                        model.openAccountFromPrompt()
                    } label: {
                        let acctTitle = model.signedIn
                            ? say("查看当前账号（\(model.accountName)）", "Account (\(model.accountName))")
                            : say("登录 SnowRemote 账号", "Sign in to SnowRemote")
                        Text(acctTitle).font(.headline).lineLimit(1).frame(maxWidth: .infinity, minHeight: 40)
                    }
                    .buttonStyle(.borderedProminent)
                    .padding(.top, 24)
                    Button { dismiss(); retry() } label: {
                        Text(say("重新连接", "Reconnect")).font(.headline).frame(maxWidth: .infinity, minHeight: 40)
                    }
                    .buttonStyle(.bordered)
                    .padding(.top, 10)
                } else {
                    Button { dismiss(); retry() } label: {
                        Text(say("重新连接", "Reconnect")).font(.headline).frame(maxWidth: .infinity, minHeight: 40)
                    }
                    .buttonStyle(.borderedProminent)
                    .padding(.top, 24)
                }
                if failure.offerTailscale, !model.tailnet.running {
                    Button {
                        dismiss()
                        model.tailnetLogin()
                    } label: {
                        Text(say("启用内置 Tailscale", "Enable built-in Tailscale")).font(.headline).frame(maxWidth: .infinity, minHeight: 40)
                    }
                    .buttonStyle(.bordered)
                    .padding(.top, 10)
                }
                if failure.offerManualAddress {
                    Button {
                        manualAdd = true
                    } label: {
                        Text(say("手动输入 IP 连接", "Connect by IP manually")).font(.headline).frame(maxWidth: .infinity, minHeight: 40)
                    }
                    .buttonStyle(.bordered)
                    .padding(.top, 10)
                }
                if failure.offerFeedback {
                    FeedbackLink { feedback = true }.frame(maxWidth: .infinity).padding(.top, 8)
                }
            }
            .modifier(PanelContent(height: $height))
        }
        .modifier(BottomPanel(height: height))
        .onChange(of: model.grouped) { _, signedIn in
            if signedIn { dismiss() }
        }
        .onChange(of: model.connection.phase) { _, p in
            if p == .connected { dismiss() }
        }
        .sheet(isPresented: $manualAdd) {
            var host = SSHHost()
            let _ = { host.name = name }()
            SSHHostEditor(host: host, allowSnowRemote: true)
        }
        .connectFeedback($feedback, "连不上电脑。")
    }
}

/// The computer is asking its person whether to let this phone in: the digits both show, and nothing
/// else to do on the phone. Pulled down, the digits are still on the computer's card.
struct AskingSheet: View {
    @EnvironmentObject private var model: AppModel
    @State private var height: CGFloat = 320

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                Text(say("在电脑上点「允许」", "Click Allow on the computer")).font(.title2.weight(.bold))
                Text(say("请先核对两端显示的数字是否一致，无需输入。", "Check that the digits match on both devices. No typing is needed.")).foregroundStyle(.secondary).padding(.top, 8)
                Text(model.connection.approvalCode.isEmpty ? "······" : model.connection.approvalCode)
                    .font(.system(size: 44, weight: .semibold).monospacedDigit())
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 24)
                DisclosureGroup(say("电脑上没有弹窗？", "No prompt on the computer?")) {
                    VStack(alignment: .leading, spacing: 8) {
                        Text(say("先解锁电脑，打开 SnowRemote。若仍没有弹窗，请更新电脑端再重新连接。", "Unlock the computer and open SnowRemote. If the prompt still doesn’t appear, update SnowRemote on the computer and reconnect."))
                        DesktopDownloadLink()
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.top, 6)
                }
                .font(.subheadline)
                .padding(.bottom, 16)
                Button { model.asking = false; model.disconnect() } label: {
                    Text(say("取消连接", "Cancel")).font(.headline).frame(maxWidth: .infinity, minHeight: 40)
                }
                .buttonStyle(.bordered)
            }
            .modifier(PanelContent(height: $height))
        }
        .modifier(BottomPanel(height: height))
    }
}

/// A computer that couldn't be connected to for something wanted there, and trying that again.
struct ConnectPrompt: Identifiable {
    let id = UUID()
    let name: String
    let failure: ConnectFailure
    let note: String
    let retry: () -> Void
}

/// What a panel holds: as tall as it needs, which is told to `height`.
private struct PanelContent: ViewModifier {
    @Binding var height: CGFloat

    func body(content: Content) -> some View {
        content
            .frame(maxWidth: .infinity, alignment: .leading)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, 24)
            .padding(.top, 32)
            .padding(.bottom, 16)
            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
    }
}

private struct BottomPanel: ViewModifier {
    let height: CGFloat

    func body(content: Content) -> some View {
        content
            .scrollBounceBehavior(.basedOnSize)
            .presentationDetents([.height(height)])
            .presentationDragIndicator(.visible)
    }
}

extension View {
    /// A notice while there is `text`.
    func noticeSheet(_ title: String = "", text: Binding<String?>) -> some View {
        sheet(item: Binding(get: { text.wrappedValue.map(Notice.init) }, set: { if $0 == nil { text.wrappedValue = nil } })) {
            NoticeSheet(title: title, text: $0.text)
        }
    }

    /// What the model has to say, from whichever view is on top: the 电脑 panel while it is up (a view
    /// under a sheet can't present), the tabs otherwise.
    func modelPrompts(when active: Bool) -> some View {
        modifier(ModelPrompts(active: active))
    }
}

private struct Notice: Identifiable {
    let text: String
    var id: String { text }
}

private struct ModelPrompts: ViewModifier {
    @EnvironmentObject private var model: AppModel
    let active: Bool

    /// One panel at a time: the computer first.
    private enum Prompt: Identifiable {
        case asking, failure(ConnectPrompt), notice(String)
        var id: String {
            switch self {
            case .asking: "asking"
            case .failure(let p): p.id.uuidString
            case .notice(let t): t
            }
        }
    }

    private var prompt: Prompt? {
        guard active else { return nil }
        if model.asking { return .asking }
        if let p = model.connectPrompt { return .failure(p) }
        return model.alert.map(Prompt.notice)
    }

    func body(content: Content) -> some View {
        content.sheet(item: Binding(get: { prompt }, set: { if $0 == nil { clear() } })) { p in
            switch p {
            case .asking: AskingSheet()
            case .failure(let f): FailureSheet(name: f.name, failure: f.failure, note: f.note, retry: f.retry)
            case .notice(let t): NoticeSheet(text: t)
            }
        }
        .modifier(PickedServer(active: active))
    }

    /// Only what was shown: no longer the view on top, it is the other one's to show.
    private func clear() {
        guard active else { return }
        if model.asking { model.asking = false } else if model.connectPrompt != nil { model.connectPrompt = nil } else { model.alert = nil }
    }
}
