import PhotosUI
import SwiftUI

/// 设置: the account, then what goes for this phone whatever computer it is on. What is a computer's own
/// (how it shows, 画质, 声音…) is in its 编辑 page.
struct MeView: View {
    @EnvironmentObject private var model: AppModel
    @AppStorage(StreamPip.autoKey) private var autoPip = true

    static let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""

    private var deviceCount: Int {
        if model.signedIn, !model.accountPending, let devices = model.account?.devices, !devices.isEmpty {
            return devices.count
        }
        if !model.signedIn, model.tailnet.running, !model.tailnet.onlinePeers.isEmpty {
            return model.tailnet.onlinePeers.count
        }
        return model.computers.mine.count
    }

    var body: some View {
        NavigationStack {
            List {
                AccountsSection()

                Section {
                    NavigationLink {
                        MyDevicesView()
                    } label: {
                        LabeledContent {
                            if deviceCount > 0 {
                                Text("\(deviceCount)")
                            }
                        } label: {
                            Label("我的设备", systemImage: "laptopcomputer.and.iphone")
                        }
                    }
                    if !model.onSomeAccount {
                        NavigationLink {
                            OwnNetworksView()
                        } label: {
                            Label {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text("自己的网络")
                                    Text("Headscale、WireGuard 等").font(.footnote).foregroundStyle(Color.secondary)
                                }
                            } icon: { Image(systemName: "network") }
                        }
                    }
                    NavigationLink {
                        SSHCredentialsView(core: model.core)
                    } label: {
                        Label("凭证", systemImage: "key")
                    }
                }

                if StreamPip.supported {
                    Section {
                        Toggle(isOn: $autoPip) {
                            Label("后台画中画", systemImage: "pip.enter")
                        }
                        .onChange(of: autoPip) { _, on in
                            model.pip?.autoStart = on
                        }
                    } footer: {
                        Text("切到其他应用时自动开启画中画，适用于所有电脑。")
                    }
                }

                Section {
                    NavigationLink {
                        FeedbackView()
                    } label: {
                        Label("反馈", systemImage: "bubble.left.and.text.bubble.right")
                    }
                    NavigationLink {
                        AboutView()
                    } label: {
                        LabeledContent {
                            Text(Self.version)
                        } label: {
                            Label("关于 AnyRemote", systemImage: "info.circle")
                        }
                    }
                }
            }
            .navigationTitle("设置")
            .toolbarTitleDisplayMode(.inlineLarge)
            .navigationDestination(isPresented: $model.showAccount) { AccountView() }
            .easyRefresh { if model.signedIn { await model.refreshAccount(showError: true) } }
            .task { if model.signedIn { await model.refreshAccount() } }
        }
    }
}

/// A row that opens something, as a NavigationLink's looks.
struct ChevronRow<Content: View>: View {
    @ViewBuilder let content: Content

    var body: some View {
        HStack {
            content
            Spacer()
            Image(systemName: "chevron.right")
                .font(.footnote.weight(.semibold))
                .foregroundStyle(Color(.tertiaryLabel))
        }
        .contentShape(Rectangle())
    }
}

/// 设置 › the one account row: 登录 while on no account (opening the one sign-in page); else who, and
/// 账号和网络 a tap away.
struct AccountsSection: View {
    @EnvironmentObject private var model: AppModel
    @State private var signingIn = false

    var body: some View {
        Section {
            if !model.onSomeAccount {
                Button { signingIn = true } label: { ChevronRow { rowLabel } }
                    .buttonStyle(.plain)
            } else {
                NavigationLink {
                    NetworkAccountsView()
                } label: {
                    rowLabel
                }
            }
        }
        .signInSheet($signingIn)
    }

    private var rowLabel: some View {
        HStack(spacing: 14) {
            if model.signedIn || !model.onSomeAccount {
                AccountAvatar(size: 52)
            } else {
                TailnetAvatar(account: model.tailnetShown, size: 52)
            }
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.body.weight(.semibold))
                Text(sub).font(.subheadline).foregroundStyle(Color.secondary)
            }
        }
        .padding(.vertical, 4)
    }

    private var title: String {
        if model.signedIn { return model.accountName }
        return model.tailnetShown?.title ?? "登录"
    }

    private var sub: String {
        if model.signedIn, model.accountPending { return "正在加入账号…" }
        switch (model.signedIn, model.tailnet.running) {
        case (true, true): return "2 个账号已连接"
        case (true, false):
            let p = model.account?.provider ?? ""
            return p.isEmpty ? "AnyRemote 账号" : "通过 \(SignInRecord.wayName(p)) 登录"
        case (false, true): return "\(model.tailnetShown?.service ?? "Tailscale") 已连接"
        default: return model.onSomeAccount ? "\(model.tailnetShown?.service ?? "Tailscale") 没连上" : "登录后，在外面也能连电脑"
        }
    }
}

/// 设置 › 我的设备: all devices on the account (or local/Tailscale devices) and local IP addresses.
private struct MyDevicesView: View {
    @EnvironmentObject private var model: AppModel
    @State private var editingComputer: EditedComputer?
    @State private var editingDevice: AccountDevice?
    @State private var removing: AccountDevice?
    @State private var localIPs: [String] = []
    @State private var copiedIP = ""

    private func deviceIPList(for id: String) -> [String] {
        var ips: [String] = []
        if let c = model.computers.mine.first(where: { $0.id == id }) {
            let raw = c.nearby?.endpoint ?? c.saved?.endpoints ?? ""
            ips.append(contentsOf: raw.split(separator: ",").map { FoundService.address(String($0)) }
                .filter { !$0.isEmpty && $0 != "127.0.0.1" })
        }
        if let peer = model.tailnet.onlinePeers.first(where: { $0.id == id }) {
            ips.append(contentsOf: peer.ips.filter { !$0.isEmpty && $0 != "127.0.0.1" })
        }
        var seen = Set<String>()
        return ips.filter { seen.insert($0).inserted }
    }

    private func deviceIPs(for id: String) -> String {
        deviceIPList(for: id).prefix(2).joined(separator: " · ")
    }

    private func copyIP(_ ip: String) {
        UIPasteboard.general.string = ip
        copiedIP = ip
        Task {
            try? await Task.sleep(for: .seconds(1.5))
            if copiedIP == ip { copiedIP = "" }
        }
    }

    var body: some View {
        let accountDevices = model.signedIn && !model.accountPending ? model.account?.devices ?? [] : []
        let online = Set(model.computers.mine.filter(\.found).map(\.id))
        let hasUnlock = model.unlockSaved
        let tsIPs = model.tailnet.running ? (model.tailnet.ips ?? []) : []

        List {
            if !accountDevices.isEmpty {
                Section {
                    ForEach(accountDevices.sorted { ($0.isSelf ? 0 : 1, $0.deviceName) < ($1.isSelf ? 0 : 1, $1.deviceName) }) { d in
                        let title = model.title(d)
                        let shown = title.isEmpty ? "设备" : title
                        let status = d.isSelf ? "本机" : online.contains(d.deviceID) ? "在线" : ""
                        let ipList = d.isSelf ? Array(Set(localIPs + tsIPs)).sorted() : deviceIPList(for: d.deviceID)
                        let ips = ipList.prefix(2).joined(separator: " · ")
                        Button {
                            if d.isPhone {
                                editingDevice = d
                            } else {
                                editingComputer = EditedComputer(id: d.deviceID, name: shown)
                            }
                        } label: {
                            ChevronRow {
                                LabeledContent {
                                    HStack(spacing: 6) {
                                        if !d.isPhone && hasUnlock.contains(d.deviceID) {
                                            Image(systemName: "key.fill")
                                                .font(.caption)
                                                .foregroundStyle(.secondary)
                                        }
                                        if !status.isEmpty {
                                            Text(status)
                                        }
                                    }
                                } label: {
                                    Label {
                                        VStack(alignment: .leading, spacing: 2) {
                                            Text(shown).lineLimit(1)
                                            if !ips.isEmpty {
                                                Text(ips).font(.caption.monospaced()).foregroundStyle(.secondary).lineLimit(1)
                                            }
                                        }
                                    } icon: {
                                        Image(systemName: d.symbol)
                                    }
                                }
                            }
                        }
                        .buttonStyle(.plain)
                        .contextMenu {
                            ForEach(ipList, id: \.self) { ip in
                                Button { copyIP(ip) } label: {
                                    Label("复制 \(ip)", systemImage: "doc.on.doc")
                                }
                            }
                            Button {
                                if d.isPhone {
                                    editingDevice = d
                                } else {
                                    editingComputer = EditedComputer(id: d.deviceID, name: shown)
                                }
                            } label: {
                                Label("编辑", systemImage: "pencil")
                            }
                            if !d.isSelf {
                                Button(role: .destructive) { removing = d } label: {
                                    Label("移除", systemImage: "trash")
                                }
                            }
                        }
                        .swipeActions {
                            if !d.isSelf { Button("移除", role: .destructive) { removing = d } }
                        }
                    }
                } footer: {
                    Text("点击或长按设备可复制 IP 与编辑；左滑可移除设备。")
                }
            } else if !model.computers.mine.isEmpty {
                Section {
                    ForEach(model.computers.mine) { c in
                        let ipList = deviceIPList(for: c.id)
                        let ips = ipList.prefix(2).joined(separator: " · ")
                        Button {
                            editingComputer = EditedComputer(id: c.id, name: c.name)
                        } label: {
                            ChevronRow {
                                LabeledContent {
                                    HStack(spacing: 6) {
                                        if hasUnlock.contains(c.id) {
                                            Image(systemName: "key.fill")
                                                .font(.caption)
                                                .foregroundStyle(.secondary)
                                        }
                                        if c.found {
                                            Text("在线")
                                        }
                                    }
                                } label: {
                                    Label {
                                        VStack(alignment: .leading, spacing: 2) {
                                            Text(c.name).lineLimit(1)
                                            if !ips.isEmpty {
                                                Text(ips).font(.caption.monospaced()).foregroundStyle(.secondary).lineLimit(1)
                                            }
                                        }
                                    } icon: {
                                        Image(systemName: "laptopcomputer")
                                    }
                                }
                            }
                        }
                        .buttonStyle(.plain)
                        .contextMenu {
                            ForEach(ipList, id: \.self) { ip in
                                Button { copyIP(ip) } label: {
                                    Label("复制 \(ip)", systemImage: "doc.on.doc")
                                }
                            }
                            Button {
                                editingComputer = EditedComputer(id: c.id, name: c.name)
                            } label: {
                                Label("编辑", systemImage: "pencil")
                            }
                        }
                    }
                } footer: {
                    Text("点击或长按设备可复制 IP 与编辑。")
                }
            } else if !model.signedIn, model.tailnet.running, !model.tailnet.onlinePeers.isEmpty {
                Section("在线的设备") {
                    ForEach(model.tailnet.onlinePeers) { p in
                        let isPhone = ["iOS", "android"].contains(p.os ?? "")
                        if isPhone {
                            LabeledContent {
                                Text(p.ips.first ?? "")
                            } label: {
                                Label(p.name, systemImage: "iphone").lineLimit(1)
                            }
                            .contextMenu {
                                ForEach(p.ips, id: \.self) { ip in
                                    Button { copyIP(ip) } label: {
                                        Label("复制 \(ip)", systemImage: "doc.on.doc")
                                    }
                                }
                            }
                        } else {
                            Button {
                                editingComputer = EditedComputer(id: p.id, name: p.name)
                            } label: {
                                ChevronRow {
                                    LabeledContent {
                                        Text(p.ips.first ?? "")
                                    } label: {
                                        Label(p.name, systemImage: "laptopcomputer").lineLimit(1)
                                    }
                                }
                            }
                            .buttonStyle(.plain)
                            .contextMenu {
                                ForEach(p.ips, id: \.self) { ip in
                                    Button { copyIP(ip) } label: {
                                        Label("复制 \(ip)", systemImage: "doc.on.doc")
                                    }
                                }
                                Button {
                                    editingComputer = EditedComputer(id: p.id, name: p.name)
                                } label: {
                                    Label("编辑", systemImage: "pencil")
                                }
                            }
                        }
                    }
                }
            } else {
                ContentUnavailableView("暂无设备", systemImage: "laptopcomputer.and.iphone")
            }

            if !localIPs.isEmpty || !tsIPs.isEmpty {
                Section {
                    ForEach(localIPs, id: \.self) { ip in
                        ipRow(ServerRoute.of(ip) == .tailscale ? "Tailscale" : "局域网", ip)
                    }
                    ForEach(tsIPs, id: \.self) { ip in
                        ipRow("内置 Tailscale", ip)
                    }
                } header: {
                    Text("本机 IP")
                } footer: {
                    Text("轻点或长按任意 IP 地址即可复制。")
                }
            }
        }
        .navigationTitle("我的设备")
        .navigationBarTitleDisplayMode(.inline)
        .onAppear { localIPs = Self.systemIPs() }
        .refreshable {
            localIPs = Self.systemIPs()
            if model.signedIn { await model.refreshAccount(showError: true) }
        }
        .sheet(item: $editingComputer) { c in
            ComputerEditView(id: c.id, name: c.name)
        }
        .sheet(item: $editingDevice) { d in
            let ips = d.isSelf ? Array(Set(localIPs + tsIPs)).sorted() : deviceIPList(for: d.deviceID)
            DeviceEditSheet(device: d, ips: ips, onRemove: d.isSelf ? nil : { removing = d })
        }
        .alert("移除「\(removing.map(model.title) ?? "")」？", isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } })) {
            Button("取消", role: .cancel) {}
            Button("移除", role: .destructive) {
                if let d = removing { Task { await model.removeFromAccount(d) } }
            }
        } message: {
            Text("它会退出账号。没允许过这台手机的电脑，还要在那台电脑上移除它。")
        }
    }

    private static func systemIPs() -> [String] {
        var head: UnsafeMutablePointer<ifaddrs>?
        guard getifaddrs(&head) == 0, let first = head else { return [] }
        defer { freeifaddrs(first) }
        var ips: Set<String> = []
        for item in sequence(first: first, next: { $0.pointee.ifa_next }) {
            let iface = item.pointee
            let name = String(cString: iface.ifa_name)
            guard name.hasPrefix("en") || name.hasPrefix("utun"),
                  iface.ifa_flags & UInt32(IFF_UP) != 0,
                  let addr = iface.ifa_addr, addr.pointee.sa_family == AF_INET else { continue }
            var buf = [CChar](repeating: 0, count: Int(NI_MAXHOST))
            guard getnameinfo(addr, socklen_t(addr.pointee.sa_len), &buf, socklen_t(buf.count), nil, 0, NI_NUMERICHOST) == 0 else { continue }
            let ip = String(cString: buf)
            if name.hasPrefix("en") || ServerRoute.of(ip) == .tailscale { ips.insert(ip) }
        }
        return ips.sorted()
    }

    private func ipRow(_ label: String, _ ip: String) -> some View {
        Button {
            copyIP(ip)
        } label: {
            LabeledContent(label) {
                HStack(spacing: 6) {
                    Text(ip).font(.callout.monospaced()).foregroundStyle(.secondary)
                    if copiedIP == ip {
                        Image(systemName: "checkmark").font(.caption.weight(.semibold)).foregroundStyle(.green)
                    }
                }
            }
        }
        .buttonStyle(.plain)
        .contextMenu {
            Button { copyIP(ip) } label: {
                Label("复制 \(ip)", systemImage: "doc.on.doc")
            }
        }
    }
}

/// Simple editor for phone/tablet devices in 设置 › 我的设备.
private struct DeviceEditSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let device: AccountDevice
    let ips: [String]
    let onRemove: (() -> Void)?
    @State private var name = ""
    @State private var copiedIP = ""

    private func copyIP(_ ip: String) {
        UIPasteboard.general.string = ip
        copiedIP = ip
        Task {
            try? await Task.sleep(for: .seconds(1.5))
            if copiedIP == ip { copiedIP = "" }
        }
    }

    var body: some View {
        let shown = model.title(device).isEmpty ? "设备" : model.title(device)
        NavigationStack {
            Form {
                Section {
                    VStack(spacing: 6) {
                        Image(systemName: device.symbol).font(.system(size: 40)).foregroundStyle(Color.accentColor)
                        Text(name.isEmpty ? shown : name).font(.title3.weight(.semibold))
                        if device.isSelf {
                            Text("本机").font(.subheadline).foregroundStyle(.secondary)
                        }
                    }
                    .frame(maxWidth: .infinity)
                    .listRowBackground(Color.clear)
                }
                Section {
                    LabeledContent {
                        TextField(shown, text: $name).multilineTextAlignment(.trailing)
                    } label: {
                        Label("名字", systemImage: "pencil")
                    }
                } footer: {
                    Text("留空就用设备原本的名字")
                }
                if !ips.isEmpty {
                    Section {
                        ForEach(ips, id: \.self) { ip in
                            Button { copyIP(ip) } label: {
                                LabeledContent(ServerRoute.of(ip) == .tailscale ? "Tailscale" : "局域网") {
                                    HStack(spacing: 6) {
                                        Text(ip).font(.callout.monospaced()).foregroundStyle(.secondary)
                                        if copiedIP == ip {
                                            Image(systemName: "checkmark").font(.caption.weight(.semibold)).foregroundStyle(.green)
                                        }
                                    }
                                }
                            }
                            .buttonStyle(.plain)
                            .contextMenu {
                                Button { copyIP(ip) } label: {
                                    Label("复制 \(ip)", systemImage: "doc.on.doc")
                                }
                            }
                        }
                    } header: {
                        Text("IP 地址")
                    } footer: {
                        Text("轻点或长按任意 IP 地址即可复制。")
                    }
                }
                if let onRemove {
                    Section {
                        Button("移除这台设备", role: .destructive) {
                            dismiss()
                            onRemove()
                        }
                    }
                }
            }
            .navigationTitle("编辑设备")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存") {
                        if name != shown { model.rename(id: device.deviceID, to: name) }
                        dismiss()
                    }
                }
            }
        }
        .onAppear { name = shown }
    }
}

struct WireGuardSettingsView: View {
    @State private var wgEditing = false
    @State private var wgDraft = ""

    var body: some View {
        List { WireGuardSection(editing: $wgEditing, draft: $wgDraft) }
            .navigationTitle("WireGuard")
            .navigationBarTitleDisplayMode(.inline)
            .sheet(isPresented: $wgEditing) {
                WireGuardEditor(text: $wgDraft)
            }
    }
}

/// 设置 › 关于: the version, this phone's ID, and how the connection is kept private.
struct AboutView: View {
    @AppStorage("anonymousActivity") private var anonymousActivity = true
    @EnvironmentObject private var model: AppModel

    var body: some View {
        List {
            Section {
                VStack(spacing: 8) {
                    Image(systemName: "laptopcomputer.and.iphone")
                        .font(.system(size: 44))
                        .foregroundStyle(Color.accentColor)
                    Text("AnyRemote").font(.title2.weight(.semibold))
                    Text("版本 \(MeView.version)").font(.subheadline).foregroundStyle(Color.secondary)
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, 12)
            }
            Section {
                LabeledContent("本机 ID") {
                    Text(String(model.deviceID.prefix(16)))
                        .font(.system(.body, design: .monospaced))
                        .textSelection(.enabled)
                }
            } footer: {
                Text("全程端到端加密")
            }
            Section {
                Toggle("匿名使用统计", isOn: $anonymousActivity)
            } footer: {
                Text("用随机安装标识统计活跃量，发送平台、版本和登录状态。不含账号或远程操作内容。")
            }
            Section {
                if let terms = URL(string: AppModel.accountService + "/terms") {
                    Link("服务条款", destination: terms)
                }
                if let privacy = URL(string: AppModel.accountService + "/privacy") {
                    Link("隐私政策", destination: privacy)
                }
            }
        }
        .navigationTitle("关于")
        .navigationBarTitleDisplayMode(.inline)
    }
}

struct AccountView: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        Group {
            if !model.signedIn {
                SignInForm()
            } else if model.accountPending {
                PendingApprovalView()
            } else {
                SignedInView()
            }
        }
        .navigationTitle("AnyRemote 账号")
        .navigationBarTitleDisplayMode(.inline)
    }
}

/// Signed in, not on the account's chain yet: the phone joins on its own as the account is read
/// (every few seconds while this shows), so this is on screen only for a moment, or while offline.
private struct PendingApprovalView: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        Form {
            Section {
                VStack(spacing: 12) {
                    ProgressView()
                    Text("正在加入账号…")
                        .font(.headline)
                    Text("已登录 \(model.accountUser)")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, 12)
            } footer: {
                if let err = model.accountError { Text(err).foregroundStyle(.red) }
            }
            Section {
                Button("重试") { Task { await model.refreshAccount(showError: true) } }
                Button("退出登录", role: .destructive) { Task { await model.signOut() } }
            }
        }
    }
}

private struct SignedInView: View {
    @EnvironmentObject private var model: AppModel
    @State private var confirmSignOut = false
    @State private var confirmDelete = false
    @State private var changePassword = false

    var body: some View {
        Form {
            ProfileSection()

            SignInMethodsSection()

            if !model.approvals.isEmpty {
                Section("请求加入") {
                    ForEach(model.approvals) { a in
                        ApprovalRow(approval: a)
                    }
                }
            }

            AccountDevicesSection()

            if let err = model.accountError {
                Section { Text(err).foregroundStyle(.red) }
            }

            if !model.signIns.isEmpty {
                Section {
                    NavigationLink {
                        Form { SignInHistorySection() }
                            .navigationTitle("登录记录")
                            .navigationBarTitleDisplayMode(.inline)
                    } label: {
                        Label("登录记录", systemImage: "clock.arrow.circlepath")
                    }
                }
            }

            if model.account?.identity("password") != nil {
                Section {
                    Button("修改密码") { changePassword = true }
                }
            }

            Section {
                Button("退出登录", role: .destructive) { confirmSignOut = true }
            }

            Section {
                Button("注销账号", role: .destructive) { confirmDelete = true }
                    .disabled(model.accountBusy)
                    .alert("注销账号？", isPresented: $confirmDelete) {
                        Button("取消", role: .cancel) {}
                        Button("注销", role: .destructive) { Task { await model.deleteAccount() } }
                    } message: {
                        Text("账号会立即删除，不能恢复。\(max(1, model.account?.devices.count ?? 1)) 台设备都会退出登录。")
                    }
            } footer: {
                Text("删除账号和里面的所有内容，不能恢复。")
            }
        }
        .easyRefresh { await model.refreshAccount(showError: true) }
        .task { await model.refreshAccount(showError: true) }
        .alert("退出登录？", isPresented: $confirmSignOut) {
            Button("取消", role: .cancel) {}
            Button("退出", role: .destructive) { Task { await model.signOut() } }
        } message: {
            Text("以后连电脑需要重新登录，或在电脑上点允许。")
        }
        .sheet(isPresented: $changePassword) { ChangePasswordSheet() }
        .sheet(isPresented: Binding(get: { model.mergeOffer != nil }, set: { if !$0 { model.mergeOffer = nil } })) {
            if let o = model.mergeOffer { MergeSheet(offer: o) }
        }
    }
}

/// Devices signed in to the AnyRemote account: online status, last seen, and kicking other devices out.
private struct AccountDevicesSection: View {
    @EnvironmentObject private var model: AppModel
    @State private var kicking: AccountDevice?

    var body: some View {
        let devices = model.account?.devices ?? []
        if !devices.isEmpty {
            let onlineIDs = Set(model.computers.mine.filter(\.found).map(\.id))
            let now = Int64(Date().timeIntervalSince1970)
            let isOnline: (AccountDevice) -> Bool = { d in
                d.isSelf || onlineIDs.contains(d.deviceID) || (d.lastSeen > 0 && now - d.lastSeen <= 180)
            }
            let sorted = devices.sorted { a, b in
                if a.isSelf != b.isSelf { return a.isSelf }
                let ao = isOnline(a), bo = isOnline(b)
                if ao != bo { return ao }
                if a.lastSeen != b.lastSeen { return a.lastSeen > b.lastSeen }
                return model.title(a) < model.title(b)
            }
            Section {
                ForEach(sorted) { d in
                    let title = model.title(d)
                    let name = title.isEmpty ? "设备" : title
                    let online = isOnline(d)
                    HStack(spacing: 12) {
                        Image(systemName: d.symbol)
                            .foregroundStyle(d.isSelf ? Color.accentColor : Color.secondary)
                            .frame(width: 26)
                        VStack(alignment: .leading, spacing: 2) {
                            HStack(spacing: 6) {
                                Text(name).lineLimit(1)
                                if d.isSelf {
                                    Text("本机")
                                        .font(.caption2.weight(.semibold))
                                        .foregroundStyle(Color.accentColor)
                                        .padding(.horizontal, 6)
                                        .padding(.vertical, 1)
                                        .background(Color.accentColor.opacity(0.12), in: Capsule())
                                }
                            }
                            HStack(spacing: 5) {
                                if online {
                                    Circle().fill(Color.green).frame(width: 7, height: 7)
                                    Text("在线")
                                } else {
                                    Text(lastSeenText(d.lastSeen))
                                }
                            }
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                        }
                        Spacer(minLength: 8)
                        if !d.isSelf {
                            Button("踢出", role: .destructive) { kicking = d }
                                .buttonStyle(.borderless)
                                .font(.subheadline)
                                .disabled(model.accountBusy)
                        }
                    }
                    .swipeActions {
                        if !d.isSelf {
                            Button("踢出登录", role: .destructive) { kicking = d }
                        }
                    }
                }
            } header: {
                Text("登录的设备")
            } footer: {
                Text("踢出后，该设备会退出账号。重新登录同一账号后，可直接连接，无需在电脑上点「允许」。")
            }
            .alert("踢出「\(kicking.map { let t = model.title($0); return t.isEmpty ? "设备" : t } ?? "")」？",
                   isPresented: Binding(get: { kicking != nil }, set: { if !$0 { kicking = nil } })) {
                Button("取消", role: .cancel) {}
                Button("踢出登录", role: .destructive) {
                    if let d = kicking { Task { await model.removeFromAccount(d) } }
                }
            } message: {
                Text("该设备会退出 AnyRemote 账号。重新登录同一账号后，仍可直接连接。")
            }
        }
    }

    private func lastSeenText(_ ts: Int64) -> String {
        guard ts > 0 else { return "离线" }
        let d = Date(timeIntervalSince1970: TimeInterval(ts))
        let cal = Calendar.current
        let time = d.formatted(.dateTime.hour(.twoDigits(amPM: .omitted)).minute(.twoDigits))
        if cal.isDateInToday(d) { return "上次活跃 今天 \(time)" }
        if cal.isDateInYesterday(d) { return "上次活跃 昨天 \(time)" }
        let y = cal.component(.year, from: d), m = cal.component(.month, from: d), day = cal.component(.day, from: d)
        return y == cal.component(.year, from: Date()) ? "上次活跃 \(m) 月 \(day) 日" : "上次活跃 \(y) 年 \(m) 月 \(day) 日"
    }
}

/// The account's ways to sign in: each bound one can be unbound (not the last), each missing one bound.
private struct SignInMethodsSection: View {
    @EnvironmentObject private var model: AppModel
    /// The page of those not bound yet; else the bound ones, with a row to that page.
    var adding = false
    @State private var unlinking: AccountIdentity?
    @State private var settingPassword = false

    var body: some View {
        let ids = model.account?.identities ?? []
        let p = model.accountProviders
        let missing = [("Apple", "apple", p.apple), ("GitHub", "github", p.github), ("Google", "google", p.google), ("Discord", "discord", p.discord),
                       ("X", "x", p.x), ("Vercel", "vercel", p.vercel)].filter { $0.2 && model.account?.identity($0.1) == nil }.map(\.0) + (p.passkey ? ["Passkey"] : [])
        Section {
            // Signing in with a password is no longer offered: the row stays only for an account that has one.
            if model.account?.identity("password") != nil {
                row(provider: "password", title: "用户名和密码", symbol: "key.fill", available: true) { settingPassword = true }
            }
            if model.accountProviders.github || model.account?.identity("github") != nil {
                row(provider: "github", title: "GitHub", symbol: "chevron.left.forwardslash.chevron.right", available: model.accountProviders.github) {
                    Task { await model.signIn(with: .github, link: true) }
                }
            }
            if model.accountProviders.google || model.account?.identity("google") != nil {
                row(provider: "google", title: "Google", symbol: "g.circle.fill", available: model.accountProviders.google) {
                    Task { await model.signIn(with: .google, link: true) }
                }
            }
            if model.accountProviders.apple || model.account?.identity("apple") != nil {
                row(provider: "apple", title: "Apple", symbol: "apple.logo", available: model.accountProviders.apple) {
                    Task { await model.signIn(with: .apple, link: true) }
                }
            }
            if model.accountProviders.discord || model.account?.identity("discord") != nil {
                row(provider: "discord", title: "Discord", symbol: "bubble.left.and.bubble.right.fill", available: model.accountProviders.discord) {
                    Task { await model.signIn(with: .discord, link: true) }
                }
            }
            ForEach([("x", "X", "xmark", model.accountProviders.x, OAuthProvider.x),
                     ("vercel", "Vercel", "triangle.fill", model.accountProviders.vercel, OAuthProvider.vercel)], id: \.0) { item in
                if item.3 || model.account?.identity(item.0) != nil {
                    row(provider: item.0, title: item.1, symbol: item.2, available: item.3) {
                        Task { await model.signIn(with: item.4, link: true) }
                    }
                }
            }
            if !adding { ForEach(Array(ids.filter { $0.provider == "passkey" }.enumerated()), id: \.element.id) { n, ident in
                passkeyRow(ident, number: n + 1, removable: ids.count > 1)
            } }
            if adding, model.accountProviders.passkey {
                Button {
                    Task { await model.addPasskey() }
                } label: {
                    HStack {
                        Label(ids.contains { $0.provider == "passkey" } ? "再添加一个 Passkey" : "添加 Passkey", systemImage: "person.badge.key.fill")
                        Spacer()
                        if model.oauthBusy == .passkey { ProgressView() }
                    }
                }
                .disabled(model.accountBusy || model.oauthBusy != nil)
            }
            if model.account?.identity("email") != nil {
                row(provider: "email", title: "邮箱", symbol: "envelope.fill", available: false) {}
            }
            // After a merge the account can have two of a kind; the rows above show the first.
            if !adding { ForEach(ids.filter { i in i.provider != "passkey" && model.account?.identity(i.provider)?.id != i.id }) { i in
                boundRow(i, symbol: "person.crop.circle", title: name(i.provider), sub: i.detail, removable: true)
            } }
            if !adding, !missing.isEmpty {
                NavigationLink {
                    Form { SignInMethodsSection(adding: true) }
                        .navigationTitle("绑定其他登录方式")
                        .navigationBarTitleDisplayMode(.inline)
                } label: {
                    HStack(spacing: 12) {
                        Image(systemName: "plus").foregroundStyle(Color.accentColor).frame(width: 28)
                        VStack(alignment: .leading, spacing: 2) {
                            Text("绑定其他登录方式")
                            Text(missing.joined(separator: "、")).font(.subheadline).foregroundStyle(Color.secondary)
                        }
                    }
                }
            }
        } header: {
            if !adding { Text("登录方式") }
        } footer: {
            if adding { Text("绑定后，用哪个登录都是这个账号") } else {
            Text(ids.count <= 1 ? "绑定后，用哪个登录都是这个账号" : "左滑解绑，至少留一种")
            }
        }
        .task { await model.fetchAccountProviders() }
        .alert("解绑\(name(unlinking?.provider ?? ""))？", isPresented: Binding(get: { unlinking != nil }, set: { if !$0 { unlinking = nil } })) {
            Button("取消", role: .cancel) {}
            Button("解绑", role: .destructive) {
                if let i = unlinking { Task { await model.unlink(i) } }
            }
        } message: {
            Text("以后可以重新绑定。")
        }
        .sheet(isPresented: $settingPassword) { LinkPasswordSheet() }
    }

    private func name(_ provider: String) -> String { Self.wayName(provider) }

    static func wayName(_ provider: String) -> String {
        switch provider {
        case "password": return "用户名和密码"
        case "github": return "GitHub"
        case "google": return "Google"
        case "discord": return "Discord"
        case "x": return "X"
        case "vercel": return "Vercel"
        case "passkey": return "Passkey"
        case "email": return "邮箱"
        case "apple": return "Apple"
        default: return provider
        }
    }

    private func passkeyRow(_ ident: AccountIdentity, number: Int, removable: Bool) -> some View {
        boundRow(ident, symbol: "person.badge.key.fill", title: "Passkey \(number)", sub: "已添加", removable: removable)
    }

    @ViewBuilder
    private func boundRow(_ ident: AccountIdentity, symbol: String, title: String, sub: String, removable: Bool) -> some View {
        HStack(spacing: 12) {
            Image(systemName: symbol)
                .foregroundStyle(Color.accentColor)
                .frame(width: 28)
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                Text(sub).font(.subheadline).foregroundStyle(Color.secondary).lineLimit(1).truncationMode(.middle)
            }
            Spacer()
            if !removable {
                Text("唯一方式").font(.footnote).foregroundStyle(Color.secondary)
            }
        }
        .swipeActions {
            if removable {
                Button("解绑", role: .destructive) { unlinking = ident }
            }
        }
    }

    @ViewBuilder
    private func row(provider: String, title: String, symbol: String, available: Bool, bind: @escaping () -> Void) -> some View {
        let bound = model.account?.identity(provider)
        let only = (model.account?.identities.count ?? 0) <= 1
        if (bound == nil) == adding {
        HStack(spacing: 12) {
            Image(systemName: symbol)
                .foregroundStyle(Color.accentColor)
                .frame(width: 28)
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                Text(bound?.detail ?? "未绑定")
                    .font(.subheadline)
                    .foregroundStyle(Color.secondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            Spacer()
            if bound == nil {
                if model.oauthBusy?.rawValue == provider {
                    ProgressView()
                } else if available {
                    Button("绑定", action: bind)
                        .buttonStyle(.bordered)
                        .buttonBorderShape(.capsule)
                        .disabled(model.accountBusy || model.oauthBusy != nil)
                }
            } else if only {
                Text("唯一方式").font(.footnote).foregroundStyle(Color.secondary)
            }
        }
        .swipeActions {
            if let bound, !only {
                Button("解绑", role: .destructive) { unlinking = bound }
            }
        }
        }
    }
}

/// The way just bound was used with AnyRemote on its own: shows what comes along, and merges the two.
private struct MergeSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let offer: AccountStatus.MergeOffer

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Text("这个 \(SignInMethodsSection.wayName(offer.provider)) 以前单独登录过 AnyRemote，有自己的设备。合并后，两边的登录方式和设备会在一起。")
                        .foregroundStyle(.secondary)
                }
                Section("一起过来的登录方式") {
                    ForEach(offer.identities) { i in
                        LabeledContent(SignInMethodsSection.wayName(i.provider), value: i.detail)
                    }
                }
                if !offer.devices.isEmpty {
                    Section("一起过来的设备") {
                        ForEach(Array(offer.devices.enumerated()), id: \.offset) { Text($0.element) }
                    }
                }
                Section {} footer: {
                    if let err = model.accountError {
                        Text(err).foregroundStyle(.red)
                    } else {
                        Text("合并后不能再分开。装着旧版 App 的设备要重新登录一次。")
                    }
                }
            }
            .navigationTitle("合并到一起？")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() }.disabled(model.accountBusy) }
                ToolbarItem(placement: .confirmationAction) {
                    if model.accountBusy {
                        ProgressView()
                    } else {
                        Button("合并") { Task { if await model.mergeAccount() { dismiss() } } }
                    }
                }
            }
        }
        .interactiveDismissDisabled(model.accountBusy)
        .onAppear { model.accountError = nil }
        .onDisappear { model.accountError = nil }
    }
}

/// Gives an account made with GitHub or Google a username and password.
private struct LinkPasswordSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @State private var username = ""
    @State private var password = ""

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("用户名", text: $username)
                        .textContentType(.username)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    SecureField("密码（至少 8 位）", text: $password)
                        .textContentType(.newPassword)
                } footer: {
                    if let err = model.accountError {
                        Text(err).foregroundStyle(.red)
                    } else {
                        Text("以后也能用用户名和密码登录")
                    }
                }
            }
            .navigationTitle("设置用户名和密码")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存") {
                        Task { if await model.linkPassword(username: username, password: password) { dismiss() } }
                    }
                    .disabled(username.isEmpty || password.count < 8 || model.accountBusy)
                }
            }
        }
        .onAppear { model.accountError = nil }
    }
}

/// A device asking to join, with the digits both screens show.
private struct ApprovalRow: View {
    @EnvironmentObject private var model: AppModel
    let approval: PendingApproval

    var body: some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text(approval.deviceName.isEmpty ? "新设备" : approval.deviceName)
                Text("核对那台设备上的数字").font(.footnote).foregroundStyle(.secondary)
            }
            Spacer()
            Text(approval.code)
                .font(.system(.title2, design: .monospaced).weight(.bold))
        }
        .swipeActions(edge: .trailing) {
            Button("拒绝", role: .destructive) { Task { await model.deny(approval) } }
            Button("批准") { Task { await model.approve(approval) } }.tint(.green)
        }
    }
}

private struct ChangePasswordSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @State private var old = ""
    @State private var new = ""

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    SecureField("现在的密码", text: $old).textContentType(.password)
                    SecureField("新密码（至少 8 位）", text: $new).textContentType(.newPassword)
                } footer: {
                    if let err = model.accountError { Text(err).foregroundStyle(.red) }
                }
            }
            .navigationTitle("修改密码")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { model.accountError = nil; dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    if model.accountBusy {
                        ProgressView()
                    } else {
                        Button("修改") { Task { if await model.changePassword(old: old, new: new) { dismiss() } } }
                            .disabled(old.isEmpty || new.count < 8)
                    }
                }
            }
        }
        .presentationDetents([.medium])
    }
}

struct SignInForm: View {
    enum Mode: Hashable { case signIn, register, reset }
    enum Way: Hashable { case email, username }
    @EnvironmentObject private var model: AppModel
    @State private var way: Way?
    @State private var mode = Mode.signIn
    @State private var username = ""
    @State private var email = ""
    @State private var password = ""
    @State private var password2 = ""
    @State private var note: String?
    /// "verify" or "reset": the link went to sentTo.
    @State private var sent: String?
    @State private var sentTo = ""
    /// Past the home page (the big buttons), on the password form.
    @State private var more = false

    /// The ways other than a password the service takes, in the order the home page shows them.
    private var ways: [(OAuthProvider, String)] {
        let p = model.accountProviders
        var w: [(OAuthProvider, String)] = []
        // Four, in one row of icon buttons: GitHub, Google, Apple and Passkey. Tailscale is under 第三方服务;
        // Discord and Vercel, which the service also takes, stay off the phone to keep it short.
        if p.github { w.append((.github, "GitHub")) }
        if p.google { w.append((.google, "Google")) }
        if p.apple { w.append((.apple, "Apple")) }
        if p.passkey { w.append((.passkey, "Passkey")) }
        // Someone whose account was made with one of those on a computer needs it to get in.
        if model.usingExisting || model.lastSignInWay == "discord", p.discord { w.append((.discord, "Discord")) }
        if model.usingExisting || model.lastSignInWay == "vercel", p.vercel { w.append((.vercel, "Vercel")) }
        return w
    }

    /// The home page, also while the service's ways are on their way or couldn't be fetched: the
    /// password form shows only when the service, asked, takes no other way (or for the email link).
    private var home: Bool { !more && sent == nil && (model.accountProvidersState != .loaded || !ways.isEmpty) }

    /// 邮箱 when the service takes emails and this phone never signed in with a username.
    private var currentWay: Way {
        guard model.accountProviders.email else { return .username }
        return way ?? (model.accountUser.isEmpty || model.accountUser.contains("@") ? .email : .username)
    }

    private var emailOK: Bool {
        let e = email.trimmingCharacters(in: .whitespaces)
        guard let at = e.firstIndex(of: "@") else { return false }
        return at != e.startIndex && e[at...].contains(".") && !e.hasSuffix(".")
    }

    private var ready: Bool {
        if currentWay == .email {
            switch mode {
            case .reset: return emailOK
            case .signIn: return emailOK && !password.isEmpty
            case .register: return emailOK && password.count >= 8 && password == password2
            }
        }
        return !username.trimmingCharacters(in: .whitespaces).isEmpty && password.count >= 8 &&
            (mode == .signIn || password == password2) && mode != .reset
    }

    var body: some View {
        Group {
            if let w = model.newWay, !model.usingExisting {
                NewWayView(way: w)
            } else if home {
                SignInHome(ways: ways)
            } else {
                Form {
                    if let sent {
                        sentSections(sent)
                    } else {
                        formSections
                    }
                }
            }
        }
        .navigationBarBackButtonHidden(model.newWay != nil || !home && !ways.isEmpty)
        .onDisappear { model.forgetNewWay() }
        .toolbar {
            if model.newWay != nil {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("返回") { model.leaveNewWay() }
                        .disabled(model.accountBusy || model.oauthBusy != nil)
                }
            }
            if !home, !ways.isEmpty {
                ToolbarItem(placement: .topBarLeading) {
                    Button {
                        more = false
                        sent = nil
                        mode = .signIn
                        model.accountError = nil
                        note = nil
                    } label: {
                        Label("返回", systemImage: "chevron.left")
                    }
                }
            }
        }
        .onChange(of: mode) { _, _ in model.accountError = nil }
        .onAppear {
            if username.isEmpty, !model.accountUser.contains("@") { username = model.accountUser }
            if email.isEmpty, model.accountUser.contains("@") { email = model.accountUser }
            takeEmailLink()
        }
        .onChange(of: model.emailLinkPending) { _, _ in takeEmailLink() }
        .task { await model.fetchAccountProviders() }
    }

    /// anyremote://auth/email: the email was verified or the password set; sign in now.
    private func takeEmailLink() {
        guard model.emailLinkPending else { return }
        model.emailLinkPending = false
        more = true
        way = .email
        mode = .signIn
        if !sentTo.isEmpty { email = sentTo }
        sent = nil
        password = ""
        note = "邮箱已确认，输入密码登录吧"
    }

    @ViewBuilder private var formSections: some View {
        if model.accountProviders.email, mode != .reset {
            Section {
                Picker("", selection: Binding(get: { currentWay }, set: { way = $0; model.accountError = nil; note = nil })) {
                    Text("邮箱").tag(Way.email)
                    Text("用户名").tag(Way.username)
                }
                .pickerStyle(.segmented)
                .listRowBackground(Color.clear)
                .listRowInsets(EdgeInsets())
            }
        }
        if mode != .reset {
            Section {
                Picker("", selection: $mode) {
                    Text("登录").tag(Mode.signIn)
                    Text("注册").tag(Mode.register)
                }
                .pickerStyle(.segmented)
                .listRowBackground(Color.clear)
                .listRowInsets(EdgeInsets())
            }
        }

        Section {
            if currentWay == .email {
                TextField("邮箱", text: $email)
                    .textContentType(.emailAddress)
                    .keyboardType(.emailAddress)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                if mode != .reset {
                    SecureField(mode == .signIn ? "密码" : "密码（至少 8 位）", text: $password)
                        .textContentType(mode == .signIn ? .password : .newPassword)
                }
                if mode == .register {
                    SecureField("再输一次", text: $password2).textContentType(.newPassword)
                }
            } else {
                TextField("用户名", text: $username)
                    .textContentType(.username)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                SecureField(mode == .signIn ? "密码" : "密码（至少 8 位）", text: $password)
                    .textContentType(mode == .signIn ? .password : .newPassword)
                if mode != .signIn {
                    SecureField("再输一次", text: $password2)
                        .textContentType(.newPassword)
                }
            }
        } header: {
            if mode == .reset { Text("重设密码") }
        } footer: {
            footer
        }

        if currentWay == .email, model.accountErrorKind == .unverified, mode == .signIn {
            Section {
                Button("重新发送验证邮件") { resend() }
                    .disabled(model.accountBusy)
                    .frame(maxWidth: .infinity)
            }
        }

        Section {
            Button {
                submit()
            } label: {
                Group {
                    if model.accountBusy && model.oauthBusy == nil {
                        ProgressView().tint(.white)
                    } else {
                        Text(actionTitle).font(.headline)
                    }
                }
                .frame(maxWidth: .infinity, minHeight: 36)
            }
            .glassProminentButtonStyle()
            .buttonBorderShape(.capsule)
            .disabled(model.accountBusy || model.oauthBusy != nil || !ready)
            .listRowBackground(Color.clear)
            .listRowInsets(EdgeInsets())
        }

        let p = model.accountProviders
        if mode != .reset, ways.isEmpty, p.anyWeb || p.passkey {
            Section {
                HStack(spacing: 10) {
                    VStack { Divider() }
                    Text("或").font(.footnote).foregroundStyle(.secondary)
                    VStack { Divider() }
                }
                .listRowBackground(Color.clear)
                .listRowSeparator(.hidden)
                .listRowInsets(EdgeInsets(top: 0, leading: 8, bottom: 0, trailing: 8))
                if p.passkey {
                    oauthButton(.passkey, title: "使用 Passkey 登录")
                }
                if p.github {
                    oauthButton(.github, title: "使用 GitHub 登录")
                }
                if p.google {
                    oauthButton(.google, title: "使用 Google 登录")
                }
                if p.discord {
                    oauthButton(.discord, title: "使用 Discord 登录")
                }
                if p.x {
                    oauthButton(.x, title: "使用 X 登录")
                }
                if p.vercel {
                    oauthButton(.vercel, title: "使用 Vercel 登录")
                }
            }
            .listSectionSpacing(.compact)
        }

        if currentWay == .email {
            Section {
                Button(mode == .reset ? "返回登录" : "忘记密码？") {
                    mode = mode == .reset ? .signIn : .reset
                    model.accountError = nil
                    note = nil
                }
                .font(.footnote)
                .frame(maxWidth: .infinity)
                .listRowBackground(Color.clear)
            }
        }
    }

    @ViewBuilder private var footer: some View {
        if let err = model.accountError {
            Text(model.accountErrorKind == .unverified ? "邮箱还没验证：打开验证邮件里的链接后再登录。" : err).foregroundStyle(.red)
        } else if mode != .signIn, !password2.isEmpty, password != password2 {
            Text("两次输入的密码不一样").foregroundStyle(.red)
        } else if let note {
            Text(note).foregroundStyle(.green)
        } else if currentWay == .email {
            switch mode {
            case .signIn: Text("第一次连接时，在电脑上点「允许」")
            case .register: Text("注册后去邮箱点验证链接，验证过才能登录。")
            case .reset: Text("填写注册时的邮箱，我们会发一个设置新密码的链接。")
            }
        } else {
            switch mode {
            case .signIn: Text("第一次连接时，在电脑上点「允许」")
            case .register: Text("请妥善保存密码，注册后建议绑定其他登录方式。")
            case .reset: EmptyView()
            }
        }
    }

    private var actionTitle: String {
        switch (currentWay, mode) {
        case (.email, .signIn), (.username, .signIn): return "登录"
        case (.email, .register): return "注册"
        case (.username, .register): return "注册并登录"
        case (.email, .reset): return "发送重设链接"
        case (.username, .reset): return "返回登录"
        }
    }

    /// The link went out: where to, and a way to send it again.
    @ViewBuilder private func sentSections(_ kind: String) -> some View {
        Section {
            VStack(spacing: 12) {
                Image(systemName: "envelope.badge")
                    .font(.system(size: 40))
                    .foregroundStyle(.tint)
                Text(kind == "verify" ? "查收验证邮件" : "查收邮件").font(.title3.weight(.semibold))
                Text(kind == "verify" ? "验证邮件已发到 \(sentTo)，点邮件里的链接后再登录。"
                    : "重设密码的链接已发到 \(sentTo)，去邮箱打开链接设置新密码。")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
            }
            .frame(maxWidth: .infinity)
            .padding(.vertical, 12)
            .listRowBackground(Color.clear)
        } footer: {
            if let err = model.accountError {
                Text(err).foregroundStyle(.red)
            } else if let note {
                Text(note).foregroundStyle(.green)
            }
        }
        Section {
            if kind == "verify" {
                Button {
                    resend()
                } label: {
                    Text("重新发送").font(.headline).frame(maxWidth: .infinity, minHeight: 36)
                }
                .glassButtonStyle()
                .buttonBorderShape(.capsule)
                .disabled(model.accountBusy)
                .listRowBackground(Color.clear)
                .listRowInsets(EdgeInsets(top: 0, leading: 0, bottom: 8, trailing: 0))
            }
            Button {
                email = sentTo
                sent = nil
                mode = .signIn
                note = nil
                model.accountError = nil
            } label: {
                Text("去登录").font(.headline).frame(maxWidth: .infinity, minHeight: 36)
            }
            .glassProminentButtonStyle()
            .buttonBorderShape(.capsule)
            .listRowBackground(Color.clear)
            .listRowInsets(EdgeInsets())
        }
    }

    private func oauthButton(_ provider: OAuthProvider, title: String) -> some View {
        Button {
            note = nil
            Task { await model.signIn(with: provider) }
        } label: {
            Group {
                if model.oauthBusy == provider {
                    ProgressView()
                } else {
                    Text(title).font(.headline)
                }
            }
            .frame(maxWidth: .infinity, minHeight: 36)
        }
        .glassButtonStyle()
        .buttonBorderShape(.capsule)
        .disabled(model.accountBusy || model.oauthBusy != nil)
        .listRowBackground(Color.clear)
        .listRowSeparator(.hidden)
        .listRowInsets(EdgeInsets(top: 6, leading: 0, bottom: 6, trailing: 0))
    }

    private func resend() {
        note = nil
        let to = sentTo.isEmpty ? email : sentTo
        Task {
            if await model.emailResend(email: to) {
                sentTo = to.trimmingCharacters(in: .whitespaces).lowercased()
                sent = "verify"
                note = "已重新发送"
            }
        }
    }

    private func submit() {
        note = nil
        Task {
            if currentWay == .email {
                let e = email.trimmingCharacters(in: .whitespaces).lowercased()
                switch mode {
                case .reset:
                    if await model.emailForgot(email: e) {
                        sentTo = e
                        sent = "reset"
                        mode = .signIn
                    }
                case .register:
                    if await model.emailRegister(email: e, password: password) {
                        sentTo = e
                        sent = "verify"
                        password2 = ""
                        mode = .signIn
                    } else if model.accountErrorKind == .taken {
                        mode = .signIn // the message says to sign in; the form is ready for it
                    }
                case .signIn:
                    if await model.emailSignIn(email: e, password: password) {
                        password = ""
                    } else if model.accountErrorKind == .unverified {
                        sentTo = e
                    }
                }
                return
            }
            switch mode {
            case .reset:
                mode = .signIn
                return
            case .signIn, .register:
                if await model.signIn(username: username, password: password, register: mode == .register) {
                    password = ""
                    password2 = ""
                }
            }
        }
    }
}

/// 登录记录: the account's latest sign-ins, with the device, time, way, address and place.
private struct SignInHistorySection: View {
    @EnvironmentObject private var model: AppModel
    @State private var all = false
    private let shown = 6

    var body: some View {
        let list = all ? model.signIns : Array(model.signIns.prefix(shown))
        Section {
            ForEach(list) { s in
                HStack(spacing: 12) {
                    Image(systemName: s.symbol)
                        .foregroundStyle(s.thisDevice ? Color.accentColor : Color.secondary)
                        .frame(width: 28)
                    VStack(alignment: .leading, spacing: 2) {
                        HStack(spacing: 6) {
                            Text(s.deviceName.isEmpty ? "未命名设备" : s.deviceName).lineLimit(1)
                            if s.thisDevice {
                                Text("本机")
                                    .font(.caption2.weight(.semibold))
                                    .foregroundStyle(Color.accentColor)
                                    .padding(.horizontal, 6)
                                    .padding(.vertical, 1)
                                    .background(Color.accentColor.opacity(0.12), in: Capsule())
                            }
                        }
                        Text(detail(s))
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                            .lineLimit(2)
                    }
                }
            }
            if model.signIns.count > shown {
                Button(all ? "收起" : "显示全部 \(model.signIns.count) 条") { all.toggle() }
                    .font(.subheadline)
            }
        } footer: {
            Text("不认识的登录：移除那台设备，再修改密码。")
        }
    }

    private func detail(_ s: SignInRecord) -> String {
        var parts = [when(s.at)]
        for p in [s.way, s.ip, s.location] where !p.isEmpty { parts.append(p) }
        return parts.joined(separator: " · ")
    }

    private func when(_ d: Date) -> String {
        let cal = Calendar.current
        let time = d.formatted(.dateTime.hour(.twoDigits(amPM: .omitted)).minute(.twoDigits))
        if cal.isDateInToday(d) { return "今天 \(time)" }
        if cal.isDateInYesterday(d) { return "昨天 \(time)" }
        let y = cal.component(.year, from: d), m = cal.component(.month, from: d), day = cal.component(.day, from: d)
        if y == cal.component(.year, from: Date()) { return "\(m)月\(day)日 \(time)" }
        return "\(y)年\(m)月\(day)日 \(time)"
    }
}

/// The ways to sign in, in a sheet that closes once signed in: from 设置 and under the computers.
private struct SignInSheet: ViewModifier {
    @EnvironmentObject private var model: AppModel
    @Binding var shown: Bool

    func body(content: Content) -> some View {
        content
            .sheet(isPresented: $shown) {
                NavigationStack {
                    SignInForm()
                        .toolbar {
                            ToolbarItem(placement: .cancellationAction) {
                                Button("关闭") { shown = false }
                            }
                        }
                }
                .presentationDetents([.large])
                .presentationDragIndicator(.visible)
            }
            .onChange(of: model.signedIn) { _, on in if on { shown = false } }
            .onChange(of: model.tailnet.running) { _, on in if on { shown = false } }
    }
}

extension View {
    func signInSheet(_ shown: Binding<Bool>) -> some View { modifier(SignInSheet(shown: shown)) }
}

/// The sign-in's first page: no fields, the app's icon, up to three large buttons, the other ways as a
/// row of small icon buttons, and the service's terms at the foot. No email or password: those ways are
/// off in the app (the form behind still shows when the service takes no other way).
private struct SignInHome: View {
    @EnvironmentObject private var model: AppModel
    let ways: [(OAuthProvider, String)]

    var body: some View {
        ScrollView {
            VStack(spacing: 0) {
                ZStack {
                    RoundedRectangle(cornerRadius: 14, style: .continuous)
                        .fill(Color(red: 0.07, green: 0.07, blue: 0.08))
                    Image("LaunchLogo").resizable().scaledToFit()
                }
                .frame(width: 60, height: 60)
                .accessibilityHidden(true)
                .padding(.top, 12)

                if model.usingExisting {
                    Text("用原来的方式登录")
                        .font(.title2.weight(.bold))
                        .padding(.top, 16)
                    Text("登录后，\(SignInRecord.wayName(model.newWay?.provider ?? "")) 也会绑上，以后两种方式都能用")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                        .padding(.top, 6)
                        .padding(.bottom, 20)
                } else if model.tailnet.running {
                    Text(say("登录 AnyRemote 账号", "Sign in to AnyRemote"))
                        .font(.title2.weight(.bold))
                        .padding(.top, 16)
                    Text(say("同一账号的电脑和手机会自动互信，连接时免认证、无需配对", "Devices on the same account trust each other automatically"))
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                        .padding(.top, 6)
                        .padding(.bottom, 12)
                } else {
                Text(say("连接你的电脑", "Connect your computer"))
                    .font(.title2.weight(.bold))
                    .padding(.top, 16)
                Text(say("两边登录同一个 Tailscale 账号", "Use the same Tailscale account on both"))
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .padding(.top, 6)

                // Tailscale: what reaches the computer from anywhere, so the one big button.
                Button {
                    Task { _ = await model.signIn(with: .tailscale) }
                } label: {
                    HStack(spacing: 10) {
                        Image(systemName: "circle.grid.3x3.fill")
                        Text(say("用 Tailscale 登录", "Sign in with Tailscale"))
                    }
                    .font(.headline)
                    .frame(maxWidth: .infinity, minHeight: 54)
                }
                .buttonStyle(.borderedProminent)
                .buttonBorderShape(.roundedRectangle(radius: 16))
                .tint(.primary)
                .foregroundStyle(Color(.systemBackground))
                .padding(.top, 24)

                HStack(spacing: 10) {
                    Rectangle().fill(Color(.separator)).frame(height: 0.5)
                    Text(say("或者登录 AnyRemote 账号", "Or sign in to AnyRemote"))
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .fixedSize()
                    Rectangle().fill(Color(.separator)).frame(height: 0.5)
                }
                .padding(.top, 26)
                }

                Group {
                    if ways.isEmpty, model.accountProvidersState == .failed {
                        Button("连不上账号服务，重试") {
                            Task { await model.retryAccountProviders() }
                        }
                        .font(.subheadline)
                        .frame(minHeight: 76)
                    } else if ways.isEmpty {
                        ProgressView()
                            .frame(minHeight: 76)
                            .accessibilityLabel("正在加载登录方式")
                    } else {
                        HStack(alignment: .top, spacing: 0) {
                            ForEach(ways, id: \.0) { way in
                                Button { go(way.0) } label: {
                                    VStack(spacing: 7) {
                                        ZStack {
                                            Circle().fill(Color(.secondarySystemGroupedBackground))
                                            if model.oauthBusy == way.0 { ProgressView() } else {
                                                icon(way.0)
                                                    .foregroundStyle(Color.primary)
                                                    .scaleEffect(1.2)
                                            }
                                        }
                                        .frame(width: 54, height: 54)
                                        .shadow(color: .black.opacity(0.06), radius: 2, y: 1)
                                        Text(way.0 == .passkey ? say("通行密钥", "Passkey") : way.1)
                                            .font(.caption)
                                            .foregroundStyle(.secondary)
                                        if model.lastSignInWay == way.0.rawValue {
                                            Text("上次使用")
                                                .font(.caption2.weight(.medium))
                                                .foregroundStyle(Color.accentColor)
                                        }
                                    }
                                    .frame(maxWidth: .infinity)
                                    .contentShape(Rectangle())
                                }
                                .buttonStyle(.bouncy)
                                .accessibilityLabel("使用 \(way.1) 登录" + (model.lastSignInWay == way.0.rawValue ? "，上次使用" : ""))
                            }
                        }
                        .disabled(model.accountBusy || model.oauthBusy != nil)
                    }
                }
                .padding(.top, 14)

                if let err = model.accountError {
                    Text(err)
                        .font(.footnote)
                        .foregroundStyle(.red)
                        .padding(.top, 12)
                }

                NavigationLink {
                    OwnNetworksView()
                } label: {
                    Text(say("用自己的网络（Headscale、WireGuard 等）", "Use your own network (Headscale, WireGuard…)"))
                        .font(.subheadline)
                }
                .padding(.top, 26)

                HStack(spacing: 4) {
                    Text("继续即表示同意")
                    if let terms = URL(string: AppModel.accountService + "/terms") {
                        Link("服务条款", destination: terms)
                    }
                    Text("和")
                    if let privacy = URL(string: AppModel.accountService + "/privacy") {
                        Link("隐私政策", destination: privacy)
                    }
                }
                .font(.caption)
                .foregroundStyle(Color(.tertiaryLabel))
                .padding(.top, 36)
                .padding(.bottom, 16)
            }
            .padding(.horizontal, 24)
            .frame(maxWidth: 480)
            .frame(maxWidth: .infinity)
        }
        .background(Color(.systemGroupedBackground))
    }

    private func go(_ provider: OAuthProvider) {
        Task { await model.signIn(with: provider) }
    }

    @ViewBuilder private func icon(_ provider: OAuthProvider) -> some View {
        switch provider {
        case .passkey: Image(systemName: "person.badge.key.fill").font(.system(size: 17))
        case .github: Image("BrandGitHub").resizable().scaledToFit().frame(width: 18, height: 18)
        case .google: Image("BrandGoogle").resizable().scaledToFit().frame(width: 18, height: 18)
        case .apple: Image(systemName: "apple.logo").font(.system(size: 19))
        case .discord: Image("BrandDiscord").resizable().scaledToFit().frame(width: 20, height: 20)
        case .x: Image(systemName: "xmark").font(.system(size: 16))
        case .tailscale: Image(systemName: "network").font(.system(size: 17))
        case .vercel: Image("BrandVercel").resizable().scaledToFit().frame(width: 17, height: 17)
        }
    }
}

/// A way to sign in that no account has yet. One person has one account, and the ways are only doors into
/// it, so the page asks before it makes a second one.
private struct NewWayView: View {
    @EnvironmentObject private var model: AppModel
    let way: AccountStatus.NewWay

    var body: some View {
        let name = SignInRecord.wayName(way.provider)
        Form {
            Section {
                VStack(alignment: .leading, spacing: 8) {
                    Text("以前用过 AnyRemote 吗？").font(.title2.weight(.bold))
                    Text("这是你第一次用 \(name)\(way.label.map { "（\($0)）" } ?? " ")登录。以前用别的方式登录过，就选「以前用过」。")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
                .listRowBackground(Color.clear)
                .listRowInsets(EdgeInsets(top: 8, leading: 4, bottom: 8, trailing: 4))
            }
            Section {
                choice("以前用过", "用原来的方式登录一次") { model.useExistingAccount() }
                choice("第一次用", "直接开始") { Task { await model.createNewAccount() } }
            } footer: {
                if let err = model.accountError {
                    Text(err).foregroundStyle(.red)
                } else if model.accountBusy {
                    ProgressView().frame(maxWidth: .infinity).padding(.top, 8)
                }
            }
            .disabled(model.accountBusy)
        }
    }

    private func choice(_ title: String, _ sub: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack {
                VStack(alignment: .leading, spacing: 3) {
                    Text(title).font(.body.weight(.semibold)).foregroundStyle(Color.primary)
                    Text(sub).font(.subheadline).foregroundStyle(Color.secondary)
                }
                Spacer()
                Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
            }
            .padding(.vertical, 4)
        }
    }
}

/// Another device asks to join the account; asked over whatever is on screen.
struct ApprovalAlert: ViewModifier {
    @EnvironmentObject private var model: AppModel
    @State private var dismissed: Set<String> = []

    private var current: PendingApproval? { model.approvals.first { !dismissed.contains($0.id) } }

    func body(content: Content) -> some View {
        content.alert(
            "「\(current?.deviceName.isEmpty == false ? current!.deviceName : "新设备")」想加入你的账号",
            isPresented: Binding(get: { current != nil }, set: { if !$0, let c = current { dismissed.insert(c.id) } })
        ) {
            if let a = current {
                Button("批准") { Task { await model.approve(a) } }
                Button("拒绝", role: .destructive) { Task { await model.deny(a) } }
                Button("稍后", role: .cancel) { dismissed.insert(a.id) }
            }
        } message: {
            Text("先确认那台设备上显示的也是 \(current?.code ?? "")。")
        }
    }
}

/// The account's picture in a circle, else the first letter of its name, else a person.
struct AccountAvatar: View {
    @EnvironmentObject private var model: AppModel
    var size: CGFloat

    var body: some View {
        ZStack {
            if model.signedIn, let img = model.avatar {
                Image(uiImage: img).resizable().scaledToFill()
            } else {
                Circle().fill(Color.accentColor.gradient)
                if model.signedIn, let first = model.accountName.first {
                    Text(String(first).uppercased())
                        .font(.system(size: size * 0.42, weight: .semibold))
                        .foregroundStyle(.white)
                } else {
                    Circle().fill(Color(.systemGray3))
                    Image(systemName: "person.fill")
                        .font(.system(size: size * 0.4))
                        .foregroundStyle(.white)
                }
            }
        }
        .frame(width: size, height: size)
        .clipShape(Circle())
        .accessibilityLabel("头像")
    }
}

/// 个人资料: the picture (pick one from Photos, or remove it) and the nickname.
private struct ProfileSection: View {
    @EnvironmentObject private var model: AppModel
    @State private var photo: PhotosPickerItem?
    @State private var name = ""
    @State private var editing = false

    var body: some View {
        Section {
            HStack {
                Text("昵称")
                TextField("没有设置", text: $name, onEditingChanged: { if $0 { editing = true } })
                    .multilineTextAlignment(.trailing)
                    .accessibilityLabel("昵称")
                    .submitLabel(.done)
                    .onSubmit { save() }
                if editing {
                    Button("保存") { save() }
                        .buttonStyle(.borderless)
                        .disabled(model.accountBusy)
                }
            }
        } header: { // over the name's own rounded box
            VStack(spacing: 10) {
                AccountAvatar(size: 84)
                    .overlay { if model.accountBusy { ProgressView() } }
                HStack(spacing: 20) {
                    PhotosPicker(selection: $photo, matching: .images) {
                        Text("更换头像")
                    }
                    if model.account?.avatarURL.isEmpty == false {
                        Button("移除头像", role: .destructive) { Task { await model.setAccountAvatar(nil) } }
                    }
                }
                .font(.body)
                .buttonStyle(.borderless)
            }
            .frame(maxWidth: .infinity)
            .padding(.bottom, 12)
            .textCase(nil)
        } footer: {
            Text("只在你自己的设备上显示")
        }
        .disabled(model.account?.active != true)
        .onAppear(perform: load)
        .onChange(of: model.account?.name) { _, _ in if !editing { load() } }
        .onChange(of: photo) { _, item in
            guard let item else { return }
            Task {
                // Photos are often HEIC, which the core can't read: hand it a JPEG.
                if let data = try? await item.loadTransferable(type: Data.self),
                   let jpeg = UIImage(data: data)?.jpegData(compressionQuality: 0.9) {
                    await model.setAccountAvatar(jpeg)
                }
                photo = nil
            }
        }
    }

    private func load() {
        name = model.account?.nameSet == true ? (model.account?.name ?? "") : ""
    }

    private func save() {
        Task {
            if await model.setAccountName(name) {
                editing = false
            }
        }
    }
}
