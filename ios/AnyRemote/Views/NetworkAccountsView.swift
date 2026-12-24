import SwiftUI

extension AppModel {
    /// On the AnyRemote account, or with a Tailscale or Headscale one kept on this phone.
    var onSomeAccount: Bool { signedIn || tailnet.running || !(tailnet.accounts ?? []).isEmpty }

    /// The Tailscale account to show: the one in use, else (one is being added) the first.
    var tailnetShown: TailnetAccount? {
        if let a = tailnet.account ?? tailnet.accounts?.first { return a }
        guard tailnet.running else { return nil }
        return TailnetAccount(id: "", controlURL: tailnet.controlURL, login: tailnet.login, name: tailnet.displayName,
                              picture: tailnet.picture, tailnet: tailnet.tailnet)
    }
}

/// 我的 › 账号和网络: what reaches the computers from anywhere. The Tailscale and Headscale accounts, one
/// in use at a time and a tap to change; the AnyRemote account; and a person's own networks.
struct NetworkAccountsView: View {
    @EnvironmentObject private var model: AppModel
    @State private var signingIn = false
    @State private var shown: TailnetAccount?
    @State private var adding = false

    var body: some View {
        let st = model.tailnet
        let accounts = st.accounts ?? []
        List {
            Section { status(st) }

            Section {
                ForEach(accounts) { a in row(a, st) }
                Button { adding = true } label: { Label("添加账号", systemImage: "plus") }
            } header: {
                Text("Tailscale 和 Headscale")
            } footer: {
                if accounts.count > 1 { Text("一次用一个，点一下就切换，不用重新登录。") }
            }

            Section("AnyRemote 账号") {
                if model.signedIn {
                    NavigationLink {
                        AccountView()
                    } label: {
                        HStack(spacing: 12) {
                            AccountAvatar(size: 40)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(model.accountName)
                                Text(accountSub).font(.footnote).foregroundStyle(Color.secondary)
                            }
                        }
                    }
                } else {
                    Button { signingIn = true } label: {
                        VStack(alignment: .leading, spacing: 2) {
                            Text("登录 AnyRemote 账号")
                            Text("同一个账号里的电脑也会出现在列表里").font(.footnote).foregroundStyle(Color.secondary)
                        }
                    }
                }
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
        .navigationTitle("账号和网络")
        .navigationBarTitleDisplayMode(.inline)
        .navigationDestination(item: $shown) { TailnetAccountView(id: $0.id) }
        .navigationDestination(isPresented: $adding) { AddTailnetAccountView() }
        .signInSheet($signingIn)
    }

    private var accountSub: String {
        if model.accountPending { return "正在加入账号…" }
        let p = model.account?.provider ?? ""
        let ways = (model.account?.identities ?? []).map { SignInRecord.wayName($0.provider) }
        let names = ways.isEmpty ? (p.isEmpty ? [] : [SignInRecord.wayName(p)]) : ways.enumerated().filter { ways.firstIndex(of: $1) == $0 }.map(\.element)
        return names.isEmpty ? "已登录" : "\(names.joined(separator: "、")) 登录"
    }

    private func row(_ a: TailnetAccount, _ st: TailnetStatus) -> some View {
        let inUse = a.id == st.active && model.tailnetOn
        return HStack(spacing: 12) {
            Button { model.useTailnetAccount(a.id) } label: {
                HStack(spacing: 12) {
                    TailnetAvatar(account: a, size: 40)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(a.title).foregroundStyle(Color.primary)
                        Text(a.detail).font(.footnote).foregroundStyle(Color.secondary)
                    }
                    .lineLimit(1)
                    Spacer(minLength: 0)
                    if model.tailnetSwitching == a.id || inUse && st.state == "starting" {
                        ProgressView()
                    } else if inUse {
                        Image(systemName: "checkmark").fontWeight(.semibold).foregroundStyle(Color.accentColor)
                    }
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(model.tailnetSwitching != nil)
            .accessibilityAddTraits(inUse ? .isSelected : [])
            .accessibilityHint(inUse ? "" : "切换到这个账号")
            Button { shown = a } label: { Image(systemName: "info.circle").font(.title3) }
                .buttonStyle(.borderless)
                .accessibilityLabel("\(a.title) 的详情")
        }
    }

    @ViewBuilder private func status(_ st: TailnetStatus) -> some View {
        let up = model.computers.mine.filter(\.found).count
        let ways = st.running || model.wireguard.running
        HStack(spacing: 14) {
            Image(systemName: ways ? "checkmark.circle.fill" : "exclamationmark.circle.fill")
                .font(.system(size: 34))
                .foregroundStyle(ways ? Color.green : Color.secondary)
            VStack(alignment: .leading, spacing: 2) {
                Text(ways ? "在外面也能连上电脑" : "现在只能连同一个 Wi‑Fi 下的电脑").font(.headline)
                Text(ways ? "\(up) 台电脑在线" : why(st)).font(.subheadline).foregroundStyle(Color.secondary)
            }
        }
        .padding(.vertical, 4)
        if st.state == "needs_login", !(st.active ?? "").isEmpty, !(st.authURL ?? "").isEmpty {
            Button("重新登录") { model.tailnetSignInAgain() }
        }
    }

    private func why(_ st: TailnetStatus) -> String {
        if !model.tailnetOn { return "Tailscale 已关闭" }
        switch st.state {
        case "error": return st.error ?? "Tailscale 出错了"
        case "needs_login": return (st.active ?? "").isEmpty ? "登录 Tailscale 后，在外面也能连" : "登录已过期，要重新登录"
        default: return "正在连接…"
        }
    }
}

/// An account's picture from Tailscale, else the first letter of its name.
struct TailnetAvatar: View {
    let account: TailnetAccount?
    var size: CGFloat

    var body: some View {
        AsyncImage(url: account?.picture.flatMap(URL.init)) { img in
            img.resizable().scaledToFill()
        } placeholder: {
            ZStack {
                Circle().fill(((account?.controlURL ?? "").isEmpty ? Color.purple : Color.teal).gradient)
                Text(String(account?.title.first ?? "T").uppercased())
                    .font(.system(size: size * 0.42, weight: .semibold))
                    .foregroundStyle(.white)
            }
        }
        .frame(width: size, height: size)
        .clipShape(Circle())
        .accessibilityHidden(true)
    }
}

/// One Tailscale or Headscale account: who, its switch and the devices on it while in use, signing out.
struct TailnetAccountView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let id: String
    @State private var confirming = false

    var body: some View {
        let st = model.tailnet
        let account = st.accounts?.first { $0.id == id }
        let service = account?.service ?? "Tailscale"
        List {
            Section {
                VStack(spacing: 10) {
                    TailnetAvatar(account: account, size: 84)
                    VStack(spacing: 2) {
                        Text(account?.title ?? "").font(.title2.weight(.semibold))
                        if let login = account?.login, login != account?.title {
                            Text(login).font(.subheadline).foregroundStyle(Color.secondary)
                        }
                        if let server = account?.server, !server.isEmpty {
                            Text(server).font(.subheadline).foregroundStyle(Color.secondary)
                        }
                    }
                }
                .multilineTextAlignment(.center)
                .frame(maxWidth: .infinity)
                .listRowBackground(Color.clear)
            } footer: {
                Text("头像和昵称来自 \(service)，在这里不能改。").multilineTextAlignment(.center).frame(maxWidth: .infinity)
            }

            if id == st.active {
                Section {
                    Toggle("使用 \(service)", isOn: Binding(get: { model.tailnetOn }, set: { model.setTailnet(on: $0) }))
                    if st.running, let ip = st.ips?.first { LabeledContent("这台手机的地址", value: ip) }
                } footer: {
                    Text("不用另装 Tailscale，也不用 VPN 权限。连接时先试局域网，再试 \(service)。")
                }
                if st.running, !st.onlinePeers.isEmpty {
                    Section("在线的设备") {
                        ForEach(st.onlinePeers) { p in
                            LabeledContent {
                                Text(pathText(p))
                            } label: {
                                Text(p.name)
                                Text(p.ips.first ?? "")
                            }
                        }
                    }
                }
            } else {
                Section { Button("切换到这个账号") { model.useTailnetAccount(id) } }
            }

            Section {
                Button("退出 \(service)", role: .destructive) { confirming = true }
            }
            .confirmationDialog("退出「\(account?.title ?? service)」？", isPresented: $confirming, titleVisibility: .visible) {
                Button("退出", role: .destructive) {
                    model.removeTailnetAccount(id)
                    dismiss()
                }
            } message: {
                Text("以后再用这个账号，要重新登录。")
            }
        }
        .disabled(model.tailnetSwitching != nil)
        .navigationTitle(service)
        .navigationBarTitleDisplayMode(.inline)
    }

    private func pathText(_ p: TailnetStatus.Peer) -> String {
        switch p.path {
        case "direct": return "直连"
        case "derp": return "经中继，会慢一些"
        default: return "在线"
        }
    }
}

/// Another Tailscale account, or one on the person's own Headscale server. Those signed in stay so.
struct AddTailnetAccountView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @State private var server = ""
    /// Signing in from here: the page goes away once that is done.
    @State private var began = false
    /// The accounts there were when it began: back on one of them means it was given up.
    @State private var before: Set<String> = []
    @FocusState private var typing: Bool

    private var some: Bool { !(model.tailnet.accounts ?? []).isEmpty }

    var body: some View {
        Form {
            Section {
                Button { begin("") } label: {
                    ChevronRow {
                        Label {
                            VStack(alignment: .leading, spacing: 2) {
                                Text("登录 Tailscale").foregroundStyle(Color.primary)
                                Text("用 Google、GitHub、Apple 等").font(.footnote).foregroundStyle(Color.secondary)
                            }
                        } icon: { Image(systemName: "network") }
                    }
                }
            }
            Section {
                TextField("https://headscale.example.com", text: $server)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .keyboardType(.URL)
                    .submitLabel(.go)
                    .onSubmit { if ready { begin(server) } }
                    .focused($typing)
                    .accessibilityLabel("Headscale 服务器地址")
                Button("登录 Headscale") { begin(server) }.disabled(!ready)
            } header: {
                Text("或者用自己的 Headscale")
            } footer: {
                Text("手机和电脑要填同一个服务器地址。")
            }
            if began {
                Section {
                    if model.tailnet.state == "error" {
                        Text(model.tailnet.error ?? "出错了").foregroundStyle(.red)
                    } else {
                        HStack(spacing: 10) {
                            ProgressView()
                            Text("正在等待登录…").foregroundStyle(Color.secondary)
                        }
                    }
                    if some { Button("取消") { began = false; model.tailnetCancelAdd() } }
                }
            }
        }
        .navigationTitle("添加账号")
        .navigationBarTitleDisplayMode(.inline)
        .onChange(of: model.tailnet.running) { _, on in if on, began { dismiss() } }
        .onChange(of: model.tailnet.adding) { was, now in if was, !now, before.contains(model.tailnet.active ?? "") { began = false } }
        .onDisappear { if began, !model.tailnet.running { model.tailnetCancelAdd() } }
    }

    private var ready: Bool { !server.trimmingCharacters(in: .whitespaces).isEmpty }

    private func begin(_ control: String) {
        typing = false
        before = Set((model.tailnet.accounts ?? []).map(\.id))
        began = true
        model.tailnetLogin(control: control, another: some)
    }
}

/// Signed out: a person's own networks, for which there is no account to sign in to.
struct OwnNetworksView: View {
    var body: some View {
        List {
            Section {
                NavigationLink {
                    AddTailnetAccountView()
                } label: {
                    Label {
                        VStack(alignment: .leading, spacing: 2) {
                            Text("Headscale")
                            Text("自己搭的 Tailscale 服务器").font(.footnote).foregroundStyle(Color.secondary)
                        }
                    } icon: { Image(systemName: "server.rack") }
                }
                NavigationLink {
                    WireGuardSettingsView()
                } label: {
                    Label("WireGuard", systemImage: "lock.shield")
                }
                OtherNetworksLink()
            }
        }
        .navigationTitle("自己的网络")
        .navigationBarTitleDisplayMode(.inline)
    }
}

private struct OtherNetworksLink: View {
    var body: some View {
        NavigationLink {
            OtherNetworkView()
        } label: {
            Label {
                VStack(alignment: .leading, spacing: 2) {
                    Text("其他组网方式")
                    Text("ZeroTier、EasyTier、NetBird 等").font(.footnote).foregroundStyle(Color.secondary)
                }
            } icon: { Image(systemName: "network") }
        }
    }
}

/// 其他组网方式: a computer with AnyRemote on a network another app makes, by its address there.
struct OtherNetworkView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @State private var address = ""
    @State private var name = ""
    @State private var wrong: String?
    @State private var tried = false

    var body: some View {
        Form {
            Section {
                LabeledContent("地址") {
                    TextField("例如 10.147.17.20", text: $address)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .keyboardType(.numbersAndPunctuation)
                        .multilineTextAlignment(.trailing)
                        .submitLabel(.go)
                        .onSubmit { if ready { connect() } }
                        .onChange(of: address) { wrong = nil; tried = false }
                        .accessibilityLabel("电脑的地址")
                }
                LabeledContent("名称") {
                    TextField("可不填", text: $name).multilineTextAlignment(.trailing).accessibilityLabel("名称")
                }
            } header: {
                Text("手机和电脑都连上 ZeroTier、EasyTier、NetBird 等同一个网络，电脑上装好 AnyRemote，再填它的地址。")
                    .textCase(nil).font(.subheadline).padding(.bottom, 8)
            } footer: {
                if let wrong {
                    Text(wrong).foregroundStyle(.red)
                } else if tried, model.connection.phase == .failed {
                    Text(model.connection.errorMessage).foregroundStyle(.red)
                } else if busy {
                    Text("正在连接。电脑上弹出询问时，点「允许」。")
                } else {
                    Text("地址在电脑的「设置」›「设备连接」›「本机地址」里。第一次连，要在电脑上点「允许」。")
                }
            }
        }
        .navigationTitle("其他组网方式")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if busy { ProgressView() } else { Button("连接", action: connect).disabled(!ready) }
            }
        }
        .onChange(of: model.connection.phase) { _, p in
            if tried, p == .connected { dismiss() }
        }
    }

    private var busy: Bool { tried && model.connection.isConnecting }
    private var ready: Bool { !address.trimmingCharacters(in: .whitespaces).isEmpty && !busy }

    private func connect() {
        wrong = model.connect(address: address, named: name)
        tried = wrong == nil
    }
}
