import SwiftUI

@main
struct AnyRemoteApp: App {
    @StateObject private var model = AppModel()
    @StateObject private var uu = UURemoteService()
    @Environment(\.scenePhase) private var scenePhase

    var body: some Scene {
        WindowGroup {
            RootView()
                .environmentObject(model)
                .environmentObject(uu)
                .onOpenURL { url in
                    if !model.connect(link: url.absoluteString) {
                        model.alert = "这不是 AnyRemote 的配对链接"
                    }
                }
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
            WindowsView()
                .tabItem { Label("窗口", systemImage: "macwindow") }
                .badge(model.windowsNeedingYou) // only what wants you: a yes/no, or a finished task
                .tag(AppModel.Tab.windows)
            TerminalsView()
                .tabItem { Label("终端", systemImage: "apple.terminal") }
                .badge(model.terminalsNeedingYou)
                .tag(AppModel.Tab.terminals)
            ComputersView()
                .tabItem { Label("电脑", systemImage: "laptopcomputer") }
                .tag(AppModel.Tab.computers)
            MeView()
                .tabItem { Label("我的", systemImage: "person.crop.circle") }
                .tag(AppModel.Tab.me)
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
        .sheet(item: $model.pinPrompt) { prompt in
            PINPromptView(prompt: prompt)
        }
        .alert("提示", isPresented: Binding(get: { model.alert != nil }, set: { if !$0 { model.alert = nil } })) {
            Button("好", role: .cancel) {}
        } message: {
            Text(model.alert ?? "")
        }
    }
}
