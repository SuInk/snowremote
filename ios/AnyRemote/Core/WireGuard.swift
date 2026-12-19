import Foundation
import SwiftUI
import UniformTypeIdentifiers
import Mobilecore

/// The app's own WireGuard network (mobilecore WireGuardStart, Go's wireguard-go on a user-space
/// network stack): no WireGuard app and no VPN permission. The configuration's peers are the
/// computers to look for and reach; a computer whose configuration lists this phone lets it in
/// without a code.
struct WireGuardStatus: Codable, Equatable {
    struct Peer: Codable, Equatable, Identifiable {
        var name: String = ""
        var publicKey: String = ""
        var allowedIPs: [String]?
        var endpoint: String?
        var online: Bool = false
        var lastHandshake: Int64?
        var id: String { publicKey }
    }

    /// off, starting, running, error
    var state: String = "off"
    var error: String?
    var addresses: [String]?
    var publicKey: String?
    var peers: [Peer]?

    var running: Bool { state == "running" }
}

extension AppModel {
    static let wireguardOnKey = "wireguardOn"

    var wireguardOn: Bool { UserDefaults.standard.bool(forKey: Self.wireguardOnKey) }

    /// Where the configuration is kept: it holds this phone's private key, so only in the app's own
    /// files, unreadable until the phone is first unlocked.
    private var wireguardURL: URL {
        let dir = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir.appendingPathComponent("wireguard.conf")
    }

    var wireguardConfig: String { (try? String(contentsOf: wireguardURL, encoding: .utf8)) ?? "" }

    func startWireGuardIfOn() {
        let conf = wireguardConfig
        guard wireguardOn, !conf.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty, let core else { return }
        Task.detached { try? core.wireGuardStart(conf) }
    }

    func setWireGuard(on: Bool) {
        UserDefaults.standard.set(on, forKey: Self.wireguardOnKey)
        if on {
            startWireGuardIfOn()
        } else {
            let core = core
            Task.detached { core?.wireGuardStop() }
        }
    }

    /// Saves the configuration and joins it; the reason it can't be used otherwise.
    func saveWireGuard(_ text: String) -> String? {
        let why = MobilecoreWireGuardCheck(text)
        if !why.isEmpty { return why }
        do {
            try Data(text.utf8).write(to: wireguardURL, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        } catch {
            return error.localizedDescription
        }
        UserDefaults.standard.set(true, forKey: Self.wireguardOnKey)
        startWireGuardIfOn()
        return nil
    }

    func wireguardChanged(_ data: Data) {
        guard let st = try? JSONDecoder().decode(WireGuardStatus.self, from: data) else { return }
        let was = wireguard.running
        wireguard = st
        if st.running && !was {
            core?.startDiscovery() // look for computers among the peers now
        }
    }

    /// A configuration to fill in, with a fresh key for this phone.
    static func wireguardTemplate() -> String {
        let keys = MobilecoreWireGuardNewKey().split(separator: " ")
        let priv = keys.first.map(String.init) ?? ""
        let pub = keys.count > 1 ? String(keys[1]) : ""
        return """
        # 这部手机的公钥：\(pub)
        # 把它加到电脑或服务器 WireGuard 配置的 [Peer] 里。
        [Interface]
        PrivateKey = \(priv)
        Address = 10.8.0.3/24

        # 我的电脑
        [Peer]
        PublicKey = 电脑或服务器的公钥
        AllowedIPs = 10.8.0.0/24
        Endpoint = 电脑或服务器的地址:51820
        PersistentKeepalive = 25

        """
    }
}

/// 设置 › WireGuard: the built-in network, its configuration and its peers.
struct WireGuardSection: View {
    @EnvironmentObject private var model: AppModel
    @State private var on = false
    /// The editor, kept by the settings page: a sheet on a List section goes away when the list
    /// redraws the section (the status changes every few seconds).
    @Binding var editing: Bool
    /// What the editor shows, taken once when it opens, so a redraw doesn't put a fresh template
    /// back over what is being typed.
    @Binding var draft: String

    var body: some View {
        let st = model.wireguard
        Section {
            Toggle(isOn: $on) {
                Label("内置 WireGuard", systemImage: "lock.shield")
            }
            .onChange(of: on) { _, v in
                guard v != model.wireguardOn else { return }
                model.setWireGuard(on: v)
                if v && model.wireguardConfig.isEmpty { openEditor() }
            }
            if on {
                statusRow(st)
                if st.running {
                    ForEach(st.peers ?? []) { p in
                        LabeledContent {
                            Text(p.online ? "在线" : (p.lastHandshake ?? 0) > 0 ? "不久前" : "没握手")
                                .font(.footnote)
                                .foregroundStyle(p.online ? Color.green : Color.secondary)
                        } label: {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(p.name)
                                Text(p.allowedIPs?.first ?? "").font(.caption.monospaced()).foregroundStyle(.secondary)
                            }
                        }
                    }
                }
                Button(model.wireguardConfig.isEmpty ? "添加配置…" : "编辑配置…") { openEditor() }
            }
        } header: {
            Text("WireGuard")
        } footer: {
            Text("不用装 WireGuard，也不用 VPN 权限。把这部手机加到电脑的配置里，就不用配对码。")
        }
        .onAppear { on = model.wireguardOn }
    }

    private func openEditor() {
        let conf = model.wireguardConfig
        draft = conf.isEmpty ? AppModel.wireguardTemplate() : conf
        editing = true
    }

    @ViewBuilder private func statusRow(_ st: WireGuardStatus) -> some View {
        switch st.state {
        case "running":
            Label("已连上 · \(st.addresses?.first ?? "")", systemImage: "checkmark.circle.fill")
                .foregroundStyle(.green)
            if let key = st.publicKey {
                Button {
                    UIPasteboard.general.string = key
                } label: {
                    LabeledContent("本机公钥") {
                        HStack(spacing: 4) {
                            Text(key.prefix(10) + "…").font(.footnote.monospaced())
                            Image(systemName: "doc.on.doc").font(.footnote)
                        }
                    }
                }
                .tint(.primary)
            }
        case "error":
            Text(st.error ?? "出错了").foregroundStyle(.red).font(.footnote)
        case "starting":
            HStack(spacing: 8) {
                ProgressView()
                Text("正在启动…").foregroundStyle(.secondary)
            }
        default:
            Text(model.wireguardConfig.isEmpty ? "还没有配置" : "已关闭").foregroundStyle(.secondary)
        }
    }
}

/// Paste, import or edit the wg-quick configuration.
struct WireGuardEditor: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @Binding var text: String
    @State private var error: String?
    @State private var importing = false

    var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                TextEditor(text: $text)
                    .font(.system(.footnote, design: .monospaced))
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .padding(.horizontal, 12)
                if let error {
                    Text(error).font(.footnote).foregroundStyle(.red)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(12)
                }
            }
            .navigationTitle("WireGuard 配置")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存") {
                        if let why = model.saveWireGuard(text) {
                            error = why
                        } else {
                            dismiss()
                        }
                    }
                }
                ToolbarItemGroup(placement: .bottomBar) {
                    Button {
                        if let s = UIPasteboard.general.string { text = s }
                    } label: {
                        Label("粘贴", systemImage: "doc.on.clipboard")
                    }
                    Button {
                        importing = true
                    } label: {
                        Label("导入 .conf 文件", systemImage: "square.and.arrow.down")
                    }
                    Spacer()
                    Button("用模板") { text = AppModel.wireguardTemplate() }
                }
            }
            .fileImporter(isPresented: $importing, allowedContentTypes: [.data, .plainText]) { result in
                guard case let .success(url) = result else { return }
                let ok = url.startAccessingSecurityScopedResource()
                defer { if ok { url.stopAccessingSecurityScopedResource() } }
                if let s = try? String(contentsOf: url, encoding: .utf8) { text = s }
            }
        }
    }
}
