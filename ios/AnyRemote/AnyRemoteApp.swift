import SwiftUI

@main
struct AnyRemoteApp: App {
    @StateObject private var model = AppModel()
    @Environment(\.scenePhase) private var scenePhase

    var body: some Scene {
        WindowGroup {
            RootView()
                .environmentObject(model)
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

    var body: some View {
        TabView(selection: $model.tab) {
            WindowsView()
                .tabItem { Label("窗口", systemImage: "macwindow") }
                .badge(model.snapshot?.openWindowCount ?? 0)
                .tag(AppModel.Tab.windows)
            TerminalsView()
                .tabItem { Label("终端", systemImage: "apple.terminal") }
                .badge(model.snapshot?.sessions.count ?? 0)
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
