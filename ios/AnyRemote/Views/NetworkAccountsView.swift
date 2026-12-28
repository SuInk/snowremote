import CryptoKit
import SwiftUI

extension AppModel {
    /// On the AnyRemote account, or a Tailscale or Headscale one.
    var onSomeAccount: Bool { signedIn || tailnet.running || !(tailnet.accounts ?? []).isEmpty }

    /// The Tailscale or Headscale account signed in to, also while it is switched off.
    var tailnetShown: TailnetAccount? {
        if let a = tailnet.account ?? tailnet.accounts?.first { return a }
        guard tailnet.running else { return nil }
        return TailnetAccount(id: "", controlURL: tailnet.controlURL, login: tailnet.login, name: tailnet.displayName,
                              picture: tailnet.picture, tailnet: tailnet.tailnet)
    }
}

/// 设置 › 账号和网络: what reaches the computers from anywhere. One Tailscale account
/// (or Headscale), the AnyRemote account, and a person's own networks.
struct NetworkAccountsView: View {
    @EnvironmentObject private var model: AppModel
    @State private var signingIn = false

    var body: some View {
        let st = model.tailnet
        List {
            Section { status(st) }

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
        .signInSheet($signingIn)
    }

    private var accountSub: String {
        if model.accountPending { return "正在加入账号…" }
        let p = model.account?.provider ?? ""
        let ways = (model.account?.identities ?? []).map { SignInRecord.wayName($0.provider) }
        let names = ways.isEmpty ? (p.isEmpty ? [] : [SignInRecord.wayName(p)]) : ways.enumerated().filter { ways.firstIndex(of: $1) == $0 }.map(\.element)
        return names.isEmpty ? "已登录" : "\(names.joined(separator: "、")) 登录"
    }

    @ViewBuilder private func status(_ st: TailnetStatus) -> some View {
        let up = model.computers.mine.filter(\.found).count
        let ways = st.running || model.wireguard.running
        let service = model.tailnetShown?.service ?? "Tailscale"
        let tailnetStarting = model.tailnetOn && !model.tailnetLeaving && (st.state == "starting" || (st.state == "off" && model.tailnetShown != nil))
        let wgStarting = model.wireguardOn && model.wireguard.state == "starting"
        let connecting = !ways && (tailnetStarting || wgStarting)
        let leaving = !ways && model.tailnetLeaving

        HStack(spacing: 14) {
            Group {
                if ways {
                    Image(systemName: "checkmark.circle.fill")
                        .font(.system(size: 34))
                        .foregroundStyle(Color.green)
                } else if connecting || leaving {
                    ProgressView()
                } else {
                    let needsAttention = st.state == "error"
                        || (st.state == "needs_login" && !(st.active ?? "").isEmpty)
                        || (model.wireguardOn && model.wireguard.state == "error")
                    Image(systemName: "exclamationmark.circle.fill")
                        .font(.system(size: 34))
                        .foregroundStyle(needsAttention ? Color.orange : Color.secondary)
                }
            }
            .frame(width: 34, height: 34)

            VStack(alignment: .leading, spacing: 2) {
                if ways {
                    Text("在外面也能连上电脑").font(.headline)
                    Text("\(up) 台电脑在线").font(.subheadline).foregroundStyle(Color.secondary)
                } else if leaving {
                    Text("正在退出 \(service)…").font(.headline)
                    Text("退出后只能连同一个 Wi‑Fi 下的电脑").font(.subheadline).foregroundStyle(Color.secondary)
                } else if connecting {
                    let target = tailnetStarting && wgStarting ? "远程网络" : (tailnetStarting ? service : "WireGuard")
                    Text("正在连接 \(target)…").font(.headline)
                    Text("连上后，在外面也能连电脑").font(.subheadline).foregroundStyle(Color.secondary)
                } else {
                    Text("现在只能连同一个 Wi‑Fi 下的电脑").font(.headline)
                    Text(why(st, service: service)).font(.subheadline).foregroundStyle(Color.secondary)
                }
            }
        }
        .padding(.vertical, 4)
        if st.state == "needs_login", !(st.active ?? "").isEmpty, !(st.authURL ?? "").isEmpty {
            Button("重新登录") { model.tailnetSignInAgain() }
        }
    }

    private func why(_ st: TailnetStatus, service: String) -> String {
        if model.wireguardOn, model.wireguard.state == "error" {
            return model.wireguard.error ?? "WireGuard 出错了"
        }
        if !model.tailnetOn { return "\(service) 已关闭" }
        switch st.state {
        case "error": return st.error ?? "\(service) 出错了"
        case "needs_login": return (st.active ?? "").isEmpty ? "登录 Tailscale 后，在外面也能连" : "登录已过期，要重新登录"
        default: return "登录 Tailscale 后，在外面也能连"
        }
    }
}

/// Memory + disk cache for remote avatar URLs (e.g. Tailscale / Headscale profile pictures).
private enum AvatarDiskCache {
    private static let mem = NSCache<NSString, UIImage>()
    private static var dir: URL? {
        FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first?
            .appendingPathComponent("avatars", isDirectory: true)
    }

    private static func fileURL(for urlString: String) -> URL? {
        let digest = SHA256.hash(data: Data(urlString.utf8))
        let name = digest.map { String(format: "%02x", $0) }.joined() + ".img"
        return dir?.appendingPathComponent(name)
    }

    static func cachedImage(for urlString: String) -> UIImage? {
        if let hit = mem.object(forKey: urlString as NSString) { return hit }
        guard let file = fileURL(for: urlString),
              let data = try? Data(contentsOf: file),
              let img = UIImage(data: data) else { return nil }
        mem.setObject(img, forKey: urlString as NSString)
        return img
    }

    static func load(urlString: String) async -> UIImage? {
        if let hit = cachedImage(for: urlString) { return hit }
        guard let url = URL(string: urlString) else { return nil }
        guard let (data, resp) = try? await URLSession.shared.data(from: url),
              (resp as? HTTPURLResponse)?.statusCode == 200,
              let img = UIImage(data: data) else { return nil }
        mem.setObject(img, forKey: urlString as NSString)
        if let d = dir, let file = fileURL(for: urlString) {
            try? FileManager.default.createDirectory(at: d, withIntermediateDirectories: true)
            try? data.write(to: file, options: .atomic)
        }
        return img
    }
}

/// An account's picture from Tailscale, else the first letter of its name.
struct TailnetAvatar: View {
    let account: TailnetAccount?
    var size: CGFloat
    @State private var image: UIImage?

    var body: some View {
        let urlString = account?.picture?.hasPrefix("https://") == true ? account?.picture : nil
        let shown = image ?? urlString.flatMap { AvatarDiskCache.cachedImage(for: $0) }
        Group {
            if let shown {
                Image(uiImage: shown).resizable().scaledToFill()
            } else {
                ZStack {
                    Circle().fill(((account?.controlURL ?? "").isEmpty ? Color.purple : Color.teal).gradient)
                    Text(String(account?.title.first ?? "T").uppercased())
                        .font(.system(size: size * 0.42, weight: .semibold))
                        .foregroundStyle(.white)
                }
            }
        }
        .frame(width: size, height: size)
        .clipShape(Circle())
        .accessibilityHidden(true)
        .task(id: urlString) {
            guard let urlString else { image = nil; return }
            if let loaded = await AvatarDiskCache.load(urlString: urlString) {
                image = loaded
            }
        }
    }
}

/// The Tailscale or Headscale account: who, its switch, the devices on it, signing out.
struct TailnetAccountView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @State private var confirming = false

    var body: some View {
        let st = model.tailnet
        let account = model.tailnetShown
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

            Group {
                Section {
                    Toggle("使用 \(service)", isOn: Binding(get: { model.tailnetOn }, set: { model.setTailnet(on: $0) }))
                    if st.running, let ip = st.ips?.first { LabeledContent("这台手机的地址", value: ip) }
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
            }

            Section {
                Button("退出 \(service)", role: .destructive) { confirming = true }
            }
            .alert("退出「\(account?.title ?? service)」？", isPresented: $confirming) {
                Button("取消", role: .cancel) {}
                Button("退出", role: .destructive) {
                    model.tailnetSignOut()
                    dismiss()
                }
            } message: {
                Text("再用这个账号要重新登录。")
            }
        }
        .disabled(model.tailnetLeaving)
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

/// 用自建服务器: signing in on the person's own Headscale server.
struct HeadscaleSignInView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @State private var server = ""
    /// Signing in from here: the page goes away once that is done.
    @State private var began = false
    @FocusState private var typing: Bool

    var body: some View {
        Form {
            Section {
                TextField("https://headscale.example.com", text: $server)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .keyboardType(.URL)
                    .submitLabel(.go)
                    .onSubmit { if ready { begin() } }
                    .focused($typing)
                    .accessibilityLabel("Headscale 服务器地址")
            } header: {
                Text("服务器地址")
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
                }
            }
        }
        .navigationTitle("用自建服务器")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) { Button("登录", action: begin).disabled(!ready) }
        }
        .onChange(of: model.tailnet.running) { _, on in if on, began { dismiss() } }
        .onChange(of: model.tailnetWantLogin) { _, on in if !on, model.tailnet.state != "error" { began = false } } // its page was closed
        .onDisappear { if began, !model.tailnet.running { model.tailnetWantLogin = false } }
    }

    private var ready: Bool { !server.trimmingCharacters(in: .whitespaces).isEmpty }

    private func begin() {
        typing = false
        began = true
        model.tailnetLogin(control: server)
    }
}

/// Signed out: a person's own networks, for which there is no account to sign in to.
struct OwnNetworksView: View {
    var body: some View {
        List {
            Section {
                NavigationLink {
                    HeadscaleSignInView()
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
                Text("先让手机和电脑连上同一个网络")
                    .textCase(nil).font(.subheadline).padding(.bottom, 8)
            } footer: {
                if let wrong {
                    Text(wrong).foregroundStyle(.red)
                } else if tried, model.connection.phase == .failed {
                    Text(model.connection.errorMessage).foregroundStyle(.red)
                } else if busy {
                    Text("电脑上弹出询问时，点「允许」。")
                } else {
                    Text("地址在电脑的「设置 › 设备连接」里")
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
