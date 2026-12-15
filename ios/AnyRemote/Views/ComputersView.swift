import SwiftUI

/// The 电脑 panel: the connected computer, the account's computers that answer, the others found
/// nearby, the remembered ones that are offline, and SSH servers to add. Opened from the capsule atop 窗口 and 终端.
struct ComputersView: View {
    var body: some View {
        NavigationStack {
            ComputerList(embedded: false)
        }
        .presentationDetents([.fraction(0.75), .large])
        .presentationDragIndicator(.visible)
        .modelPrompts(when: true)
    }
}

/// The computers to pick from: in the 电脑 panel, and on 窗口 while no computer is picked.
struct ComputerList: View {
    @EnvironmentObject private var model: AppModel
    @EnvironmentObject private var uu: UURemoteService
    @State private var showOffline = false
    @State private var addingSSH = false
    /// Shown in a tab's page rather than the panel: no close button, the tab's title.
    var embedded: Bool
    /// The tab's title when embedded.
    var title = "窗口"

    var body: some View {
        Group {
            let lists = model.computers
            let active = model.connection.phase == .connected || model.connection.isConnecting
            let current = active ? model.connection.host.hostID : ""
            let all = (lists.mine + lists.nearbyOnly).filter { $0.id != current } // the current one has its own row
            let isNew = { (c: Computer) in c.saved == nil && !c.onAccount }
            // One list: the ones this phone knows first, then new ones nearby (their row says 配对).
            let online = all.filter { $0.reach != .offline && !isNew($0) } + all.filter { $0.reach != .offline && isNew($0) }
            let offline = all.filter { $0.reach == .offline }
                .sorted { ($0.saved?.lastConnected ?? .distantPast) > ($1.saved?.lastConnected ?? .distantPast) }
            // Names shown more than once get a short ID, to tell the computers apart.
            let names = Dictionary(grouping: all, by: \.name).filter { $0.value.count > 1 }.keys
            List {
                Section {
                    if active {
                        CurrentConnectionRow()
                    }
                    ForEach(online) { c in
                        ComputerRow(computer: c, showID: names.contains(c.name) || isNew(c))
                    }
                    if online.isEmpty, !active {
                        HStack(spacing: 8) {
                            ProgressView().controlSize(.small)
                            Text("正在查找电脑…").foregroundStyle(Color.secondary)
                        }
                    }
                } header: {
                    Text("我的设备")
                } footer: {
                    if !model.signedIn {
                        Button("登录账号，异地也能连，免配对码") {
                            model.showComputers = false
                            model.tab = .me
                        }
                        .font(.footnote)
                    }
                }

                UURemoteSection(account: uu.account)

                SSHServersSection(adding: $addingSSH)

                if !offline.isEmpty {
                    Section {
                        DisclosureGroup(isExpanded: $showOffline) {
                            ForEach(offline) { c in
                                ComputerRow(computer: c, showID: names.contains(c.name))
                            }
                        } label: {
                            Text("离线的电脑（\(offline.count) 台）").foregroundStyle(Color.secondary)
                        }
                    } footer: {
                        if showOffline { Text("左滑可以忘记不再用的电脑。") }
                    }
                }

                // A failure no row owns.
                if model.connection.phase == .failed, !model.connection.errorMessage.isEmpty,
                   !(lists.mine + lists.nearbyOnly).contains(where: { model.failure($0) != nil }) {
                    Section {
                        Label(model.connection.errorMessage, systemImage: "exclamationmark.triangle.fill")
                            .foregroundStyle(.orange)
                    }
                }
            }
            .navigationTitle(embedded ? title : "电脑")
            .navigationBarTitleDisplayMode(.inline)
            .refreshable {
                await model.refreshAccount()
                try? await Task.sleep(for: .milliseconds(600))
            }
            .toolbar {
                if !embedded {
                    ToolbarItem(placement: .cancellationAction) {
                        Button { model.showComputers = false } label: { Image(systemName: "xmark") }
                            .accessibilityLabel("关闭")
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Menu {
                        Button { addingSSH = true } label: { Label("添加 SSH 服务器", systemImage: "terminal") }
                    } label: {
                        Image(systemName: "plus")
                    }
                    .accessibilityLabel("添加 SSH 服务器")
                }
            }
            .sheet(isPresented: $addingSSH) {
                SSHHostEditor(host: SSHHost())
            }
        }
    }
}

/// The connected computer, marked; while connecting, a way to stop.
private struct CurrentConnectionRow: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        let s = model.connection
        HStack(spacing: 14) {
            Image(systemName: "laptopcomputer")
                .font(.title3)
                .foregroundStyle(.tint)
                .frame(width: 36, height: 28)
            VStack(alignment: .leading, spacing: 3) {
                Text(s.host.hostname.isEmpty ? "电脑" : s.host.hostname)
                    .font(.body.weight(.semibold))
                if s.phase == .connecting {
                    Text("正在连接…").font(.subheadline).foregroundStyle(Color.secondary)
                } else {
                    HStack(spacing: 6) {
                        Circle().fill(.green).frame(width: 7, height: 7)
                        Text(statusText(s)).font(.subheadline).foregroundStyle(Color.secondary)
                    }
                }
            }
            Spacer()
            if s.isConnecting {
                ProgressView()
                Button("取消") { model.disconnect() }
                    .buttonStyle(.borderless)
            } else {
                Image(systemName: "checkmark.circle.fill")
                    .font(.title3)
                    .foregroundStyle(.tint)
            }
        }
        .padding(.vertical, 4)
        .swipeActions {
            Button("断开", role: .destructive) { model.disconnect() }
        }
        .contextMenu {
            Button("刷新") { model.refreshState() }
            Button("断开", role: .destructive) { model.disconnect() }
        }
    }

    private func statusText(_ s: ConnectionState) -> String {
        var parts = ["已连接", model.route()]
        if let ms = model.rttMs { parts.append("\(ms) ms") }
        return parts.joined(separator: " · ")
    }
}

private struct ComputerRow: View {
    @EnvironmentObject private var model: AppModel
    let computer: Computer
    var showID = false

    private var isCurrent: Bool {
        model.connection.phase != .idle && model.connection.phase != .failed && model.connection.host.hostID == computer.id
    }

    var body: some View {
        Button {
            model.switchTo(computer)
        } label: {
            HStack(spacing: 14) {
                ZStack(alignment: .bottomTrailing) {
                    Image(systemName: computer.nearby.map { !$0.hasGUI } == true ? "server.rack" : "laptopcomputer")
                        .font(.title3)
                        .foregroundStyle(computer.reach == .offline ? Color.secondary : Color.accentColor)
                        .frame(width: 36, height: 28)
                    Circle()
                        .fill(dotColor)
                        .frame(width: 9, height: 9)
                        .overlay(Circle().stroke(Color(uiColor: .secondarySystemGroupedBackground), lineWidth: 2))
                        .offset(x: 2, y: 2)
                }
                VStack(alignment: .leading, spacing: 3) {
                    HStack(spacing: 6) {
                        Text(computer.name).font(.body.weight(.medium)).foregroundStyle(Color.primary).lineLimit(1)
                        if showID {
                            Text(String(computer.id.prefix(4)).uppercased())
                                .font(.caption2.monospaced().weight(.semibold))
                                .foregroundStyle(Color.secondary)
                                .padding(.horizontal, 5).padding(.vertical, 1)
                                .background(Color.secondary.opacity(0.15), in: Capsule())
                        }
                    }
                    if let failed = model.failure(computer) {
                        Text(failed).font(.subheadline).foregroundStyle(.red).lineLimit(2)
                    } else {
                        Text(subtitle).font(.subheadline).foregroundStyle(Color.secondary).lineLimit(1)
                    }
                }
                Spacer(minLength: 0)
                if isCurrent {
                    Image(systemName: "checkmark").foregroundStyle(.tint)
                } else if isNew {
                    Text("配对")
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(.white)
                        .padding(.horizontal, 14)
                        .frame(height: 30)
                        .background(Color.accentColor, in: Capsule())
                }
            }
        }
        .disabled(isCurrent)
        .swipeActions {
            if computer.saved != nil {
                Button("忘记", role: .destructive) { model.forget(computer) }
            }
        }
    }

    private var isNew: Bool {
        computer.saved == nil && !computer.onAccount && computer.reach != .offline
    }

    private var dotColor: Color {
        switch computer.reach {
        case .lan: return .green
        case .tailscale: return .teal
        case .relay: return .purple
        case .uu: return .orange
        case .gateway: return .blue
        case .offline: return Color(uiColor: .systemGray3)
        }
    }

    private var subtitle: String {
        var parts: [String] = []
        switch computer.reach {
        case .lan: parts.append("局域网")
        case .tailscale: parts.append("Tailscale")
        case .relay: parts.append("经 \(computer.nearby?.via ?? "其他电脑") 转接")
        case .uu: parts.append("经 UU 远程")
        case .gateway: parts.append("经网关")
        case .offline:
            if let s = computer.saved {
                parts.append("上次连接 " + s.lastConnected.formatted(.relative(presentation: .named)))
            } else {
                parts.append("离线")
            }
        }
        if computer.saved == nil, !computer.onAccount, computer.reach != .offline {
            parts.append("不在你的账号里")
        } else if computer.onAccount {
            parts.append("同一账号")
        }
        if let n = computer.nearby, !n.hasGUI { parts.append("仅终端") }
        return parts.joined(separator: " · ")
    }
}
