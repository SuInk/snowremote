import PhotosUI
import SwiftUI

/// 设置: the account, then what goes for this phone whatever computer it is on. What is a computer's own
/// (how it shows, 画质, 声音…) is in its 编辑 page.
struct MeView: View {
    @EnvironmentObject private var model: AppModel
    @EnvironmentObject private var updates: AppStoreUpdates
    @AppStorage(StreamPip.autoKey) private var autoPip = true

    static let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""

    private var deviceCount: Int {
        if model.grouped, let devices = model.group?.devices, !devices.isEmpty {
            return devices.count
        }
        if model.computers.mine.isEmpty, !model.grouped, model.tailnet.running, !model.tailnet.onlinePeers.isEmpty {
            return 1 + model.tailnet.onlinePeers.count
        }
        return 1 + model.computers.mine.count
    }

    @State private var pairing = false

    var body: some View {
        NavigationStack {
            List {
                Section {
                    NavigationLink {
                        MyDevicesView()
                    } label: {
                        LabeledContent {
                            if deviceCount > 0 {
                                Text("\(deviceCount)")
                            }
                        } label: {
                            Label {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text("设备互联")
                                    Text("设备组、Tailscale、WireGuard").font(.footnote).foregroundStyle(Color.secondary)
                                }
                            } icon: { Image(systemName: "laptopcomputer.and.iphone") }
                        }
                    }
                    Button { pairing = true } label: {
                        Label("关联新设备…", systemImage: "link.badge.plus")
                    }
                }

                Section {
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
                            if let release = updates.reminder {
                                Text(say("可更新至 \(release.displayVersion)", "Update to \(release.displayVersion)"))
                                    .foregroundStyle(Color.accentColor)
                            } else {
                                Text(Self.version)
                            }
                        } label: {
                            Label("关于 SnowRemote", systemImage: "info.circle")
                        }
                    }
                }
            }
            .navigationTitle("设置")
            .toolbarTitleDisplayMode(.inlineLarge)
            .pairSheet($pairing)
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

struct AccountsSection: View {
    @EnvironmentObject private var model: AppModel
    @State private var pairing = false
    var body: some View {
        Section {
            Button { pairing = true } label: { Label("关联设备", systemImage: "link") }
            NavigationLink { NetworkAccountsView() } label: {
                Label("跨网连接", systemImage: "network")
            }
        }.pairSheet($pairing)
    }
}

private let pairGreen = Color(red: 0.04, green: 0.61, blue: 0.44)

/// Linked devices and the local phone, even before its first pairing.
private struct MyDevicesView: View {
    @EnvironmentObject private var model: AppModel
    @State private var editingComputer: EditedComputer?
    @State private var editingDevice: GroupDevice?
    @State private var pairing = false
    @State private var removing: GroupDevice?
    @State private var localIPs: [String] = []
    @State private var copiedIP = ""

    private func deviceIPList(for id: String) -> [String] {
        var ips: [String] = []
        if let c = model.computers.mine.first(where: { $0.id == id }) {
            let raw = c.nearby?.endpoint ?? c.saved?.endpoints ?? ""
            ips.append(contentsOf: raw.split(separator: ",").map { FoundService.address(String($0)) }
                .filter { !$0.isEmpty && $0 != "127.0.0.1" && !$0.hasSuffix(".group.invalid") })
        }
        if let peer = model.tailnet.onlinePeers.first(where: { $0.id == id }) {
            ips.append(contentsOf: peer.ips.filter { !$0.isEmpty && $0 != "127.0.0.1" && !$0.hasSuffix(".group.invalid") })
        }
        var seen = Set<String>()
        return ips.filter { seen.insert($0).inserted }
    }

    private func copyIP(_ ip: String) {
        UIPasteboard.general.string = ip
        copiedIP = ip
        Task {
            try? await Task.sleep(for: .seconds(1.5))
            if copiedIP == ip { copiedIP = "" }
        }
    }

    private var thisDevice: GroupDevice {
        GroupDevice(id: model.deviceID, name: UIDevice.current.userInterfaceIdiom == .pad ? "iPad" : "iPhone",
                    platform: "ios", isSelf: true, online: true)
    }

    private var rows: [GroupDevice] {
        var devices = model.group?.devices ?? []
        if devices.isEmpty {
            devices = model.computers.mine.map {
                GroupDevice(id: $0.id, name: $0.name, platform: "desktop", online: $0.found)
            }
            if devices.isEmpty && model.tailnet.running {
                devices = model.tailnet.onlinePeers.map {
                    GroupDevice(id: $0.id, name: $0.name, platform: $0.os?.lowercased() ?? "", online: true)
                }
            }
        }
        return GroupDevice.ordered(devices, local: thisDevice)
    }

    private func edit(_ d: GroupDevice) {
        if d.isPhone {
            editingDevice = d
        } else {
            editingComputer = EditedComputer(id: d.id, name: model.title(d))
        }
    }

    private func showCode() {
        if model.group?.request == nil && model.group?.code == nil {
            model.groupCommand("create")
        }
        pairing = true
    }

    @ViewBuilder
    private func actions(for d: GroupDevice, ips: [String], current: Bool) -> some View {
        Button { edit(d) } label: { Label("编辑", systemImage: "pencil") }
        ForEach(ips, id: \.self) { ip in
            Button { copyIP(ip) } label: { Label("复制 \(ip)", systemImage: "doc.on.doc") }
        }
        if !d.id.isEmpty {
            Button { UIPasteboard.general.string = d.id } label: {
                Label("复制设备编号", systemImage: "number")
            }
        }
        if current || model.retainedHost(d.id) {
            Button {
                if current { model.disconnect() } else { model.core?.disconnectRetained(d.id) }
            } label: { Label("断开连接", systemImage: "xmark.circle") }
        }
        if model.grouped {
            Button(role: .destructive) { removing = d } label: {
                Label(d.isSelf ? "退出设备组" : "移除设备", systemImage: d.isSelf ? "rectangle.portrait.and.arrow.right" : "trash")
            }
        }
    }

    private func deviceRow(_ d: GroupDevice, online: Bool, ips: [String]) -> some View {
        let title = model.title(d)
        let current = model.connection.phase == .connected && model.connection.host.hostID == d.id
        let connected = current || model.retainedHost(d.id)
        let status = d.isSelf ? "本机" : connected ? "已连接" : online ? "在线" : "离线"
        return HStack(spacing: 8) {
            Button { edit(d) } label: {
                HStack(spacing: 12) {
                    Image(systemName: d.isPhone ? d.symbol : "desktopcomputer")
                        .font(.system(size: 26, weight: .light)).frame(width: 32)
                        .foregroundStyle(.secondary)
                    VStack(alignment: .leading, spacing: 4) {
                        Text(title.isEmpty ? "设备" : title).font(.body.weight(.medium)).lineLimit(1)
                        HStack(spacing: 5) {
                            if !d.isSelf && (connected || online) { Circle().fill(pairGreen).frame(width: 6, height: 6) }
                            Text(status)
                            if !d.isPhone && model.upgradeForPairing(d.id) { Text("· 升级电脑端可用匹配码") }
                            if !d.isPhone && model.unlockSaved.contains(d.id) { Image(systemName: "key.fill") }
                        }.font(.caption).foregroundStyle(.secondary)
                    }
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .contextMenu { actions(for: d, ips: ips, current: current) }
            if d.isSelf {
                Button(action: showCode) {
                    Text("查看匹配码").font(.subheadline.weight(.medium)).lineLimit(1)
                        .padding(.horizontal, 13).padding(.vertical, 8)
                        .background(pairGreen, in: Capsule()).foregroundStyle(.white)
                }.buttonStyle(.plain).fixedSize()
            }
            Menu { actions(for: d, ips: ips, current: current) } label: {
                Image(systemName: "ellipsis").rotationEffect(.degrees(90))
                    .foregroundStyle(.secondary).frame(width: 34, height: 44).contentShape(Rectangle())
            }.accessibilityLabel("\(title)的更多操作")
        }
        .frame(minHeight: 56)
        .listRowInsets(EdgeInsets(top: 7, leading: 16, bottom: 7, trailing: 4))
        .swipeActions {
            if !d.isSelf && model.grouped { Button("移除", role: .destructive) { removing = d } }
        }
    }

    var body: some View {
        let online = Set(model.computers.mine.filter(\.found).map(\.id))
        let tsIPs = model.tailnet.running ? (model.tailnet.ips ?? []) : []
        let st = model.tailnet

        List {
            Section {
                ForEach(rows) { d in
                    deviceRow(d, online: d.online || online.contains(d.id),
                              ips: d.isSelf ? Array(Set(localIPs + tsIPs)).sorted() : deviceIPList(for: d.id))
                }
                Button { pairing = true } label: {
                    Label("关联新设备…", systemImage: "link.badge.plus")
                }
            } header: {
                Text("设备组")
            } footer: {
                Text("在一台设备上查看匹配码，在另一台设备上输入 6 位数字即可一步直连。")
            }

            Section {
                ShareLink(item: URL(string: "https://snowremote.com")!,
                          message: Text("在电脑打开下载 SnowRemote：https://snowremote.com")) {
                    Label("发送电脑端下载链接", systemImage: "square.and.arrow.up")
                }
                Button {
                    copyIP("https://snowremote.com")
                } label: {
                    LabeledContent {
                        HStack(spacing: 6) {
                            Text("snowremote.com").font(.callout).foregroundStyle(.secondary)
                            if copiedIP == "https://snowremote.com" {
                                Image(systemName: "checkmark").font(.caption.weight(.semibold)).foregroundStyle(.green)
                            }
                        }
                    } label: {
                        Label("复制官网网址", systemImage: "doc.on.doc")
                    }
                }
                .buttonStyle(.plain)
            } header: {
                Text("电脑端下载")
            } footer: {
                Text("在电脑浏览器访问 snowremote.com 下载 macOS、Windows 或 Linux 客户端。")
            }

            Section {
                if let a = model.tailnetShown {
                    NavigationLink {
                        TailnetAccountView()
                    } label: {
                        HStack(spacing: 12) {
                            TailnetAvatar(account: a, size: 40)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(a.title)
                                Text(a.detail).font(.footnote).foregroundStyle(Color.secondary)
                            }
                            .lineLimit(1)
                            if model.tailnetLeaving || model.tailnetOn && st.state == "starting" {
                                Spacer(minLength: 0)
                                ProgressView()
                            }
                        }
                    }
                } else {
                    Button { model.tailnetLogin() } label: {
                        HStack {
                            VStack(alignment: .leading, spacing: 2) {
                                Text("登录 Tailscale")
                                Text("用 Google、GitHub、Apple 等").font(.footnote).foregroundStyle(Color.secondary)
                            }
                            if model.tailnetWantLogin || model.tailnetLeaving {
                                Spacer(minLength: 0)
                                ProgressView()
                            }
                        }
                    }
                    .disabled(model.tailnetLeaving)
                    NavigationLink {
                        HeadscaleSignInView()
                    } label: {
                        VStack(alignment: .leading, spacing: 2) {
                            Text("用自建服务器")
                            Text("自己用 Headscale 搭的").font(.footnote).foregroundStyle(Color.secondary)
                        }
                    }
                    .disabled(model.tailnetLeaving)
                }
            } header: {
                Text("Tailscale")
            }

            Section("其他网络") {
                NavigationLink {
                    WireGuardSettingsView()
                } label: {
                    LabeledContent {
                        Text(model.wireguardOn ? "已开启" : "未开启")
                    } label: {
                        Label("WireGuard", systemImage: "lock.shield")
                    }
                }
                OtherNetworksLink()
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
        .navigationTitle("设备互联")
        .navigationBarTitleDisplayMode(.inline)
        .pairSheet($pairing)
        .onAppear { localIPs = Self.systemIPs() }
        .refreshable {
            localIPs = Self.systemIPs()
        }
        .sheet(item: $editingComputer) { c in
            ComputerEditView(id: c.id, name: c.name)
        }
        .sheet(item: $editingDevice) { d in
            let ips = d.isSelf ? Array(Set(localIPs + tsIPs)).sorted() : deviceIPList(for: d.deviceID)
            DeviceEditSheet(device: d, ips: ips, onRemove: d.isSelf || !model.grouped ? nil : { removing = d })
        }
        .alert(removing?.isSelf == true ? "退出设备组？" : "移除「\(removing.map(model.title) ?? "")」？", isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } })) {
            Button("取消", role: .cancel) {}
            Button(removing?.isSelf == true ? "退出" : "移除", role: .destructive) {
                if let d = removing { model.groupCommand("remove", d.deviceID) }
            }
        } message: {
            Text(removing?.isSelf == true ? "退出后需重新关联才能使用设备组跨网连接。" : "移出设备组后，其他电脑同步时会断开与它的连接并撤销授权。")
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
    let device: GroupDevice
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
                    Text("SnowRemote").font(.title2.weight(.semibold))
                    let build = Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String
                    Text("版本 \(MeView.version)\(build.map { " (\($0))" } ?? "")")
                        .font(.subheadline).foregroundStyle(Color.secondary)
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, 12)
                AppStoreUpdateRow()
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
                Text("用随机安装标识统计活跃量，发送平台和版本，不含远程操作内容。")
            }
            Section {
                if let site = URL(string: "https://snowremote.com") {
                    Link("官方网站 (snowremote.com)", destination: site)
                }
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

extension View {
    func pairSheet(_ presented: Binding<Bool>) -> some View {
        sheet(isPresented: presented) { PairDevicesView() }
    }
}

private struct PairDevicesView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @State private var input = ""
    private var active: Bool { ["starting", "code", "request", "waiting"].contains(model.group?.phase ?? "") }

    var body: some View {
        NavigationStack {
            Form {
                if model.group?.phase == "paired" {
                    Section {
                        Label("已关联", systemImage: "checkmark.circle.fill").foregroundStyle(.green).font(.headline)
                        Text("回到「电脑」列表，点选要控制的电脑即可直接连接。")
                        Text("以后换网络也能从列表连接，不用重新匹配。").foregroundStyle(.secondary)
                    }
                } else if let request = model.group?.request {
                    Section {
                        Text(model.group?.name ?? "设备").font(.headline)
                        Text(request).font(.footnote.monospaced())
                        Button("允许关联") { model.groupCommand("approve", request) }
                        Button("拒绝", role: .destructive) { model.groupCommand("deny", request) }
                    } header: {
                        Text("允许加入设备组？")
                    } footer: {
                        Text("核对名称和设备编号，只允许你正在操作的设备加入。")
                    }
                } else if model.group?.phase == "waiting" {
                    Section {
                        Label("等待对方确认", systemImage: "hourglass")
                        Text("在显示匹配码的设备上核对下方编号，再点「允许关联」。")
                        LabeledContent("本机编号") { Text(model.deviceID).font(.callout.monospaced()) }
                    }
                } else if model.group?.phase == "starting" {
                    ProgressView("正在连接…")
                } else if let code = model.group?.code {
                    Section {
                        TimelineView(.periodic(from: .now, by: 1)) { tick in
                            let left = (model.group?.expires ?? 0) - Int64(tick.date.timeIntervalSince1970)
                            VStack(spacing: 12) {
                                if left > 0 {
                                    Text("\(code.prefix(3)) \(code.suffix(3))")
                                        .font(.system(size: 40, weight: .semibold, design: .monospaced))
                                        .textSelection(.enabled).minimumScaleFactor(0.7).lineLimit(1)
                                    Text(String(format: "仅可使用一次 · %lld:%02lld 后过期", left / 60, left % 60))
                                        .monospacedDigit().font(.subheadline).foregroundStyle(.secondary)
                                } else {
                                    Text("匹配码已过期，请重新生成").foregroundStyle(.secondary)
                                }
                            }.frame(maxWidth: .infinity).padding(.vertical, 16)
                        }
                        Button("重新生成") { model.groupCommand("create") }
                            .frame(maxWidth: .infinity)
                    } header: {
                        Text("本机匹配码")
                    } footer: {
                        Text("在另一台设备上点「关联设备」，输入上面的 6 位数字即可完成关联。")
                    }
                } else {
                    Section {
                        TextField("6 位匹配码", text: $input)
                            .font(.title2.monospacedDigit()).multilineTextAlignment(.center)
                            .keyboardType(.numberPad).padding(.vertical, 10)
                            .onChange(of: input) { _, value in input = DeviceGroup.matchingDigits(value) }
                        Button("关联设备") {
                            model.groupCommand("join", input)
                            input = ""
                        }
                        .frame(maxWidth: .infinity)
                        .disabled(input.count != 6)
                    } header: {
                        Text("输入另一台设备的匹配码")
                    } footer: {
                        Text("在另一台手机的「设置」→「设备互联」点「查看匹配码」，或在电脑上点「关联设备」→「生成匹配码」，输入即可完成关联。")
                    }
                    if let message = model.group?.message, !message.isEmpty {
                        Text(message).foregroundStyle(.secondary)
                    }
                    Section {
                        Button { model.groupCommand("create") } label: {
                            Label("查看本机匹配码", systemImage: "number")
                        }
                    } footer: {
                        Text("也可以让对方输入本机的匹配码，5 分钟内有效，仅可使用一次。")
                    }
                    Section {
                        ShareLink(item: URL(string: "https://snowremote.com")!,
                                  message: Text("在电脑打开下载 SnowRemote：https://snowremote.com")) {
                            Label("发送电脑端下载链接 (snowremote.com)", systemImage: "laptopcomputer.and.arrow.down")
                        }
                        Button {
                            UIPasteboard.general.string = "https://snowremote.com"
                        } label: {
                            Label("复制官网网址 snowremote.com", systemImage: "doc.on.doc")
                        }
                    } header: {
                        Text("电脑端下载")
                    } footer: {
                        Text("电脑还未安装？在电脑浏览器访问 snowremote.com 下载 macOS、Windows 或 Linux 客户端。")
                    }
                }
            }
            .tint(pairGreen)
            .navigationTitle("关联设备")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button(active ? "取消匹配" : "完成") { dismiss() } } }
            .onDisappear { model.groupCommand("dismiss") }
        }
    }
}
