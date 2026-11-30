import SwiftUI

/// The 电脑 panel: the connected computer, the ones that answer, new ones nearby to pair, the
/// remembered ones that are offline, and ways to add one. Opened from the capsule atop 窗口 and 终端.
struct ComputersView: View {
    @EnvironmentObject private var model: AppModel
    @EnvironmentObject private var uu: UURemoteService
    @State private var scanning = false
    @State private var addingByAddress = false
    @State private var showOffline = false

    var body: some View {
        NavigationStack {
            let lists = model.computers
            let active = model.connection.phase == .connected || model.connection.phase == .connecting
            let current = active ? model.connection.host.hostID : ""
            let all = (lists.mine + lists.nearbyOnly).filter { $0.id != current } // the current one has its own row
            let isNew = { (c: Computer) in c.saved == nil && !c.onAccount }
            let online = all.filter { $0.reach != .offline && !isNew($0) }
            let newOnes = all.filter { $0.reach != .offline && isNew($0) }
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
                        ComputerRow(computer: c, showID: names.contains(c.name))
                    }
                    if online.isEmpty, !active {
                        HStack(spacing: 8) {
                            ProgressView().controlSize(.small)
                            Text("正在找同一网络、Tailscale 和账号里的电脑…").foregroundStyle(Color.secondary)
                        }
                    }
                } header: {
                    Text("在线")
                } footer: {
                    if !model.signedIn {
                        Button("登录账号，同一账号的电脑不用配对码，异地也能连") {
                            model.showComputers = false
                            model.tab = .me
                        }
                        .font(.footnote)
                    }
                }

                if !newOnes.isEmpty {
                    Section("附近的新电脑") {
                        ForEach(newOnes) { c in
                            ComputerRow(computer: c, showID: true)
                        }
                    }
                }

                UURemoteSection(account: uu.account)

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

                if model.connection.phase == .failed, !model.connection.errorMessage.isEmpty,
                   model.pinPrompt == nil {
                    Section {
                        Label(model.connection.errorMessage, systemImage: "exclamationmark.triangle.fill")
                            .foregroundStyle(.orange)
                    }
                }
            }
            .navigationTitle("电脑")
            .navigationBarTitleDisplayMode(.inline)
            .refreshable {
                model.refreshAccount()
                try? await Task.sleep(for: .milliseconds(600))
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                HStack(spacing: 10) {
                    Button { scanning = true } label: {
                        Label("扫码连接", systemImage: "qrcode.viewfinder").frame(maxWidth: .infinity, minHeight: 34)
                    }
                    Button { addingByAddress = true } label: {
                        Label("通过地址", systemImage: "globe").frame(maxWidth: .infinity, minHeight: 34)
                    }
                }
                .font(.body.weight(.semibold))
                .glassButtonStyle()
                .padding(.horizontal, 16)
                .padding(.top, 8)
                .padding(.bottom, 4)
            }
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button { model.showComputers = false } label: { Image(systemName: "xmark") }
                        .accessibilityLabel("关闭")
                }
                ToolbarItem(placement: .confirmationAction) {
                    Menu {
                        Button { scanning = true } label: { Label("扫码连接", systemImage: "qrcode.viewfinder") }
                        Button { addingByAddress = true } label: { Label("输入地址", systemImage: "keyboard") }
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
        }
        .presentationDetents([.fraction(0.75), .large])
        .presentationDragIndicator(.visible)
        .modelPrompts(when: true)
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
            if s.phase == .connecting {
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
                    Text(subtitle).font(.subheadline).foregroundStyle(Color.secondary).lineLimit(1)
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

/// Connects by typing an address, with the pairing code the first time.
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
                    Text("配对码")
                } footer: {
                    Text("第一次连接需要。字母不区分大小写，配对成功后这台手机以后不用再输。")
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

/// Asks for the pairing code a computer shows, when it doesn't know this phone yet.
struct PINPromptView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let prompt: PINPrompt
    @State private var code = ""
    @State private var scanning = false
    @FocusState private var focused: Bool

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("XXXX-XXXX", text: $code)
                        .font(.system(.title3, design: .monospaced))
                        .textInputAutocapitalization(.characters)
                        .autocorrectionDisabled()
                        .focused($focused)
                        .onSubmit(submit)
                } header: {
                    Text("配对码")
                } footer: {
                    Text(prompt.message)
                }

                Section {
                    Button {
                        scanning = true
                    } label: {
                        Label("扫电脑上的二维码", systemImage: "qrcode.viewfinder")
                    }
                } footer: {
                    Text("第一次连接一台电脑，即使在同一个局域网里，也要输入它显示的配对码或扫它的二维码。")
                }
            }
            .fullScreenCover(isPresented: $scanning) {
                QRScannerView { link in
                    dismiss()
                    if !model.connect(link: link) {
                        model.alert = "这不是 AnyRemote 的配对二维码。请扫电脑上「本机被控」页的二维码。"
                    }
                }
            }
            .navigationTitle(prompt.hostName.isEmpty ? "连接电脑" : "连接 \(prompt.hostName)")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") {
                        model.disconnect() // back to idle, without the refusal
                        dismiss()
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("连接", action: submit)
                        .disabled(code.trimmingCharacters(in: .whitespaces).isEmpty)
                }
            }
            .onAppear { focused = true }
        }
        .presentationDetents([.medium])
    }

    private func submit() {
        model.submitPIN(code, for: prompt)
        dismiss()
    }
}
