import PhotosUI
import SwiftUI

/// 设置: the account, then what goes for this phone whatever computer it is on. What is a computer's own
/// (how it shows, 画质, 声音…) is in its 编辑 page.
struct MeView: View {
    @EnvironmentObject private var model: AppModel
    @EnvironmentObject private var updates: AppStoreUpdates
    @AppStorage(StreamPip.autoKey) private var autoPip = false

    static let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""

    private var deviceCount: Int {
        let devices = model.linkedDevices
        if !devices.isEmpty {
            return devices.filter { !$0.isSelf && $0.id != model.deviceID }.count + 1
        }
        if model.computers.mine.isEmpty, !model.grouped, model.tailnet.running, !model.tailnet.onlinePeers.isEmpty {
            return 1 + model.tailnet.onlinePeers.count
        }
        return 1 + model.computers.mine.count
    }


    var body: some View {
        NavigationStack {
            List {
                Section {
                    NavigationLink {
                        AccountView()
                    } label: {
                        HStack(spacing: 12) {
                            AccountAvatar(size: 40)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(model.signedIn ? model.accountName : say("登录 SnowRemote", "Sign in to SnowRemote"))
                                    .font(.body.weight(.semibold))
                                Text(model.signedIn ? (model.accountPending ? "等待设备批准" : "管理账号与设备") : (model.snowSessionEnded ? say("SnowRemote 已退出，轻点重新登录", "Signed out of SnowRemote. Tap to sign in again.") : say("登录后同步电脑列表", "Sign in to sync computers")))
                                    .font(.footnote).foregroundStyle(.secondary)
                            }
                        }.padding(.vertical, 2)
                    }
                    NavigationLink {
                        MyDevicesView()
                    } label: {
                        LabeledContent {
                            if deviceCount > 0 {
                                Text("\(deviceCount)")
                            }
                        } label: {
                            Label("设备互联", systemImage: "laptopcomputer.and.iphone")
                        }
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
                            model.pip?.setEnabled(on)
                        }
                        NavigationLink {
                            DisplayPreferencesView()
                        } label: {
                            Label(say("画面与操作", "Display and controls"), systemImage: "slider.horizontal.3")
                        }
                    } footer: {
                        Text("开启后台画中画后，切换 App 时用小窗继续看电脑。关闭后暂停画面。")
                    }
                } else {
                    Section {
                        NavigationLink {
                            DisplayPreferencesView()
                        } label: {
                            Label(say("画面与操作", "Display and controls"), systemImage: "slider.horizontal.3")
                        }
                    }
                }

                Section {
                    NavigationLink {
                        NotificationSettingsView()
                    } label: {
                        Label(say("通知设置", "Notification settings"), systemImage: "bell")
                    }
                    NavigationLink {
                        FeedbackView()
                    } label: {
                        Label("反馈", systemImage: "bubble.left.and.text.bubble.right")
                    }
                    NavigationLink {
                        AboutView()
                    } label: {
                        LabeledContent {
                            if case .migrate = updates.status {
                                Text(say("前往官网下载新版", "Get the new app")).foregroundStyle(Color.accentColor)
                            } else if case .available(let release) = updates.status {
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
            .navigationDestination(isPresented: $model.openDevicesPage) {
                MyDevicesView()
            }
            .navigationDestination(isPresented: $model.openAccountPage) {
                AccountView()
            }
        }
    }
}

/// 设置 › 画面与操作: global defaults (inherited by computers set to 跟随) and device-wide stream options.
private struct DisplayPreferencesView: View {
    @AppStorage(ControlMode.desktopKey) private var controlModeRaw = ControlMode.mouse.rawValue
    @AppStorage(JoystickAction.key) private var joystickActionRaw = JoystickAction.dual.rawValue
    @AppStorage(JoystickAction.leftKeysKey) private var leftStickKeysRaw = LeftStickKeys.wasd.rawValue
    @AppStorage(JoystickSpeed.key) private var joystickSpeedRaw = JoystickSpeed.normal.rawValue
    @AppStorage("streamQuality") private var qualityRaw = StreamQuality.auto.rawValue
    @AppStorage("remoteSound") private var sound = true
    @AppStorage("desktopPrivacy") private var privacy = true
    @AppStorage("clipboardSync") private var clipboard = true
    @AppStorage(StreamCodecPref.key) private var codecRaw = StreamCodecPref.auto.rawValue
    @AppStorage(StreamFPSPref.key) private var fpsRaw = StreamFPSPref.auto.rawValue
    @AppStorage(StreamTitlePref.key) private var titleRaw = StreamTitlePref.auto.rawValue
    @AppStorage(NetworkStatus.pinnedKey) private var networkPinned = false
    @AppStorage(StreamPip.autoKey) private var autoPip = false
    @State private var confirmingReset = false

    private var controlMode: ControlMode { ControlMode(rawValue: controlModeRaw) ?? .mouse }
    private var joystickAction: JoystickAction { JoystickAction(rawValue: joystickActionRaw) ?? .dual }

    private func resetDefaults() {
        let d = UserDefaults.standard
        for key in [
            ControlMode.desktopKey, "desktopPointer",
            JoystickAction.key, JoystickAction.leftKeysKey, JoystickSpeed.key,
            "streamQuality", "remoteSound", "desktopPrivacy", "clipboardSync",
            StreamCodecPref.key, StreamFPSPref.key, StreamTitlePref.key,
            NetworkStatus.pinnedKey, "networkPanelX", "networkPanelY", "networkPanelEdge",
            StreamPip.autoKey,
        ] {
            d.removeObject(forKey: key)
        }
        controlModeRaw = ControlMode.mouse.rawValue
        joystickActionRaw = JoystickAction.dual.rawValue
        leftStickKeysRaw = LeftStickKeys.wasd.rawValue
        joystickSpeedRaw = JoystickSpeed.normal.rawValue
        qualityRaw = StreamQuality.auto.rawValue
        sound = true
        privacy = true
        clipboard = true
        codecRaw = StreamCodecPref.auto.rawValue
        fpsRaw = StreamFPSPref.auto.rawValue
        titleRaw = StreamTitlePref.auto.rawValue
        networkPinned = false
        autoPip = false
    }

    var body: some View {
        List {
            Section {
                Picker(say("默认操作方式", "Default control mode"), selection: Binding(
                    get: { controlMode },
                    set: { controlModeRaw = $0.rawValue }
                )) {
                    ForEach(ControlMode.allCases) { m in Text(m.title).tag(m) }
                }
                if controlMode == .joystick {
                    Picker(say("默认摇杆布局", "Default joystick layout"), selection: Binding(
                        get: { joystickAction },
                        set: { joystickActionRaw = $0.rawValue }
                    )) {
                        ForEach(JoystickAction.allCases) { a in Text(a.title).tag(a) }
                    }
                    if joystickAction == .dual {
                        Picker(say("默认左摇杆按键", "Default left stick keys"), selection: Binding(
                            get: { LeftStickKeys(rawValue: leftStickKeysRaw) ?? .wasd },
                            set: { leftStickKeysRaw = $0.rawValue }
                        )) {
                            ForEach(LeftStickKeys.allCases) { k in Text(k.title).tag(k) }
                        }
                    }
                    if joystickAction.hasRightStick {
                        Picker(say("默认指针速度", "Default pointer speed"), selection: Binding(
                            get: { JoystickSpeed(rawValue: joystickSpeedRaw) ?? .normal },
                            set: { joystickSpeedRaw = $0.rawValue }
                        )) {
                            ForEach(JoystickSpeed.allCases) { sp in Text(sp.title).tag(sp) }
                        }
                    }
                }
            } header: {
                Text(say("默认操作方式", "Default controls"))
            } footer: {
                Text(say("未在「编辑电脑」中单独自定义的电脑会自动跟随这里的全局默认值。", "Computers set to Follow inherit these global defaults."))
            }

            Section {
                Picker(say("默认画质", "Default quality"), selection: Binding(
                    get: { StreamQuality(rawValue: qualityRaw) ?? .auto },
                    set: { qualityRaw = $0.rawValue }
                )) {
                    ForEach(StreamQuality.allCases) { q in Text(q.title).tag(q) }
                }
                Toggle(say("播放电脑音频", "Play computer audio"), isOn: $sound)
                Toggle(say("隐私屏保", "Privacy screen"), isOn: $privacy)
                Toggle(say("剪贴板同步", "Clipboard sync"), isOn: $clipboard)
            } header: {
                Text(say("默认画面与音频", "Default display & audio"))
            }

            Section {
                Picker(say("编码方式", "Video codec"), selection: Binding(
                    get: { StreamCodecPref(rawValue: codecRaw) ?? .auto },
                    set: { codecRaw = $0.rawValue }
                )) {
                    ForEach(StreamCodecPref.allCases) { c in Text(c.shortTitle).tag(c) }
                }
                Picker(say("帧率上限", "Frame rate"), selection: Binding(
                    get: { StreamFPSPref(rawValue: fpsRaw) ?? .auto },
                    set: { fpsRaw = $0.rawValue }
                )) {
                    ForEach(StreamFPSPref.allCases) { f in Text(f.shortTitle).tag(f) }
                }
                Picker(say("顶部屏幕名称", "Top screen title"), selection: Binding(
                    get: { StreamTitlePref(rawValue: titleRaw) ?? .auto },
                    set: { titleRaw = $0.rawValue }
                )) {
                    ForEach(StreamTitlePref.allCases) { t in Text(t.shortTitle).tag(t) }
                }
                Toggle(say("始终显示网络状态", "Always show network status"), isOn: $networkPinned)
            } header: {
                Text(say("本机显示与传输", "Device display & stream"))
            } footer: {
                Text(say("远程画面常驻帧率与延迟浮窗，拖到边缘可收起，向内滑出展开，静置自动弱化。",
                         "Keep frame rate and latency on screen. Drag to an edge to tuck, swipe inward to expand, and auto-dim when idle."))
            }

            Section {
                Button(role: .destructive) {
                    confirmingReset = true
                } label: {
                    Text(say("恢复默认配置", "Reset to defaults"))
                }
            } footer: {
                Text(say("将本页所有全局设置恢复为出厂默认值；已为单台电脑单独自定义的配置不受影响。",
                         "Reset all global settings on this page to defaults. Per-computer custom overrides are kept."))
            }
        }
        .navigationTitle(say("画面与操作", "Display and controls"))
        .navigationBarTitleDisplayMode(.inline)
        .confirmationDialog(say("恢复默认配置？", "Reset to defaults?"), isPresented: $confirmingReset, titleVisibility: .visible) {
            Button(say("恢复默认", "Reset"), role: .destructive) { resetDefaults() }
            Button(say("取消", "Cancel"), role: .cancel) {}
        } message: {
            Text(say("操作方式、画质、编码、帧率上限、音频、隐私屏保与网络浮窗等全局设置将恢复为默认值。",
                     "Global defaults for controls, quality, codec, frame rate, audio, privacy screen, and network overlay will be reset."))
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
    var body: some View {
        Section {
            NavigationLink {
                AccountView()
            } label: {
                HStack(spacing: 12) {
                    AccountAvatar(size: 40)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(model.signedIn ? model.accountName : say("登录 SnowRemote", "Sign in to SnowRemote"))
                            .font(.body.weight(.semibold))
                        Text(model.signedIn ? (model.accountPending ? "等待设备批准" : "管理账号与设备") : (model.snowSessionEnded ? say("SnowRemote 已退出，轻点重新登录", "Signed out of SnowRemote. Tap to sign in again.") : say("登录后同步电脑列表", "Sign in to sync computers")))
                            .font(.footnote).foregroundStyle(.secondary)
                    }
                }.padding(.vertical, 2)
            }
            NavigationLink { NetworkAccountsView() } label: {
                Label("跨网连接", systemImage: "network")
            }
        }
    }
}

/// Linked devices and the local phone, even before its first pairing.
private struct MyDevicesView: View {
    @EnvironmentObject private var model: AppModel
    @State private var editingComputer: EditedComputer?
    @State private var editingDevice: GroupDevice?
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
        GroupDevice(id: model.deviceID, name: model.localDeviceName,
                    platform: "ios", isSelf: true, online: true)
    }

    private var rows: [GroupDevice] {
        var devices = model.linkedDevices
        if devices.isEmpty {
            devices = model.computers.mine.map {
                GroupDevice(id: $0.id, name: $0.name, platform: "desktop", online: $0.found)
            }
            if devices.isEmpty && model.tailnet.running {
                devices = model.tailnet.onlinePeers.map {
                    GroupDevice(id: $0.id, name: $0.name, platform: $0.os?.lowercased() ?? "", online: true)
                }
            }
        } else {
            let known = Set(devices.map(\.deviceID))
            for c in model.computers.mine where !known.contains(c.id) {
                devices.append(GroupDevice(id: c.id, name: c.name, platform: "desktop", online: c.found))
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

    private func localIPTag(_ ip: String, isSelf: Bool) -> String? {
        guard isSelf, ServerRoute.of(ip) == .tailscale else { return nil }
        let builtin = model.tailnet.running ? Set(model.tailnet.ips ?? []) : []
        return builtin.contains(ip) ? "内置 Tailscale" : "系统 Tailscale"
    }

    @ViewBuilder
    private func actions(for d: GroupDevice, ips: [String], current: Bool) -> some View {
        Button { edit(d) } label: { Label("编辑", systemImage: "pencil") }
        ForEach(ips, id: \.self) { ip in
            let suffix = localIPTag(ip, isSelf: d.isSelf).map { "（\($0)）" } ?? ""
            Button { copyIP(ip) } label: { Label("复制 \(ip)\(suffix)", systemImage: "doc.on.doc") }
        }
        if current || model.retainedHost(d.id) {
            Button {
                if current { model.disconnect() } else { model.core?.disconnectRetained(d.id) }
            } label: { Label("断开连接", systemImage: "xmark.circle") }
        }
        if model.canRemoveDevice(d.deviceID, isSelf: d.isSelf) {
            Button(role: .destructive) { removing = d } label: {
                Label(d.isSelf ? "解除互联" : "移除设备", systemImage: d.isSelf ? "rectangle.portrait.and.arrow.right" : "trash")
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
                            if !d.isSelf && (connected || online) { Circle().fill(.green).frame(width: 6, height: 6) }
                            Text(status)
                            if !d.isPhone && model.unlockSaved.contains(d.id) { Image(systemName: "key.fill") }
                        }.font(.caption).foregroundStyle(.secondary)
                    }
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .contextMenu { actions(for: d, ips: ips, current: current) }
            Menu { actions(for: d, ips: ips, current: current) } label: {
                Image(systemName: "ellipsis").rotationEffect(.degrees(90))
                    .foregroundStyle(.secondary).frame(width: 34, height: 44).contentShape(Rectangle())
            }
            .tint(.secondary)
            .accessibilityLabel("\(title)的更多操作")
        }
        .frame(minHeight: 56)
        .listRowInsets(EdgeInsets(top: 7, leading: 16, bottom: 7, trailing: 4))
        .listRowSeparator(.hidden)
        .swipeActions(edge: .trailing, allowsFullSwipe: false) {
            if !d.isSelf && model.canRemoveDevice(d.deviceID) {
                Button(role: .destructive) { removing = d } label: {
                    Label("删除", systemImage: "trash")
                }
            }
            Button { edit(d) } label: {
                Label("编辑", systemImage: "pencil")
            }
            .tint(Color.accentColor)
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
            }
            Section {
                VStack(spacing: 12) {
                    DesktopDownloadCard()
                }
                .listRowInsets(EdgeInsets()).listRowBackground(Color.clear)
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
                                Text("应用内置节点，不占用系统 VPN").font(.footnote).foregroundStyle(Color.secondary)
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
                            Text("使用自建服务器")
                            Text("自建 Headscale 控制服务器").font(.footnote).foregroundStyle(Color.secondary)
                        }
                    }
                    .disabled(model.tailnetLeaving)
                }
            } header: {
                Text("内置 Tailscale")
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
        }
        .navigationTitle("设备互联")
        .navigationBarTitleDisplayMode(.inline)
        .onAppear { localIPs = Self.systemIPs() }
        .refreshable {
            localIPs = Self.systemIPs()
        }
        .sheet(item: $editingComputer) { c in
            ComputerEditView(id: c.id, name: c.name)
        }
        .sheet(item: $editingDevice) { d in
            let ips = d.isSelf ? Array(Set(localIPs + tsIPs)).sorted() : deviceIPList(for: d.deviceID)
            DeviceEditSheet(device: d, ips: ips, onRemove: d.isSelf || !model.canRemoveDevice(d.deviceID) ? nil : { removing = d })
        }
        .alert(removing?.isSelf == true ? "解除互联？" : "移除「\(removing.map(model.title) ?? "")」？", isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } })) {
            Button("取消", role: .cancel) {}
            Button(removing?.isSelf == true ? "退出" : "移除", role: .destructive) {
                if let d = removing { model.removeLinkedDevice(d.deviceID, isSelf: d.isSelf) }
            }
        } message: {
            Text(removing.map { model.removeDeviceMessage(id: $0.deviceID, isSelf: $0.isSelf) } ?? "")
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
                        TextField(device.isSelf ? AppModel.defaultDeviceName : shown, text: $name).multilineTextAlignment(.trailing)
                    } label: {
                        Label(device.isSelf ? say("本机名称", "Device name") : say("名字", "Name"), systemImage: "pencil")
                    }
                } footer: {
                    if device.isSelf {
                        Text(say("用于连接请求和内置 Tailscale。留空使用系统提供的名称。", "Shown in connection requests and built-in Tailscale. Leave blank to use the name provided by iOS."))
                    } else {
                        Text("留空就用设备原本的名字")
                    }
                }
                if !ips.isEmpty {
                    let builtinTS = device.isSelf && model.tailnet.running ? Set(model.tailnet.ips ?? []) : []
                    Section {
                        ForEach(ips, id: \.self) { ip in
                            let label: String = {
                                guard ServerRoute.of(ip) == .tailscale else { return "局域网" }
                                guard device.isSelf else { return "Tailscale" }
                                return builtinTS.contains(ip) ? "内置 Tailscale" : "系统 Tailscale"
                            }()
                            Button { copyIP(ip) } label: {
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
                        if device.isSelf {
                            model.setLocalDeviceName(name)
                        } else if name != shown {
                            model.rename(id: device.deviceID, to: name)
                        }
                        dismiss()
                    }
                }
            }
        }
        .onAppear { name = device.isSelf ? (model.computerNames[device.deviceID] ?? model.localNameOverride) : shown }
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
                if let site = URL(string: "https://snowremote.com") {
                    Link("官方网站 (snowremote.com)", destination: site)
                }
                if let repo = URL(string: "https://github.com/SuInk/snowremote") {
                    Link("开源仓库 (GitHub)", destination: repo)
                }
                if let terms = URL(string: "https://snowremote.com/terms") {
                    Link("服务条款", destination: terms)
                }
                if let privacy = URL(string: "https://snowremote.com/privacy") {
                    Link("隐私政策", destination: privacy)
                }
            }
        }
        .navigationTitle("关于")
        .navigationBarTitleDisplayMode(.inline)
    }
}

private struct DesktopDownloadCard: View {
    @State private var copied = false
    private static let websiteURL = URL(string: "https://snowremote.com")!

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                platformBadge(icon: "desktopcomputer", title: "Windows 版")
                Text("|").foregroundStyle(.quaternary)
                platformBadge(icon: "apple.logo", title: "Mac 版")
                Text("|").foregroundStyle(.quaternary)
                platformBadge(icon: "terminal", title: "Linux 版")
            }
            .font(.caption)
            .foregroundStyle(.secondary)

            Text("前往「SnowRemote」官网下载电脑版")
                .font(.footnote)
                .foregroundStyle(.secondary)
                .padding(.top, 2)

            HStack {
                Link("snowremote.com", destination: Self.websiteURL)
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(.primary)
                Spacer()
                Button(copied ? "已复制" : "复制网址") {
                    UIPasteboard.general.string = Self.websiteURL.absoluteString
                    copied = true
                    DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) {
                        copied = false
                    }
                }
                .font(.caption.weight(.medium))
                .foregroundStyle(.secondary)
                .buttonStyle(.plain)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 16)
        .padding(.vertical, 14)
        .background(Color(uiColor: .secondarySystemFill), in: RoundedRectangle(cornerRadius: 16))
    }

    private func platformBadge(icon: String, title: String) -> some View {
        HStack(spacing: 4) {
            Image(systemName: icon)
            Text(title)
        }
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
        .navigationTitle("SnowRemote 账号")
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
    @State private var editingProfile = false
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
                Text("永久删除账号及所有关联数据，操作不可恢复。")
            }
        }
        .easyRefresh { await model.refreshAccount(showError: true) }
        .task { await model.refreshAccount(showError: true) }
        .alert("退出登录？", isPresented: $confirmSignOut) {
            Button("取消", role: .cancel) {}
            Button("退出", role: .destructive) { Task { await model.signOut() } }
        } message: {
            Text("退出后仍可在同一 Wi-Fi 下通过电脑端「允许」弹窗直连。")
        }
        .sheet(isPresented: $changePassword) { ChangePasswordSheet() }
        .sheet(isPresented: $editingProfile) { ProfileEditSheet() }
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                if model.account?.active == true {
                    Button("编辑") { editingProfile = true }
                }
            }
        }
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
                            Button("移除", role: .destructive) { kicking = d }
                                .buttonStyle(.borderless)
                                .font(.subheadline)
                                .disabled(model.accountBusy)
                        }
                    }
                    .swipeActions {
                        if !d.isSelf {
                            Button("移除设备", role: .destructive) { kicking = d }
                        }
                    }
                }
            } header: {
                Text("登录的设备")
            } footer: {
                Text("SnowRemote 账号用于设备自动互信；跨网连接请在「设备互联」使用内置 Tailscale 或 WireGuard。")
            }
            .alert("从账号移除「\(kicking.map { let t = model.title($0); return t.isEmpty ? "设备" : t } ?? "")」？",
                   isPresented: Binding(get: { kicking != nil }, set: { if !$0 { kicking = nil } })) {
                Button("取消", role: .cancel) {}
                Button("移除", role: .destructive) {
                    if let d = kicking { Task { await model.removeFromAccount(d) } }
                }
            } message: {
                Text("该设备会退出账号，之后不再自动免确认直连。")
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
        let missing = [("Apple", "apple", p.apple), ("GitHub", "github", p.github), ("Google", "google", p.google),
                       ("X", "x", p.x)].filter { $0.2 && model.account?.identity($0.1) == nil }.map(\.0) + (p.passkey ? ["Passkey"] : [])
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
            if !adding, model.account?.identity("discord") != nil {
                row(provider: "discord", title: "Discord", symbol: "bubble.left.and.bubble.right.fill", available: false) {}
            }
            if model.accountProviders.x || model.account?.identity("x") != nil {
                row(provider: "x", title: "X", symbol: "xmark", available: model.accountProviders.x) {
                    Task { await model.signIn(with: .x, link: true) }
                }
            }
            if !adding, model.account?.identity("vercel") != nil {
                row(provider: "vercel", title: "Vercel", symbol: "triangle.fill", available: false) {}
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
                        .navigationTitle(say("绑定登录方式或合并账号", "Link or merge accounts"))
                        .navigationBarTitleDisplayMode(.inline)
                } label: {
                    HStack(spacing: 12) {
                        Image(systemName: "plus").foregroundStyle(Color.accentColor).frame(width: 28)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(say("绑定登录方式或合并账号", "Link or merge accounts"))
                            Text(missing.joined(separator: "、")).font(.subheadline).foregroundStyle(Color.secondary)
                        }
                    }
                }
            }
        } header: {
            if !adding { Text(say("登录方式", "Sign-in methods")) }
        } footer: {
            if adding {
                Text(say("绑定另一账号的登录方式，验证后可选择是否合并。", "Choose how you sign in to your other account. After verification, you can decide whether to merge."))
            } else {
                Text(ids.count <= 1 ? say("已绑定的任意登录方式均可登录此账号", "All linked methods sign in to this account.") : say("左滑可解绑，至少需保留一种登录方式", "Swipe left to unlink. Keep at least one sign-in method."))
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
                Text(say("唯一方式", "Only method")).font(.footnote).foregroundStyle(Color.secondary)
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
                Text(bound?.detail ?? say("未绑定", "Not linked"))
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
                    Button(say("绑定", "Link"), action: bind)
                        .buttonStyle(.bordered)
                        .buttonBorderShape(.capsule)
                        .disabled(model.accountBusy || model.oauthBusy != nil)
                }
            } else if only {
                Text(say("唯一方式", "Only method")).font(.footnote).foregroundStyle(Color.secondary)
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
                    Text(say("此 \(SignInMethodsSection.wayName(offer.provider)) 已关联另一个 SnowRemote 账号。合并后，以下登录方式和设备将转入当前账号。", "This \(SignInMethodsSection.wayName(offer.provider)) sign-in belongs to another SnowRemote account. The following sign-in methods and devices will move to your current account."))
                        .foregroundStyle(.secondary)
                }
                Section(say("将转入的登录方式", "Sign-in methods to transfer")) {
                    ForEach(offer.identities) { i in
                        LabeledContent(SignInMethodsSection.wayName(i.provider), value: i.detail)
                    }
                }
                if !offer.devices.isEmpty {
                    Section(say("将转入的设备", "Devices to transfer")) {
                        ForEach(Array(offer.devices.enumerated()), id: \.offset) { Text($0.element) }
                    }
                }
                Section {} footer: {
                    if let err = model.accountError {
                        Text(err).foregroundStyle(.red)
                    } else {
                        Text(say("合并后无法撤销。使用旧版应用的设备需要重新登录。", "Merging is permanent. Devices running older versions will need to sign in again."))
                    }
                }
            }
            .navigationTitle(say("合并账号？", "Merge accounts?"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button(say("取消", "Cancel")) { dismiss() }.disabled(model.accountBusy) }
                ToolbarItem(placement: .confirmationAction) {
                    if model.accountBusy {
                        ProgressView()
                    } else {
                        Button(say("确认合并", "Merge accounts")) { Task { if await model.mergeAccount() { dismiss() } } }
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
                Text("请核对请求设备上的验证码").font(.footnote).foregroundStyle(.secondary)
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
                    SecureField("当前密码", text: $old).textContentType(.password)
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
        // One button per row: GitHub, Google, Apple and Passkey. Tailscale is under 第三方服务;
        // Discord and Vercel, which the service also takes, stay off the phone to keep it short.
        if p.github { w.append((.github, "GitHub")) }
        if p.google { w.append((.google, "Google")) }
        if p.apple { w.append((.apple, "Apple")) }
        if p.passkey { w.append((.passkey, "Passkey")) }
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
            if home {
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
        .navigationBarBackButtonHidden(!home && !ways.isEmpty)
        .toolbar {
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
        note = "邮箱已验证，请输入密码登录"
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
                    SecureField("再次输入密码", text: $password2).textContentType(.newPassword)
                }
            } else {
                TextField("用户名", text: $username)
                    .textContentType(.username)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                SecureField(mode == .signIn ? "密码" : "密码（至少 8 位）", text: $password)
                    .textContentType(mode == .signIn ? .password : .newPassword)
                if mode != .signIn {
                    SecureField("再次输入密码", text: $password2)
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
                if p.x {
                    oauthButton(.x, title: "使用 X 登录")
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
            Text(model.accountErrorKind == .unverified ? "邮箱尚未验证：请先打开验证邮件中的链接后再登录。" : err).foregroundStyle(.red)
        } else if mode != .signIn, !password2.isEmpty, password != password2 {
            Text("两次输入的密码不一致").foregroundStyle(.red)
        } else if let note {
            Text(note).foregroundStyle(.green)
        } else if currentWay == .email {
            switch mode {
            case .signIn: Text("登录同一账号的设备可直接连接")
            case .register: Text("注册后请前往邮箱点击验证链接，完成验证后即可登录。")
            case .reset: Text("输入注册时使用的邮箱，我们将向该邮箱发送密码重置链接。")
            }
        } else {
            switch mode {
            case .signIn: Text("登录同一账号的设备可直接连接")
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
                Text(kind == "verify" ? "验证邮件已发送至 \(sentTo)，请点击邮件中的验证链接后再登录。"
                    : "密码重置链接已发送至 \(sentTo)，请打开邮件中的链接设置新密码。")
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

/// Show each available provider on its own row.
private struct SignInHome: View {
    @EnvironmentObject private var model: AppModel
    let ways: [(OAuthProvider, String)]

    var body: some View {
        GeometryReader { geometry in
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

                    Text(say("登录 SnowRemote 账号", "Sign in to SnowRemote"))
                        .font(.title2.weight(.bold))
                        .padding(.top, 16)
                    Text(say("同一账号设备自动互信", "Devices on the same account trust each other automatically."))
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                        .padding(.top, 6)

                    Group {
                        if ways.isEmpty, model.accountProvidersState == .failed {
                            Button("无法连接账号服务，点击重试") {
                                Task { await model.retryAccountProviders() }
                            }
                            .font(.subheadline)
                            .frame(minHeight: 76)
                        } else if ways.isEmpty {
                            ProgressView()
                                .frame(minHeight: 76)
                                .accessibilityLabel("正在加载登录方式")
                        } else {
                            VStack(spacing: 10) {
                                ForEach(ways, id: \.0) { way in
                                    let name = way.0 == .passkey ? say("通行密钥", "Passkey") : way.1
                                    Button { go(way.0) } label: {
                                        HStack(spacing: 12) {
                                            Group {
                                                if model.oauthBusy == way.0 { ProgressView() }
                                                else { icon(way.0).scaleEffect(1.15) }
                                            }
                                            .frame(width: 24, height: 24)
                                            Text(say("使用 \(name) 登录", "Sign in with \(name)"))
                                                .font(.body.weight(.medium))
                                                .multilineTextAlignment(.center)
                                        }
                                        .frame(maxWidth: .infinity)
                                        .padding(.horizontal, model.lastSignInWay == way.0.rawValue ? 58 : 0)
                                        .overlay(alignment: .trailing) {
                                            if model.lastSignInWay == way.0.rawValue {
                                                Text(say("上次使用", "Last used"))
                                                    .font(.caption.weight(.medium))
                                                    .foregroundStyle(Color.accentColor)
                                            }
                                        }
                                        .foregroundStyle(.primary)
                                        .padding(.horizontal, 12)
                                        .padding(.vertical, 10)
                                        .frame(maxWidth: .infinity, minHeight: 52)
                                        .background(Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 14))
                                        .contentShape(Rectangle())
                                    }
                                    .buttonStyle(.bouncy)
                                }
                            }
                            .disabled(model.accountBusy || model.oauthBusy != nil)
                        }
                    }
                    .padding(.top, 24)

                    if let err = model.accountError {
                        Text(err)
                            .font(.footnote)
                            .foregroundStyle(.red)
                            .padding(.top, 12)
                    }

                    HStack(spacing: 4) {
                        Text(say("继续即表示同意", "By continuing, you accept"))
                        if let terms = URL(string: "https://snowremote.com/terms") {
                            Link(say("服务条款", "Terms"), destination: terms)
                        }
                        Text(say("和", "and"))
                        if let privacy = URL(string: "https://snowremote.com/privacy") {
                            Link(say("隐私政策", "Privacy Policy"), destination: privacy)
                        }
                    }
                    .font(.caption)
                    .foregroundStyle(Color(.tertiaryLabel))
                    .padding(.top, 24)
                    .padding(.bottom, 16)
                }
                .padding(.horizontal, 24)
                .frame(maxWidth: 480)
                .frame(maxWidth: .infinity, minHeight: geometry.size.height)
            }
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

/// Another device asks to join the account; asked over whatever is on screen.
struct ApprovalAlert: ViewModifier {
    @EnvironmentObject private var model: AppModel
    @State private var dismissed: Set<String> = []

    private var current: PendingApproval? { model.approvals.first { !dismissed.contains($0.id) } }

    func body(content: Content) -> some View {
        content.alert(
            "「\(current?.deviceName.isEmpty == false ? current!.deviceName : "新设备")」请求加入账号",
            isPresented: Binding(get: { current != nil }, set: { if !$0, let c = current { dismissed.insert(c.id) } })
        ) {
            if let a = current {
                Button("批准") { Task { await model.approve(a) } }
                Button("拒绝", role: .destructive) { Task { await model.deny(a) } }
                Button("稍后", role: .cancel) { dismissed.insert(a.id) }
            }
        } message: {
            Text("请先确认对方设备上显示的验证码同样为 \(current?.code ?? "")。")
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

/// 个人资料: clean display header (pure avatar + display name); editing lives in ProfileEditSheet via the top-right 编辑 button.
private struct ProfileSection: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        Section {
            EmptyView()
        } header: {
            VStack(spacing: 10) {
                AccountAvatar(size: 84)
                if !model.accountName.isEmpty {
                    Text(model.accountName)
                        .font(.title3.weight(.semibold))
                        .foregroundStyle(Color(.label))
                        .lineLimit(1)
                }
            }
            .frame(maxWidth: .infinity)
            .padding(.top, 4)
            .padding(.bottom, 8)
            .textCase(nil)
        }
    }
}

/// Unified sheet for editing the account's avatar and nickname.
private struct ProfileEditSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss

    @State private var photo: PhotosPickerItem?
    @State private var pickingPhoto = false
    @State private var avatarBusy = false
    @State private var photoError: String?

    @State private var name = ""
    @State private var savingName = false
    @FocusState private var nameFocused: Bool

    private var hasAvatar: Bool { model.account?.avatarURL.isEmpty == false }
    private var initialName: String {
        model.account?.nameSet == true ? (model.account?.name ?? "").trimmingCharacters(in: .whitespacesAndNewlines) : ""
    }
    private var trimmedName: String { name.trimmingCharacters(in: .whitespacesAndNewlines) }
    private var nameDirty: Bool { trimmedName != initialName }
    private var overLimit: Bool { trimmedName.count > 32 }
    private var namePlaceholder: String {
        let fallback = model.accountName.trimmingCharacters(in: .whitespacesAndNewlines)
        return fallback.isEmpty ? "未设置" : fallback
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    HStack(spacing: 8) {
                        Text("昵称")
                        TextField(namePlaceholder, text: $name)
                            .multilineTextAlignment(.trailing)
                            .focused($nameFocused)
                            .accessibilityLabel("昵称")
                            .submitLabel(.done)
                            .disabled(savingName)
                            .onSubmit { saveAndDismiss() }
                        if !name.isEmpty && !savingName {
                            Button {
                                name = ""
                            } label: {
                                Image(systemName: "xmark.circle.fill")
                                    .foregroundStyle(.tertiary)
                            }
                            .buttonStyle(.plain)
                            .accessibilityLabel("清除昵称")
                        }
                    }
                } header: {
                    VStack(spacing: 12) {
                        Button {
                            photoError = nil
                            pickingPhoto = true
                        } label: {
                            AccountAvatar(size: 88)
                                .overlay {
                                    if avatarBusy {
                                        Circle()
                                            .fill(.black.opacity(0.38))
                                            .overlay { ProgressView().tint(.white) }
                                    }
                                }
                        }
                        .buttonStyle(.plain)
                        .disabled(avatarBusy)
                        .accessibilityLabel("更换头像")

                        HStack(spacing: 20) {
                            Button("更换头像") {
                                photoError = nil
                                pickingPhoto = true
                            }
                            if hasAvatar {
                                Button("移除头像", role: .destructive) { removeAvatar() }
                            }
                        }
                        .font(.subheadline.weight(.medium))
                        .buttonStyle(.borderless)
                        .disabled(avatarBusy)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 8)
                    .textCase(nil)
                } footer: {
                    if overLimit {
                        Text("昵称最多 32 个字（当前 \(trimmedName.count) 字）")
                            .foregroundStyle(.red)
                    } else if let photoError {
                        Text(photoError)
                            .foregroundStyle(.red)
                    } else if let err = model.accountError {
                        Text(err)
                            .foregroundStyle(.red)
                    } else if trimmedName.count > 20 {
                        Text("只在你自己的设备上显示 · \(trimmedName.count)/32")
                    } else {
                        Text("只在你自己的设备上显示")
                    }
                }
            }
            .navigationTitle("编辑资料")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                        .disabled(savingName || avatarBusy)
                }
                ToolbarItem(placement: .confirmationAction) {
                    if savingName {
                        ProgressView()
                    } else {
                        Button("完成") { saveAndDismiss() }
                            .fontWeight(.semibold)
                            .disabled(overLimit || avatarBusy)
                    }
                }
            }
            .photosPicker(isPresented: $pickingPhoto, selection: $photo, matching: .images)
            .onAppear { name = initialName }
            .onChange(of: photo) { _, item in
                guard let item else { return }
                photo = nil
                uploadPhoto(item)
            }
        }
    }

    private func saveAndDismiss() {
        guard !savingName, !overLimit else { return }
        if !nameDirty {
            dismiss()
            return
        }
        savingName = true
        Task {
            let ok = await model.setAccountName(trimmedName)
            savingName = false
            if ok {
                dismiss()
            }
        }
    }

    private func uploadPhoto(_ item: PhotosPickerItem) {
        avatarBusy = true
        photoError = nil
        Task {
            defer { avatarBusy = false }
            // Photos are often HEIC, which the core can't read: hand it a JPEG.
            guard let data = try? await item.loadTransferable(type: Data.self),
                  let jpeg = UIImage(data: data)?.jpegData(compressionQuality: 0.9) else {
                photoError = "无法读取所选图片，请更换其他图片重试"
                return
            }
            _ = await model.setAccountAvatar(jpeg)
        }
    }

    private func removeAvatar() {
        avatarBusy = true
        photoError = nil
        Task {
            defer { avatarBusy = false }
            _ = await model.setAccountAvatar(nil)
        }
    }
}

private struct NotificationSettingsView: View {
    @EnvironmentObject private var inbox: AnnouncementsModel
    @AppStorage(ChatNotifications.connectKey) private var connections = false
    @AppStorage(ChatNotifications.messageKey) private var messages = true
    @AppStorage(ChatNotifications.fileKey) private var files = true

    var body: some View {
        Form {
            Section {
                Toggle(say("连接到电脑时通知", "Connection alerts"), isOn: $connections)
                Toggle(say("收到消息时通知", "New messages"), isOn: $messages)
                Toggle(say("收到文件时通知", "Incoming files"), isOn: $files)
            }
            Section(say("应用内提醒", "In-app alerts")) {
                Toggle(say("有新公告时通知", "New announcements"), isOn: $inbox.announceAlerts)
                Toggle(say("收到反馈回复时通知", "Feedback replies"), isOn: $inbox.replyAlerts)
            }
            Section {
                if let url = URL(string: UIApplication.openNotificationSettingsURLString) {
                    Link(say("系统通知设置", "System notification settings"), destination: url)
                }
            }
        }
        .navigationTitle(say("通知设置", "Notification settings"))
        .navigationBarTitleDisplayMode(.inline)
        .onChange(of: [connections, messages, files]) { old, new in
            if zip(old, new).contains(where: { !$0.0 && $0.1 }) {
                Task { await ChatNotifications.requestAccess() }
            }
        }
    }
}
