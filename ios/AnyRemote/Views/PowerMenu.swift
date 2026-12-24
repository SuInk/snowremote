import SwiftUI

/// 电源: what the phone can ask the computer to do with its power.
enum PowerAction: String, CaseIterable, Identifiable {
    case lock, displaySleep = "display_sleep", sleep, restart, shutdown, logout
    var id: String { rawValue }

    var title: String {
        switch self {
        case .lock: "锁屏"
        case .displaySleep: "关闭屏幕"
        case .sleep: "睡眠"
        case .restart: "重新启动"
        case .shutdown: "关机"
        case .logout: "注销"
        }
    }

    var symbol: String {
        switch self {
        case .lock: "lock"
        case .displaySleep: "display"
        case .sleep: "moon"
        case .restart: "arrow.clockwise"
        case .shutdown: "power"
        case .logout: "rectangle.portrait.and.arrow.right"
        }
    }

    /// Asked about first: the connection ends, and the computer may not come back by itself.
    var confirm: String? {
        switch self {
        case .lock, .displaySleep: nil
        case .sleep: "睡眠后要等电脑被唤醒才能再连上。"
        case .restart: "未存的文稿可能会让电脑停下来问。重启后要 AnyRemote 开机时打开，才能再连上。"
        case .shutdown: "关机后就连不上了，要有人在电脑旁开机。"
        case .logout: "未存的文稿可能会让电脑停下来问。"
        }
    }
}

extension AppModel {
    /// Asks the connected computer for a power action; problems come up as the alert.
    func power(_ action: PowerAction) {
        guard let core else { return }
        Task {
            let err: String? = await Task.detached {
                do { try core.power(action.rawValue); return nil } catch { return error.localizedDescription }
            }.value
            if let err { alert = "\(action.title)失败：\(err)" }
        }
    }
}

/// The 电源 submenu, for the computer's menus. Actions that end the connection are confirmed.
struct PowerMenu: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.menuPick) private var pick
    let host: HostInfo
    @Binding var confirming: PowerAction?

    var body: some View {
        let actions = PowerAction.allCases.filter { host.power.contains($0.rawValue) }
        if !actions.isEmpty {
            Menu {
                ForEach(actions) { a in
                    Button(role: a.confirm != nil ? .destructive : nil) {
                        pick { if a.confirm != nil { confirming = a } else { model.power(a) } }
                    } label: { Label(a.title, systemImage: a.symbol) }
                }
            } label: { Label("电源", systemImage: "power") }
        }
    }
}

extension View {
    /// The confirmation for a PowerMenu action that ends the connection.
    func powerConfirmation(_ confirming: Binding<PowerAction?>, host: String, model: AppModel) -> some View {
        confirmationDialog(confirming.wrappedValue.map { "让「\(host)」\($0.title)？" } ?? "",
                           isPresented: Binding(get: { confirming.wrappedValue != nil }, set: { if !$0 { confirming.wrappedValue = nil } }),
                           titleVisibility: .visible, presenting: confirming.wrappedValue) { a in
            Button(a.title, role: .destructive) { model.power(a) }
            Button("取消", role: .cancel) {}
        } message: { a in
            Text(a.confirm ?? "")
        }
    }
}
