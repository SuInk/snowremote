import SwiftUI

/// The 电脑 panel: the connected computer, the ones that answer, new ones nearby to pair, the
/// remembered ones that are offline, and ways to add one. Opened from the capsule atop 窗口 and 终端.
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
    @State private var scanning = false
    @State private var addingByAddress = false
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
                        if model.connection.phase == .connected, let agent = model.snapshot?.agent, agent.available {
                            AgentScreenRow(agent: agent)
                        }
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

                // A failure no row owns (an address typed in, a QR code).
                if model.connection.phase == .failed, !model.connection.errorMessage.isEmpty,
                   model.pinPrompt == nil, !(lists.mine + lists.nearbyOnly).contains(where: { model.failure($0) != nil }) {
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
                        Button { scanning = true } label: { Label("扫码连接", systemImage: "qrcode.viewfinder") }
                        Button { addingByAddress = true } label: { Label("帮别人远程协助（输入地址）", systemImage: "keyboard") }
                        Button { addingSSH = true } label: { Label("添加 SSH 服务器", systemImage: "terminal") }
                    } label: {
                        Image(systemName: "plus")
                    }
                    .accessibilityLabel("添加电脑")
                }
            }
            .fullScreenCover(isPresented: $scanning) {
                QRScannerView { code in
                    if !model.connect(link: code) {
                        model.alert = "这不是 AnyRemote 的配对二维码。请扫电脑上「本机被控」页的二维码。"
                    }
                }
            }
            .sheet(isPresented: $addingByAddress) {
                AddByAddressView()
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
                if s.phase == .approval {
                    Text("等电脑上点「允许」").font(.subheadline).foregroundStyle(Color.secondary)
                } else if s.phase == .connecting {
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
            parts.append("还没配对")
        } else if computer.onAccount {
            parts.append("同一账号")
        }
        if let n = computer.nearby, !n.hasGUI { parts.append("仅终端") }
        return parts.joined(separator: " · ")
    }
}

/// Connects by typing an address; the pairing code only when nobody at the computer can click 允许.
struct AddByAddressView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @State private var address = ""
    @State private var code = ""

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("192.168.1.10:7890", text: $address)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                } header: {
                    Text("地址")
                } footer: {
                    Text("在电脑上打开 AnyRemote，「本机被控」页会显示地址。可以填多个，用逗号隔开。")
                }
                Section {
                    TextField("XXXX-XXXX", text: $code)
                        .font(.system(.body, design: .monospaced))
                        .textInputAutocapitalization(.characters)
                        .autocorrectionDisabled()
                } header: {
                    Text("配对码（可不填）")
                } footer: {
                    Text("不填时，电脑上会弹出确认，点「允许」就行。电脑前没人时再填它上面显示的配对码。")
                }
            }
            .navigationTitle("输入地址")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("连接") {
                        model.connect(endpoints: address, pin: code)
                        dismiss()
                    }
                    .disabled(address.trimmingCharacters(in: .whitespaces).isEmpty)
                }
            }
        }
        .presentationDetents([.medium, .large])
    }
}

/// Asks for the pairing code a computer shows, when it doesn't know this phone yet: eight boxes in
/// two groups, as the computer shows it. Typing or pasting fills them (separators dropped, letters
/// upper-cased), and the eighth character connects.
struct PINPromptView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let prompt: PINPrompt
    @State private var code = ""
    @State private var scanning = false
    @State private var shake = 0
    @FocusState private var focused: Bool

    static let length = 8

    private var clean: String { Self.normalize(code) }

    private var name: String { prompt.hostName.isEmpty ? "这台电脑" : prompt.hostName }

    var body: some View {
        NavigationStack {
            VStack(spacing: 22) {
                VStack(spacing: 8) {
                    Image(systemName: "laptopcomputer")
                        .font(.system(size: 34, weight: .regular))
                        .foregroundStyle(.tint)
                        .padding(.bottom, 2)
                    Text("输入 \(name) 上的配对码")
                        .font(.title3.weight(.semibold))
                        .multilineTextAlignment(.center)
                    Text("在电脑上打开 AnyRemote，「本机被控」页会显示配对码。")
                        .font(.subheadline)
                        .foregroundStyle(Color.secondary)
                        .multilineTextAlignment(.center)
                }

                boxes
                    .modifier(Shake(times: CGFloat(shake)))
                    .contentShape(Rectangle())
                    .onTapGesture { focused = true }
                    .background {
                        // The real field: invisible, it takes the keyboard and paste.
                        TextField("", text: $code)
                            .keyboardType(.asciiCapable)
                            .textInputAutocapitalization(.characters)
                            .autocorrectionDisabled()
                            .textContentType(.oneTimeCode)
                            .focused($focused)
                            .foregroundStyle(.clear)
                            .tint(.clear)
                            // The field keeps what was typed (rewriting it mid-edit drops keys); the
                            // boxes and the computer get it cleaned.
                            .onChange(of: code) { _, new in
                                if Self.normalize(new).count >= Self.length { submit() }
                            }
                    }

                Group {
                    if prompt.wrong && clean.isEmpty {
                        Label("配对码不对，再看一下电脑上显示的", systemImage: "exclamationmark.circle.fill")
                            .foregroundStyle(.red)
                    } else {
                        Text("第一次连接一台电脑需要配对，以后这台手机直接就能连。")
                            .foregroundStyle(Color.secondary)
                    }
                }
                .font(.footnote)
                .multilineTextAlignment(.center)

                Spacer(minLength: 0)

                Button {
                    scanning = true
                } label: {
                    Label("扫电脑上的二维码", systemImage: "qrcode.viewfinder")
                        .frame(maxWidth: .infinity, minHeight: 34)
                }
                .glassButtonStyle()
                .buttonBorderShape(.capsule)
            }
            .padding(.horizontal, 24)
            .padding(.top, 8)
            .padding(.bottom, 12)
            .fullScreenCover(isPresented: $scanning) {
                QRScannerView { link in
                    dismiss()
                    if !model.connect(link: link) {
                        model.alert = "这不是 AnyRemote 的配对二维码。请扫电脑上「本机被控」页的二维码。"
                    }
                }
            }
            .navigationTitle("配对")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        model.disconnect() // back to idle, without the refusal
                        dismiss()
                    } label: { Image(systemName: "xmark") }
                    .accessibilityLabel("取消")
                }
            }
            .onAppear {
                focused = true
                if prompt.wrong {
                    UINotificationFeedbackGenerator().notificationOccurred(.error)
                    withAnimation(.linear(duration: 0.4)) { shake += 1 }
                }
            }
        }
        .presentationDetents([.large])
    }

    /// Eight boxes, four and four, the next one to fill marked.
    private var boxes: some View {
        let chars = Array(clean)
        return HStack(spacing: 6) {
            ForEach(0..<Self.length, id: \.self) { i in
                if i == Self.length / 2 {
                    Text("–").font(.title2.weight(.semibold)).foregroundStyle(Color.secondary)
                        .padding(.horizontal, 2)
                }
                let filled = i < chars.count
                let next = i == chars.count && focused
                Text(filled ? String(chars[i]) : " ")
                    .font(.system(size: 24, weight: .semibold, design: .monospaced))
                    .frame(maxWidth: .infinity)
                    .frame(height: 52)
                    .background(Color(uiColor: .secondarySystemFill), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                    .overlay {
                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                            .stroke(prompt.wrong && clean.isEmpty ? Color.red : (next ? Color.accentColor : .clear), lineWidth: 2)
                    }
            }
        }
        .accessibilityElement()
        .accessibilityLabel("配对码，已输入 \(chars.count) 位，共 \(Self.length) 位")
    }

    /// Letters and digits only, upper-cased, at most eight: what the computer checks.
    static func normalize(_ s: String) -> String {
        String(s.uppercased().filter { ("A"..."Z").contains($0) || ("0"..."9").contains($0) }.prefix(length))
    }

    private func submit() {
        focused = false
        model.submitPIN(clean, for: prompt)
        dismiss()
    }
}

/// A sideways shake, for a wrong code.
private struct Shake: GeometryEffect {
    var times: CGFloat
    var animatableData: CGFloat {
        get { times }
        set { times = newValue }
    }

    func effectValue(size: CGSize) -> ProjectionTransform {
        ProjectionTransform(CGAffineTransform(translationX: 8 * sin(times * .pi * 6), y: 0))
    }
}
