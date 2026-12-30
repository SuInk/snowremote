import SwiftUI

@main
struct AnyRemoteApp: App {
    @StateObject private var model = AppModel()
    @StateObject private var inbox = AppLinkInbox.shared
    @StateObject private var announcements = AnnouncementsModel()
    @StateObject private var updates = AppStoreUpdates()
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @AppStorage("anonymousActivity") private var anonymousActivity = true
    @Environment(\.scenePhase) private var scenePhase

    var body: some Scene {
        WindowGroup {
            RootView()
                .environmentObject(model)
                .environmentObject(announcements)
                .environmentObject(updates)
                .onChange(of: scenePhase, initial: true) { _, phase in
                    if phase == .active { Task { await updates.check() } }
                }
                .task { await announcements.refresh() }
                .onChange(of: scenePhase == .active && anonymousActivity, initial: true) { _, enabled in
                    if enabled { model.core?.reportActivity(AppModel.accountService, version: MeView.version) }
                }
                .onOpenURL { url in
                    if url.isFileURL { // shared from another app: send it to the computer
                        model.incomingFiles = [url]
                        return
                    }
                    if let app = RemoteAppLink(url: url) { // one app of a computer, on its own
                        model.open(app: app)
                        return
                    }
                }
                .onReceive(inbox.$link.compactMap { $0 }) { link in
                    inbox.link = nil
                    model.open(app: link)
                }
                .onReceive(inbox.$chatHost.compactMap { $0 }) { host in
                    inbox.chatHost = nil
                    if model.connection.host.hostID == host {
                        model.streaming = nil
                        model.go(to: .chat)
                    } else if let computer = model.computers.mine.first(where: { $0.id == host }) {
                        model.streaming = nil
                        model.open(.chat, on: computer)
                    }
                }
                .onAppear { RecentApps.publishQuickActions(model.recentApps) }
                .onChange(of: scenePhase) { _, phase in
                    switch phase {
                    case .active:
                        model.becameActive()
                        Task { await announcements.refresh() }
                    case .background: model.wentToBackground()
                    default: break
                    }
                }
        }
    }
}

struct RootView: View {
    @EnvironmentObject private var model: AppModel

    @AppStorage(WorkspacePrefs.showWindowsKey) private var showWindows = true
    @AppStorage(WorkspacePrefs.showUrgentKey) private var showUrgent = true

    var body: some View {
        TabView(selection: $model.tab) {
            NavigationStack {
                ComputerList(embedded: true, title: say("电脑", "Computers"))
            }
                // Nothing on it is typed into: a keyboard going away on another tab must not leave
                // the page cut short, with a blank where the keyboard was.
                .ignoresSafeArea(.keyboard)
                .tabItem { Label(say("电脑", "Computers"), systemImage: "laptopcomputer") }
                .tag(AppModel.Tab.computers)
            WorkspaceView()
                .tabItem { Label(say("工作台", "Workspace"), systemImage: "square.grid.2x2") }
                .badge(showUrgent ? model.terminalsNeedingYou + (showWindows ? model.windowsNeedingYou : 0) : 0)
                .tag(AppModel.Tab.workspace)
            MeView()
                .tabItem { Label(say("设置", "Settings"), systemImage: "gearshape") }
                .badge(model.group?.request == nil ? 0 : 1)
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
        .sheet(isPresented: Binding(get: { model.incomingFiles != nil }, set: { if !$0 { model.incomingFiles = nil } })) {
            IncomingFilesView(files: model.incomingFiles ?? [])
        }
        .overlay(alignment: .top) {
            if let up = model.upload, model.streaming == nil {
                UploadCapsule(upload: up).padding(.top, 8)
            } else if let n = model.gotNotice, model.streaming == nil {
                Button {
                    model.gotNotice = nil
                    model.chatSheet = true
                } label: { ClipCapsule(text: n + " · 查看", symbol: "tray.and.arrow.down") }
                    .buttonStyle(.bouncy)
                    .padding(.top, 8)
            } else if let n = model.clipNotice, model.streaming == nil {
                ClipCapsule(text: n).padding(.top, 8)
            }
        }
        .animation(.spring(response: 0.35), value: model.upload != nil)
        .animation(.spring(response: 0.35), value: model.clipNotice)
        .animation(.spring(response: 0.35), value: model.gotNotice)
        .sheet(isPresented: Binding(get: { model.portForwardSheet && model.streaming == nil && !model.showComputers }, set: { model.portForwardSheet = $0 })) {
            PortForwardView()
        }
        .sheet(isPresented: Binding(get: { model.filesSheet && model.streaming == nil && !model.showComputers }, set: { model.filesSheet = $0 })) {
            RemoteFilesView()
        }
        .sheet(isPresented: Binding(get: { model.chatSheet && model.streaming == nil && !model.showComputers }, set: { model.chatSheet = $0 })) {
            ChatView(chat: model.chat)
        }
        .modelPrompts(when: !model.showComputers && !model.chatSheet && model.streaming == nil) // over a remote screen, StreamView shows it

    }
}
