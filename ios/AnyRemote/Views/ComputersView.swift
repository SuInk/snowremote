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
    @State private var showOffline = true
    @State private var showOnline = true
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
                if !model.tailnet.running {
                    // Tailscale on its way: a line under the bar, not in it.
                    TailnetLine().cardRow()
                }
                Section(isExpanded: $showOnline) {
                    if active {
                        CurrentConnectionRow().cardRow()
                        if model.connection.phase == .connected {
                            CurrentConnectionRow().actions.cardRow()
                        }
                        if model.connection.phase == .connected, let agent = model.snapshot?.agent, agent.available {
                            AgentScreenRow(agent: agent)
                        }
                    }
                    ForEach(online) { c in
                        ComputerRow(computer: c, showID: names.contains(c.name)).cardRow()
                    }
                    if online.isEmpty, !active {
                        HStack(spacing: 8) {
                            ProgressView().controlSize(.small)
                            Text("正在查找电脑…").foregroundStyle(Color.secondary)
                        }
                    }
                } header: {
                    Text("在线 \(online.count + (active ? 1 : 0))")
                }

                SSHServersSection(adding: $addingSSH)

                if !offline.isEmpty {
                    Section(isExpanded: $showOffline) {
                        ForEach(offline) { c in
                            ComputerRow(computer: c, showID: names.contains(c.name)).cardRow()
                        }
                    } header: {
                        Text("离线 \(offline.count)")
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
            .listStyle(.sidebar) // sections that fold, as 在线 and 离线
            .listRowSpacing(10)
            .scrollContentBackground(.hidden)
            .background(Color(uiColor: .systemGroupedBackground))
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
                // Its 取消 must stay a button of its own.
                HStack(spacing: 14) {
                    ScreenThumb(image: model.screenStills[s.host.hostID], badge: .init(text: "连接中", color: .orange))
                    row(s).padding(.trailing, 16)
                }
                .deviceCard()
            } else {
                Button { open(s) } label: { content(s) }
                    .buttonStyle(.plain)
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

    /// Straight to what the computer is used for, without going through its desktop.
    var actions: some View {
        HStack(spacing: 8) {
            action("桌面", "display") { open(model.connection) }
            action("窗口", "macwindow.on.rectangle") { model.tab = .windows }
            AttachMenu(symbol: "doc.on.doc") { model.send(files: $0, pasteInto: nil) }
                .environment(\.inGlassBar, true) // a plain icon, as its neighbours
                .modifier(ActionChip(title: "传文件"))
            action("终端", "apple.terminal") { model.tab = .terminals }
        }
    }

    private func action(_ title: String, _ symbol: String, _ run: @escaping () -> Void) -> some View {
        Button(action: run) {
            Image(systemName: symbol)
                .font(.system(size: 16, weight: .semibold))
                .frame(width: 36, height: 36)
        }
        .buttonStyle(.borderless)
        .modifier(ActionChip(title: title))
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
            HStack(spacing: 14) {
                ScreenThumb(image: model.screenStills[s.host.hostID], badge: .init(text: "已连接", color: .green))
                row(s)
                Image(systemName: "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color(uiColor: .tertiaryLabel))
                    .padding(.trailing, 16)
            }
            .deviceCard()
    }

    private func row(_ s: ConnectionState) -> some View {
        HStack(spacing: 14) {
            VStack(alignment: .leading, spacing: 4) {
                Text(s.host.hostname.isEmpty ? "电脑" : s.host.hostname)
                    .font(.body.weight(.semibold))
                    .foregroundStyle(Color.primary)
                if s.phase == .connecting {
                    Text("正在连接…").font(.subheadline).foregroundStyle(Color.secondary)
                } else {
                    Text(statusText(s)).font(.subheadline).foregroundStyle(Color.secondary).lineLimit(1)
                }
            }
            Spacer(minLength: 0)
            if s.isConnecting {
                ProgressView()
                Button("取消") { model.disconnect() }
                    .buttonStyle(.borderless)
            }
        }
        .padding(.vertical, 4)
    }

    private func statusText(_ s: ConnectionState) -> String {
        var parts = [model.route()]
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
                ScreenThumb(image: model.screenStills[computer.id], badge: badge, dim: computer.reach == .offline,
                            server: computer.nearby.map { !$0.hasGUI } == true)
                row
                Image(systemName: "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color(uiColor: .tertiaryLabel))
                    .padding(.trailing, 16)
            }
            .deviceCard()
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
                VStack(alignment: .leading, spacing: 4) {
                    HStack(spacing: 6) {
                        Text(computer.name).font(.body.weight(.semibold))
                            .foregroundStyle(computer.reach == .offline ? Color.secondary : Color.primary).lineLimit(1)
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
            }
    }

    private var badge: ScreenThumb.Badge? {
        switch computer.reach {
        case .lan: return .init(text: "局域网", color: .green)
        case .tailscale: return .init(text: "在线", color: .green)
        case .offline: return nil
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


/// A quick action under the connected computer: an icon over its name, in a tinted tile.
private struct ActionChip: ViewModifier {
    let title: String

    func body(content: Content) -> some View {
        VStack(spacing: 2) {
            content
            Text(title).font(.caption2.weight(.medium)).foregroundStyle(Color.secondary)
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 6)
        .background(Color.primary.opacity(0.06), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        .tint(.primary)
    }
}

/// Where the built-in Tailscale is, at a glance: a dot and a word, the details in 设置.
private struct TailnetPill: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        let (color, text): (Color, String) = {
            switch model.tailnet.state {
            case "running": return (.green, "Tailscale")
            case "starting": return (.orange, "连接中")
            case "needs_login": return (.orange, "未登录")
            case "error": return (.red, "Tailscale 出错")
            default: return (.gray, "Tailscale 关")
            }
        }()
        Button { model.tab = .me } label: {
            HStack(spacing: 5) {
                Circle().fill(color).frame(width: 7, height: 7)
                Text(text).font(.footnote.weight(.medium))
            }
            .padding(.horizontal, 4)
        }
        .tint(.primary)
        .accessibilityLabel("Tailscale：\(text)")
    }
}

/// A computer's screen as last seen, small, with where it is in a corner: the list's picture of it.
struct ScreenThumb: View {
    struct Badge {
        var text: String
        var color: Color
    }

    var image: UIImage?
    var badge: Badge?
    var dim = false
    var server = false

    var body: some View {
        ZStack(alignment: .topLeading) {
            Group {
                if let image {
                    Image(uiImage: image).resizable().aspectRatio(contentMode: .fill)
                } else {
                    LinearGradient(colors: [Color(red: 0.25, green: 0.45, blue: 0.85), Color(red: 0.45, green: 0.3, blue: 0.8)],
                                   startPoint: .topLeading, endPoint: .bottomTrailing)
                        .overlay(
                            Image(systemName: server ? "server.rack" : "laptopcomputer")
                                .font(.system(size: 22, weight: .medium))
                                .foregroundStyle(.white.opacity(0.85))
                        )
                }
            }
            .frame(width: 150, height: 86)
            .clipped()
            .saturation(dim ? 0 : 1)
            .opacity(dim ? 0.55 : 1)
            if let badge {
                HStack(spacing: 4) {
                    Circle().fill(badge.color).frame(width: 6, height: 6)
                    Text(badge.text).font(.system(size: 10, weight: .semibold)).foregroundStyle(.white)
                }
                .padding(.horizontal, 6).padding(.vertical, 2)
                .background(.black.opacity(0.55), in: Capsule())
                .padding(5)
            }
        }
        .frame(width: 150, height: 86)
    }
}

extension View {
    /// A list row that is its own card: no inset, separator or cell background of the list's.
    func cardRow() -> some View {
        listRowInsets(EdgeInsets())
            .listRowBackground(Color.clear)
            .listRowSeparator(.hidden)
    }

    /// A computer's card: its screen flush on the left, the rest on a rounded tile.
    func deviceCard() -> some View {
        background(Color(uiColor: .secondarySystemGroupedBackground))
            .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
            .contentShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
    }
}

/// Under the bar while the built-in Tailscale isn't on the tailnet: what it is doing, and where to
/// see more. Nothing once it runs.
private struct TailnetLine: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        Button { model.tab = .me } label: {
            HStack(spacing: 8) {
                switch model.tailnet.state {
                case "starting":
                    ProgressView().controlSize(.small)
                    Text("Tailscale 连接中，同一账号的电脑稍后出现")
                case "needs_login":
                    Image(systemName: "exclamationmark.circle.fill").foregroundStyle(.orange)
                    Text("Tailscale 未登录，只能找到局域网里的电脑")
                case "error":
                    Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.red)
                    Text("Tailscale 出错了，点这里查看")
                default:
                    Image(systemName: "circle.slash").foregroundStyle(Color.secondary)
                    Text("Tailscale 已关闭，只能找到局域网里的电脑")
                }
                Spacer(minLength: 0)
            }
            .font(.footnote)
            .foregroundStyle(Color.secondary)
            .padding(.horizontal, 4)
            .padding(.vertical, 2)
        }
        .buttonStyle(.plain)
    }
}
