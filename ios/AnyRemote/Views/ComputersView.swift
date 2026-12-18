import SwiftUI

/// The 电脑 panel: the connected computer, the computers found on the LAN and the tailnet, the
/// remembered ones that are offline, and SSH servers to add. Opened from the capsule atop 窗口 and 终端.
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

/// The computers to pick from: in the 电脑 panel, and on 窗口 while no computer is picked. Before
/// the built-in Tailscale node is on a tailnet, the welcome that signs in to it instead.
struct ComputerList: View {
    @EnvironmentObject private var model: AppModel
    @State private var showOffline = false
    @State private var addingSSH = false
    /// Shown in a tab's page rather than the panel: no close button, the tab's title.
    var embedded: Bool
    /// The tab's title when embedded.
    var title = "窗口"

    var body: some View {
        let live = model.connection.phase == .connected || model.connection.isConnecting
        if model.tailnetNeedsLogin, !live {
            TailnetWelcome()
                .navigationTitle(embedded ? title : "电脑")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    if !embedded {
                        ToolbarItem(placement: .cancellationAction) {
                            Button { model.showComputers = false } label: { Image(systemName: "xmark") }
                                .accessibilityLabel("关闭")
                        }
                    }
                }
        } else {
            list
        }
    }

    private var list: some View {
        Group {
            let lists = model.computers
            let active = model.connection.phase == .connected || model.connection.isConnecting
            let current = active ? model.connection.host.hostID : ""
            let all = (lists.mine + lists.nearbyOnly).filter { $0.id != current } // the current one has its own row
            // One list: the ones this phone connected to before first, then new ones.
            let online = all.filter { $0.reach != .offline && $0.saved != nil } + all.filter { $0.reach != .offline && $0.saved == nil }
            let offline = all.filter { $0.reach == .offline }
                .sorted { ($0.saved?.lastConnected ?? .distantPast) > ($1.saved?.lastConnected ?? .distantPast) }
            // Names shown more than once get a short ID, to tell the computers apart.
            let names = Dictionary(grouping: all, by: \.name).filter { $0.value.count > 1 }.keys
            List {
                Section {
                    if active {
                        CurrentConnectionRow()
                        if model.connection.phase == .connected, let agent = model.snapshot?.agent, agent.available {
                            AgentScreenRow(agent: agent)
                        }
                    }
                    ForEach(online) { c in
                        ComputerRow(computer: c, showID: names.contains(c.name))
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
                    // 只有真在启动时才说「正在启动」；没登录、关着或出错时说清楚，免得一直挂着像很慢。
                    switch model.tailnet.state {
                    case "running":
                        EmptyView()
                    case "starting":
                        Text("Tailscale 正在启动，同一账号里的电脑稍后出现。")
                    case "needs_login":
                        Text("现在只找同一个 Wi-Fi 里的电脑。在「设置」里登录 Tailscale 后，人在外面也能连。")
                    case "error":
                        Text("Tailscale 没连上，现在只找同一个 Wi-Fi 里的电脑。")
                    default:
                        Text("内置 Tailscale 已关闭，现在只找同一个 Wi-Fi 里的电脑。")
                    }
                }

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
            .toolbar {
                if !embedded {
                    ToolbarItem(placement: .cancellationAction) {
                        Button { model.showComputers = false } label: { Image(systemName: "xmark") }
                            .accessibilityLabel("关闭")
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Menu {
                        Button { addingSSH = true } label: { Label("添加服务器（SSH / VNC / RDP）", systemImage: "server.rack") }
                    } label: {
                        Image(systemName: "plus")
                    }
                    .accessibilityLabel("添加服务器")
                }
            }
            .sheet(isPresented: $addingSSH) {
                SSHHostEditor(host: SSHHost())
            }
        }
    }
}

/// The connected computer's agent screen: what the agent is doing; tapping opens the screen
/// (turning it on first).
private struct AgentScreenRow: View {
    @EnvironmentObject private var model: AppModel
    let agent: AgentState

    var body: some View {
        Button {
            model.openAgentScreen()
        } label: {
            HStack(spacing: 14) {
                Image(systemName: "sparkles.rectangle.stack")
                    .font(.title3)
                    .foregroundStyle(.tint)
                    .frame(width: 36, height: 28)
                VStack(alignment: .leading, spacing: 3) {
                    Text("代理屏").font(.body.weight(.semibold)).foregroundStyle(Color.primary)
                    HStack(spacing: 6) {
                        Circle().fill(dot).frame(width: 7, height: 7)
                        Text(agent.statusText).font(.subheadline).foregroundStyle(Color.secondary).lineLimit(1)
                    }
                }
                Spacer()
                Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color.secondary)
            }
            .padding(.vertical, 4)
        }
        .swipeActions {
            if agent.on {
                Button("关闭", role: .destructive) { model.agentControl("stop") }
                Button(agent.paused ? "继续" : "暂停") { model.agentControl(agent.paused ? "resume" : "pause") }
                    .tint(agent.paused ? .green : .orange)
            }
        }
        .accessibilityLabel("代理屏，\(agent.statusText)")
    }

    private var dot: Color {
        if !agent.on { return .gray }
        if agent.paused { return .orange }
        return agent.status == "working" ? .green : .secondary
    }
}

/// The connected computer, marked, with its screen: tap to go into its whole desktop. While
/// connecting, a way to stop.
private struct CurrentConnectionRow: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        let s = model.connection
        Group {
            if s.isConnecting {
                row(s) // its 取消 must stay a button of its own
            } else {
                Button { open(s) } label: { content(s) }
            }
        }
        .onAppear {
            model.loadScreenStill(s.host.hostID)
            model.requestScreenStill()
        }
        .swipeActions {
            Button("断开", role: .destructive) { model.disconnect() }
        }
        .contextMenu {
            Button("刷新") { model.refreshState() }
            Button("断开", role: .destructive) { model.disconnect() }
        }
    }

    private func open(_ s: ConnectionState) {
            if s.phase == .connected, let c = model.computers.mine.first(where: { $0.id == s.host.hostID })
                ?? model.computers.nearbyOnly.first(where: { $0.id == s.host.hostID }) {
                model.switchTo(c)
            } else if s.phase == .connected, let snap = model.snapshot,
                      let d = snap.displays.first(where: \.main) ?? snap.displays.first {
                model.streaming = .desktop(d)
            }
    }

    private func content(_ s: ConnectionState) -> some View {
            VStack(alignment: .leading, spacing: 10) {
                if let still = model.screenStills[s.host.hostID] {
                    Image(uiImage: still)
                        .resizable()
                        .aspectRatio(contentMode: .fill)
                        .frame(maxWidth: .infinity)
                        .frame(height: 170)
                        .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
                        .overlay(
                            RoundedRectangle(cornerRadius: 12, style: .continuous)
                                .strokeBorder(Color.primary.opacity(0.08))
                        )
                        .padding(.top, 4)
                }
                row(s)
            }
    }

    private func row(_ s: ConnectionState) -> some View {
        HStack(spacing: 14) {
            Image(systemName: "laptopcomputer")
                .font(.title3)
                .foregroundStyle(.tint)
                .frame(width: 36, height: 28)
            VStack(alignment: .leading, spacing: 3) {
                Text(s.host.hostname.isEmpty ? "电脑" : s.host.hostname)
                    .font(.body.weight(.semibold))
                    .foregroundStyle(Color.primary)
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
            VStack(alignment: .leading, spacing: 10) {
                if let still = model.screenStills[computer.id] {
                    // The screen as it was last seen: tap to go back into it.
                    Image(uiImage: still)
                        .resizable()
                        .aspectRatio(contentMode: .fill)
                        .frame(maxWidth: .infinity)
                        .frame(height: 170)
                        .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
                        .overlay(
                            RoundedRectangle(cornerRadius: 12, style: .continuous)
                                .strokeBorder(Color.primary.opacity(0.08))
                        )
                        .opacity(computer.reach == .offline ? 0.5 : 1)
                        .padding(.top, 4)
                }
                row
            }
        }
        .onAppear { model.loadScreenStill(computer.id) }
        .swipeActions {
            if computer.saved != nil {
                Button("忘记", role: .destructive) { model.forget(computer) }
            }
        }
    }

    private var row: some View {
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
                }
            }
    }

    private var dotColor: Color {
        switch computer.reach {
        case .lan: return .green
        case .tailscale: return .teal
        case .offline: return Color(uiColor: .systemGray3)
        }
    }

    private var subtitle: String {
        var parts: [String] = []
        switch computer.reach {
        case .lan: parts.append("局域网")
        case .tailscale: parts.append("Tailscale")
        case .offline:
            if let s = computer.saved {
                parts.append("上次连接 " + s.lastConnected.formatted(.relative(presentation: .named)))
            } else {
                parts.append("离线")
            }
        }
        if let n = computer.nearby, !n.hasGUI { parts.append("仅终端") }
        return parts.joined(separator: " · ")
    }
}
