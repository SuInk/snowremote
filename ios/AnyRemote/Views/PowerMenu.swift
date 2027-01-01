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
        case .sleep: "进入睡眠后需唤醒电脑才能重新连接。"
        case .restart: "若有未保存的文稿，系统可能会暂停重启并等待确认。需开启「开机时打开」才能在重启后自动恢复可连状态。"
        case .shutdown: "关机后若未配置远程唤醒，需在电脑旁手动开机才能再次连接。"
        case .logout: "若有未保存的文稿，系统可能会暂停注销并等待确认。"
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
            CardSubmenu(title: "电源", symbol: "power") {
                ForEach(actions) { a in
                    Button(role: a.confirm != nil ? .destructive : nil) {
                        pick { if a.confirm != nil { confirming = a } else { model.power(a) } }
                    } label: { Label(a.title, systemImage: a.symbol) }
                }
            }
        }
    }
}

extension View {
    /// The confirmation for a PowerMenu action that ends the connection.
    func powerConfirmation(_ confirming: Binding<PowerAction?>, host: String, model: AppModel) -> some View {
        alert(confirming.wrappedValue.map { "确定要将「\(host)」\($0.title)吗？" } ?? "",
                           isPresented: Binding(get: { confirming.wrappedValue != nil }, set: { if !$0 { confirming.wrappedValue = nil } }),
                           presenting: confirming.wrappedValue) { a in
            Button(a.title, role: .destructive) { model.power(a) }
            Button("取消", role: .cancel) {}
        } message: { a in
            Text(a.confirm ?? "")
        }
    }
}
