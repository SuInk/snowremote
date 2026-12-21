import Foundation
import SwiftUI

/// The app's own Tailscale node (mobilecore TailnetStart, Go's tsnet): no Tailscale app and no VPN
/// permission. Computers on the same tailnet are found and reached through it.
struct TailnetStatus: Codable, Equatable {
    struct Peer: Codable, Equatable, Identifiable {
        var name: String = ""
        var dnsName: String?
        var os: String?
        var ips: [String] = []
        var online: Bool = false
        /// "direct", "derp" (through a Tailscale relay) or nil before anything went to it.
        var path: String?
        var pathAddr: String?
        var id: String { ips.first ?? name }
    }

    /// off, starting, needs_login, running, error
    var state: String = "off"
    var controlURL: String?
    var authURL: String?
    var name: String?
    var dnsName: String?
    var ips: [String]?
    var tailnet: String?
    var login: String?
    var peers: [Peer]?
    var error: String?

    var running: Bool { state == "running" }
    var onlinePeers: [Peer] { (peers ?? []).filter(\.online) }
}

extension AppModel {
    static let tailnetOnKey = "tailnetOn"
    static let tailnetControlKey = "tailnetControlURL"
    /// Set once the node got on a tailnet, cleared on logging out: while it starts at launch, the
    /// computers list shows rather than the welcome.
    static let tailnetLoggedInKey = "tailnetLoggedIn"

    /// On unless turned off in 设置: the tailnet is how this phone finds and reaches computers.
    var tailnetOn: Bool { UserDefaults.standard.object(forKey: Self.tailnetOnKey) as? Bool ?? true }
    var tailnetLoggedIn: Bool { UserDefaults.standard.bool(forKey: Self.tailnetLoggedInKey) }

    /// The welcome (登录 Tailscale) instead of the computers: the node isn't on a tailnet, and isn't
    /// just starting up after having been on one. Never over computers this phone already knows:
    /// signing in is under 设置 then.
    var tailnetNeedsLogin: Bool {
        if !saved.isEmpty { return false }
        // The user's own WireGuard network finds and reaches computers too: no need for Tailscale.
        if wireguardOn && !wireguardConfig.isEmpty { return false }
        switch tailnet.state {
        case "running": return false
        // "off" is also how it stands at launch, before the node said anything.
        case "off", "starting": return !(tailnetOn && tailnetLoggedIn)
        // Without a page to sign in at yet, it may still be starting up.
        case "needs_login": return !(tailnetOn && tailnetLoggedIn && (tailnet.authURL ?? "").isEmpty)
        default: return true
        }
    }
    var tailnetControlURL: String { UserDefaults.standard.string(forKey: Self.tailnetControlKey) ?? "" }

    func startTailnetIfOn() {
        guard tailnetOn, let core else { return }
        let url = tailnetControlURL
        Task.detached { try? core.tailnetStart(url) }
    }

    func setTailnet(on: Bool) {
        UserDefaults.standard.set(on, forKey: Self.tailnetOnKey)
        if on {
            startTailnetIfOn()
        } else {
            tailnetWantLogin = false
            tailnetWebAuth.cancel()
            let core = core
            Task.detached { core?.tailnetStop() }
        }
    }

    /// Opens Tailscale's (or Headscale's) sign-in page, now or as soon as the node hands one out;
    /// turns the node on first if it was off.
    func tailnetLogin() {
        tailnetWantLogin = true
        tailnetOpened = ""
        if !tailnetOn { setTailnet(on: true) }
        openTailnetLoginIfReady()
    }

    func tailnetLogout() {
        guard let core else { return }
        tailnetWantLogin = false
        UserDefaults.standard.set(false, forKey: Self.tailnetLoggedInKey)
        Task.detached {
            try? core.tailnetLogout()
            await MainActor.run { self.startTailnetIfOn() } // back to 未登录, ready to sign in again
        }
    }

    /// Another control server is another tailnet: sign in there afresh.
    func setTailnetControl(_ raw: String) {
        var v = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        while v.hasSuffix("/") { v.removeLast() }
        if !v.isEmpty && !v.contains("://") { v = "https://" + v }
        guard v != tailnetControlURL else { return }
        UserDefaults.standard.set(v, forKey: Self.tailnetControlKey)
        UserDefaults.standard.set(false, forKey: Self.tailnetLoggedInKey)
        tailnet.authURL = nil // the old server's page: wait for the new one's
        guard let core, tailnetOn else { return }
        Task.detached {
            try? core.tailnetLogout()
            await MainActor.run { self.startTailnetIfOn() }
        }
    }

    func tailnetChanged(_ data: Data) {
        guard let st = try? JSONDecoder().decode(TailnetStatus.self, from: data) else { return }
        tailnet = st
        if st.running {
            UserDefaults.standard.set(true, forKey: Self.tailnetLoggedInKey)
            if tailnetWantLogin { tailnetWebAuth.cancel() }
            tailnetWantLogin = false
            core?.startDiscovery() // look for computers on the tailnet now
        }
        openTailnetLoginIfReady()
    }

    private func openTailnetLoginIfReady() {
        guard tailnetWantLogin, let s = tailnet.authURL, !s.isEmpty, s != tailnetOpened, let url = URL(string: s) else { return }
        tailnetOpened = s
        Task {
            // The page doesn't come back to the app: the sheet closes once the node is on the tailnet.
            _ = try? await tailnetWebAuth.start(url, callbackScheme: "anyremote")
        }
    }
}

/// 设置 › 账号 › Tailscale: the built-in node, its sign-in, the devices online and the control server.
struct TailnetSection: View {
    @EnvironmentObject private var model: AppModel
    @State private var on = false
    @State private var editingControl = false
    @State private var controlDraft = ""

    var body: some View {
        let st = model.tailnet
        Section {
            Toggle(isOn: $on) {
                Label("内置 Tailscale", systemImage: "point.3.connected.trianglepath.dotted")
            }
            .onChange(of: on) { _, v in
                if v != model.tailnetOn { model.setTailnet(on: v) }
            }
            if on {
                statusRow(st)
                if st.running {
                    ForEach(st.onlinePeers) { p in
                        LabeledContent {
                            Text(pathText(p)).font(.footnote).foregroundStyle(.secondary)
                        } label: {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(p.name)
                                Text(p.ips.first ?? "").font(.caption.monospaced()).foregroundStyle(.secondary)
                            }
                        }
                    }
                }
                Button {
                    controlDraft = model.tailnetControlURL
                    editingControl = true
                } label: {
                    LabeledContent("控制服务器", value: model.tailnetControlURL.isEmpty ? "Tailscale 官方" : model.tailnetControlURL)
                }
                .tint(.primary)
            }
        } header: {
            Text("Tailscale")
        } footer: {
            Text("不用另装 Tailscale，也不用 VPN 权限。连接时先试局域网，再试 Tailscale。")
        }
        .onAppear { on = model.tailnetOn }
        .alert("控制服务器", isPresented: $editingControl) {
            TextField("https://headscale.example.com", text: $controlDraft)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .keyboardType(.URL)
            Button("取消", role: .cancel) {}
            Button("保存") { model.setTailnetControl(controlDraft) }
        } message: {
            Text("自建 Headscale 时填它的地址；留空用 Tailscale 官方。换服务器需要重新登录。")
        }
    }

    @ViewBuilder private func statusRow(_ st: TailnetStatus) -> some View {
        switch st.state {
        case "running":
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Label("已连上 · \(st.ips?.first ?? "")", systemImage: "checkmark.circle.fill")
                        .foregroundStyle(.green)
                    Text("\(st.tailnet ?? st.dnsName ?? "") · \(st.onlinePeers.count) 台设备在线")
                        .font(.footnote).foregroundStyle(.secondary)
                }
                Spacer()
                Button("退出登录", role: .destructive) { model.tailnetLogout() }
                    .buttonStyle(.borderless)
            }
        case "needs_login":
            Button {
                Task { _ = await model.signIn(with: .tailscale) }
            } label: {
                Label("登录 Tailscale", systemImage: "person.crop.circle.badge.checkmark")
            }
        case "error":
            Text(st.error ?? "出错了").foregroundStyle(.red).font(.footnote)
        default:
            HStack(spacing: 8) {
                ProgressView()
                Text("正在启动…").foregroundStyle(.secondary)
            }
        }
    }

    private func pathText(_ p: TailnetStatus.Peer) -> String {
        switch p.path {
        case "direct": return "直连"
        case "derp": return "经中继 \(p.pathAddr ?? "")"
        default: return "在线"
        }
    }
}
