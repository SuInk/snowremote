import SwiftUI

@main
struct AnyRemoteApp: App {
    @StateObject private var model = AppModel()
    @StateObject private var uu = UURemoteService()
    @StateObject private var inbox = AppLinkInbox.shared
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @Environment(\.scenePhase) private var scenePhase

    var body: some Scene {
        WindowGroup {
            RootView()
                .environmentObject(model)
                .environmentObject(uu)
                .onOpenURL { url in
                    if url.isFileURL { // shared from another app: send it to the computer
                        model.incomingFiles = [url]
                        return
                    }
                    if url.scheme == "anyremote", url.host == "auth" { // the email pages' 打开 AnyRemote
                        if url.path.hasPrefix("/email") { model.openedEmailLink() }
                        return
                    }
                    if let app = RemoteAppLink(url: url) { // one app of a computer, on its own
                        model.open(app: app)
                        return
                    }
                    if !model.connect(link: url.absoluteString) {
                        model.alert = "这不是 AnyRemote 的配对链接"
                    }
                }
                .onReceive(inbox.$link.compactMap { $0 }) { link in
                    inbox.link = nil
                    model.open(app: link)
                }
                .onAppear { RecentApps.publishQuickActions(model.recentApps) }
                .onReceive(uu.$anyRemoteHosts) { model.uuNearby = $0 }
                .onChange(of: scenePhase) { _, phase in
                    switch phase {
                    case .active: model.becameActive()
                    case .background: model.wentToBackground()
                    default: break
                    }
                }
        }
    }
}

struct RootView: View {
    @EnvironmentObject private var model: AppModel
    @EnvironmentObject private var uu: UURemoteService

    var body: some View {
        TabView(selection: $model.tab) {
            NavigationStack {
                ComputerList(embedded: true, title: "电脑")
            }
                .tabItem { Label("电脑", systemImage: "laptopcomputer") }
                .tag(AppModel.Tab.computers)
            WindowsView()
                .tabItem { Label("窗口", systemImage: "macwindow") }
                .badge(model.windowsNeedingYou) // only what wants you: a yes/no, or a finished task
                .tag(AppModel.Tab.windows)
            TerminalsView()
                .tabItem { Label("终端", systemImage: "apple.terminal") }
                .badge(model.terminalsNeedingYou)
                .tag(AppModel.Tab.terminals)
            MeView()
                .tabItem { Label("设置", systemImage: "gearshape") }
                .badge(model.approvals.count)
                .tag(AppModel.Tab.me)
        }
        // The computers: a panel over whichever tab, from the capsule atop 窗口 and 终端.
        .sheet(isPresented: $model.showComputers) {
            ComputersView()
        }
        // Presented while any window is shown; switching windows swaps what's inside instead of
        // closing and opening the cover again.
        .fullScreenCover(isPresented: Binding(get: { model.streaming != nil }, set: { if !$0 { model.streaming = nil } })) {
            if let target = model.streaming {
                StreamView(target: target, model: model)
                    .id(target.id)
                    .environmentObject(model)
            }
        }
        .sheet(isPresented: Binding(get: { model.unlockSheet && model.streaming == nil }, set: { model.unlockSheet = $0 })) {
            UnlockSheet()
        }
        .fullScreenCover(item: $uu.desktop) { target in
            UUDesktopView(target: target, connections: uu.connections)
        }
        .sheet(isPresented: Binding(get: { model.incomingFiles != nil }, set: { if !$0 { model.incomingFiles = nil } })) {
            IncomingFilesView(files: model.incomingFiles ?? [])
        }
        .overlay(alignment: .top) {
            if let up = model.upload, model.streaming == nil {
                UploadCapsule(upload: up).padding(.top, 8)
            }
        }
        .animation(.spring(response: 0.35), value: model.upload)
        .sheet(isPresented: Binding(get: { model.portForwardSheet && model.streaming == nil && !model.showComputers }, set: { model.portForwardSheet = $0 })) {
            PortForwardView()
        }
        .modelPrompts(when: !model.showComputers)
        .sheet(item: Binding(get: { model.recoveryToShow.map { RecoveryCode(code: $0) } }, set: { if $0 == nil { model.recoveryToShow = nil } })) { r in
            RecoveryCodeSheet(code: r.code)
        }
        .modifier(ApprovalAlert())
    }
}

private struct RecoveryCode: Identifiable {
    let code: String
    var id: String { code }
}

extension View {
    /// The pairing-code sheet and the alert, from whichever view is on top: the 电脑 panel while it is
    /// up (a view under a sheet can't present), the tabs otherwise.
    func modelPrompts(when active: Bool) -> some View {
        modifier(ModelPrompts(active: active))
    }
}

private struct ModelPrompts: ViewModifier {
    @EnvironmentObject private var model: AppModel
    let active: Bool

    func body(content: Content) -> some View {
        content
            .sheet(item: Binding(get: { active ? model.pinPrompt : nil }, set: { model.pinPrompt = $0 })) { prompt in
                PINPromptView(prompt: prompt)
            }
            .sheet(isPresented: Binding(get: { active && model.connection.phase == .approval && model.pinPrompt == nil },
                                        set: { if !$0, model.connection.phase == .approval { model.disconnect() } })) {
                ApprovalWaitView()
            }
            .alert("提示", isPresented: Binding(get: { active && model.alert != nil }, set: { if !$0 { model.alert = nil } })) {
                Button("好", role: .cancel) {}
            } message: {
                Text(model.alert ?? "")
            }
    }
}

/// Waiting for the computer's person to click 允许, with the digits both screens show.
private struct ApprovalWaitView: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        let s = model.connection
        VStack(spacing: 18) {
            Image(systemName: "laptopcomputer.and.iphone")
                .font(.system(size: 44))
                .foregroundStyle(.tint)
                .padding(.top, 28)
            Text("请在\(s.host.hostname.isEmpty ? "电脑" : s.host.hostname)上点「允许」")
                .font(.title3.weight(.semibold))
                .multilineTextAlignment(.center)
            Text(s.approvalCode)
                .font(.system(size: 40, weight: .bold, design: .monospaced))
                .tracking(6)
            Text("电脑上会显示同样的数字。一样就说明连接没有被人从中间截获。")
                .font(.subheadline)
                .foregroundStyle(Color.secondary)
                .multilineTextAlignment(.center)
            ProgressView()
            Spacer()
            HStack(spacing: 12) {
                Button("取消") { model.disconnect() }
                    .frame(maxWidth: .infinity)
                Button("改用配对码") { model.usePairingCode() }
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.bordered)
            .controlSize(.large)
        }
        .padding(.horizontal, 24)
        .padding(.bottom, 12)
        .presentationDetents([.medium])
        .interactiveDismissDisabled(false)
    }
}
