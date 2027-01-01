import Mobilecore
import SwiftUI
import UniformTypeIdentifiers

// 设置 › 密码和密钥: the unlock passwords remembered for computers, and what this phone signs in to servers with:
// the passwords remembered, its own key (to copy to a server), keys added from elsewhere, and the servers whose
// fingerprints it trusts.

struct SSHKeyInfo: Decodable, Identifiable, Hashable {
    var id: String
    var name: String
    var type: String
    var fingerprint: String
    var publicKey: String
    var added: Int64

    enum CodingKeys: String, CodingKey {
        case id, name, type, fingerprint, added
        case publicKey = "public_key"
    }

    var isDevice: Bool { id == "device" }
}

struct SSHSavedPassword: Decodable, Identifiable, Hashable {
    var id: String
    var label: String
    var target: String

    static func remembered(in core: MobilecoreCore?) -> [Self] {
        guard let core else { return [] }
        return (try? JSONDecoder().decode([Self].self, from: Data(core.sshPasswordsJSON().utf8))) ?? []
    }
}

struct SSHKnownServer: Decodable, Identifiable, Hashable {
    var server: String
    var fingerprint: String
    var id: String { server }
}

@MainActor
final class SSHCredentials: ObservableObject {
    @Published private(set) var keys: [SSHKeyInfo] = []
    @Published private(set) var passwords: [SSHSavedPassword] = []
    @Published private(set) var known: [SSHKnownServer] = []
    private let core: MobilecoreCore?

    init(core: MobilecoreCore?) {
        self.core = core
        load()
    }

    func load() {
        guard let core else { return }
        keys = decode(core.sshKeysJSON()) ?? []
        var remembered = SSHSavedPassword.remembered(in: core)
        let hosts: [SSHHost] = decode(core.sshHostsJSON()) ?? []
        for host in hosts where host.isDesktop && Keychain.contains(host.desktopPasswordKey) {
            if !remembered.contains(where: { $0.id == host.id }) {
                remembered.append(SSHSavedPassword(id: host.id, label: host.label, target: host.target))
            }
        }
        passwords = remembered
        known = decode(core.sshKnownJSON()) ?? []
    }

    private func decode<T: Decodable>(_ json: String) -> T? {
        try? JSONDecoder().decode(T.self, from: Data(json.utf8))
    }

    /// Adds a key; the core's message (in Chinese) when it can't.
    func addKey(name: String, privateKey: String, passphrase: String) -> String? {
        guard let core else { return "核心未启动" }
        var err: NSError?
        _ = core.addSSHKey(name, privateKey: privateKey, passphrase: passphrase, error: &err)
        if let err { return err.localizedDescription }
        load()
        return nil
    }

    func remove(_ k: SSHKeyInfo) {
        core?.removeSSHKey(k.id)
        load()
    }

    func updatePassword(_ p: SSHSavedPassword, to password: String) {
        if let core, let hosts: [SSHHost] = decode(core.sshHostsJSON()),
           let host = hosts.first(where: { $0.id == p.id && $0.isDesktop }) {
            Keychain.set(host.desktopPasswordKey, password.isEmpty ? nil : password)
        } else {
            core?.setSSHPassword(p.id, password: password)
        }
        load()
    }

    func forget(_ p: SSHSavedPassword) {
        if let core, let hosts: [SSHHost] = decode(core.sshHostsJSON()),
           let host = hosts.first(where: { $0.id == p.id && $0.isDesktop }) {
            Keychain.set(host.desktopPasswordKey, nil)
        }
        core?.setSSHPassword(p.id, password: "")
        load()
    }

    func forget(_ s: SSHKnownServer) {
        core?.forgetSSHKnown(s.server)
        load()
    }
}

struct SSHCredentialsView: View {
    @EnvironmentObject private var model: AppModel
    @StateObject private var creds: SSHCredentials
    @State private var adding = false
    @State private var removing: SSHKeyInfo?
    @State private var copied = false
    @State private var computers: [AppModel.UnlockEntry] = []
    @State private var forgettingComputer: AppModel.UnlockEntry?
    @State private var forgetting: SSHSavedPassword?

    init(core: MobilecoreCore?) {
        _creds = StateObject(wrappedValue: SSHCredentials(core: core))
    }

    var body: some View {
        List {
            if !computers.isEmpty {
                Section {
                    ForEach(computers) { e in
                        NavigationLink {
                            UnlockPasswordDetail(entry: e)
                        } label: {
                            LabeledContent { Text(e.auto ? "自动解锁" : "已保存") } label: { Text(e.name) }
                        }
                        .swipeActions(allowsFullSwipe: false) {
                            Button("删除") { forgettingComputer = e }.tint(.red)
                        }
                    }
                } header: {
                    Text("电脑开机密码")
                } footer: {
                    Text("也可在「我的设备」中点击对应电脑管理；左滑可以删除。")
                }
            }

            Section {
                if creds.passwords.isEmpty {
                    Text("暂无已保存的密码").foregroundStyle(Color.secondary)
                }
                ForEach(creds.passwords) { p in
                    NavigationLink {
                        ServerPasswordDetail(creds: creds, entry: p)
                    } label: {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(p.label)
                            Text(p.target).font(.footnote).foregroundStyle(Color.secondary)
                        }
                    }
                    .contextMenu {
                        Button { UIPasteboard.general.string = p.target } label: {
                            Label("复制地址", systemImage: "doc.on.doc")
                        }
                        Button(role: .destructive) { forgetting = p } label: {
                            Label("删除", systemImage: "trash")
                        }
                    }
                    .swipeActions(allowsFullSwipe: false) {
                        Button("删除") { forgetting = p }.tint(.red)
                    }
                }
            } header: {
                Text("服务器密码")
            } footer: {
                if !creds.passwords.isEmpty { Text("密码仅保存在本机钥匙串中；轻点可修改，左滑可删除。") }
            }

            Section {
                ForEach(creds.keys) { k in
                    NavigationLink {
                        SSHKeyDetail(key: k)
                    } label: {
                        keyRow(k)
                    }
                    .swipeActions {
                        if !k.isDevice {
                            Button("删除", role: .destructive) { removing = k }
                        }
                    }
                }
                Button {
                    adding = true
                } label: {
                    Label("添加密钥", systemImage: "plus")
                }
            } header: {
                Text("SSH 密钥")
            } footer: {
                Text("将公钥添加到服务器的 ~/.ssh/authorized_keys 即可免密登录。")
            }

            Section {
                NavigationLink {
                    TrustedServers(creds: creds)
                } label: {
                    LabeledContent { Text("\(creds.known.count) 台") } label: { Label("信任的服务器", systemImage: "checkmark.shield") }
                }
            }
        }
        .navigationTitle("凭证")
        .navigationBarTitleDisplayMode(.inline)
        .onAppear {
            creds.load()
            loadComputers()
        }
        .onChange(of: model.unlockSettings) { _, _ in loadComputers() }
        .onChange(of: model.unlockRevision) { _, _ in loadComputers() }
        .sheet(isPresented: $adding) {
            SSHAddKeySheet(creds: creds)
        }
        .alert(
            "删除「\(forgettingComputer?.name ?? "")」的开机密码？",
            isPresented: Binding(get: { forgettingComputer != nil }, set: { if !$0 { forgettingComputer = nil } }),
            presenting: forgettingComputer
        ) { e in
            Button("取消", role: .cancel) {}
            Button("删除", role: .destructive) {
                model.forgetUnlock(for: e.id)
                loadComputers()
            }
        } message: { _ in
            Text("删除后将无法自动解锁该电脑。")
        }
        .alert(
            "删除「\(forgetting?.label ?? "")」的密码？",
            isPresented: Binding(get: { forgetting != nil }, set: { if !$0 { forgetting = nil } }),
            presenting: forgetting
        ) { p in
            Button("取消", role: .cancel) {}
            Button("删除", role: .destructive) { creds.forget(p) }
        } message: { _ in
            Text("下次连接要重新输入。")
        }
        .alert(
            "删除密钥「\(removing?.name ?? "")」？",
            isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } }),
            presenting: removing
        ) { k in
            Button("取消", role: .cancel) {}
            Button("删除", role: .destructive) { creds.remove(k) }
        } message: { _ in
            Text("原来的密钥文件不受影响。")
        }
    }

    private func loadComputers() { computers = model.unlockEntries().filter(\.saved) }

    private func keyRow(_ k: SSHKeyInfo) -> some View {
        HStack(spacing: 12) {
            Image(systemName: k.isDevice ? "iphone" : "key.horizontal")
                .foregroundStyle(Color.accentColor)
                .frame(width: 24)
            VStack(alignment: .leading, spacing: 2) {
                Text(k.name)
                Text("\(k.type.replacingOccurrences(of: "ssh-", with: "")) · \(k.fingerprint)")
                    .font(.system(.caption, design: .monospaced))
                    .foregroundStyle(Color.secondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            if k.isDevice {
                Spacer(minLength: 0)
                Button(copied ? "已复制" : "复制公钥") {
                    UIPasteboard.general.string = k.publicKey
                    copied = true
                }
                .buttonStyle(.borderless)
            }
        }
    }
}

/// 服务器的密码详情：查看地址、更新密码或删除。
private struct ServerPasswordDetail: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var creds: SSHCredentials
    let entry: SSHSavedPassword
    @State private var password = ""
    @State private var reveal = false
    @State private var saved = false
    @State private var copied = false
    @State private var confirmDelete = false

    var body: some View {
        Form {
            Section {
                LabeledContent("名称", value: entry.label)
                Button {
                    UIPasteboard.general.string = entry.target
                    copied = true
                    Task {
                        try? await Task.sleep(for: .seconds(1.5))
                        copied = false
                    }
                } label: {
                    LabeledContent("地址") {
                        HStack(spacing: 6) {
                            Text(entry.target)
                                .font(.callout.monospaced())
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                                .truncationMode(.middle)
                            if copied {
                                Image(systemName: "checkmark").font(.caption.weight(.semibold)).foregroundStyle(.green)
                            }
                        }
                    }
                }
                .buttonStyle(.plain)
                .contextMenu {
                    Button { UIPasteboard.general.string = entry.target } label: {
                        Label("复制 \(entry.target)", systemImage: "doc.on.doc")
                    }
                }
            }

            Section {
                HStack(spacing: 8) {
                    Group {
                        if reveal {
                            TextField("输入新密码", text: $password)
                        } else {
                            SecureField("输入新密码", text: $password)
                        }
                    }
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    Button {
                        reveal.toggle()
                    } label: {
                        Image(systemName: reveal ? "eye.slash" : "eye")
                            .foregroundStyle(.secondary)
                    }
                    .buttonStyle(.borderless)
                    .accessibilityLabel(reveal ? "隐藏密码" : "显示密码")
                }
                Button {
                    creds.updatePassword(entry, to: password)
                    password = ""
                    saved = true
                    Task {
                        try? await Task.sleep(for: .seconds(1.5))
                        saved = false
                    }
                } label: {
                    HStack {
                        Text(saved ? "已更新密码" : "保存新密码")
                        if saved {
                            Spacer()
                            Image(systemName: "checkmark").foregroundStyle(.green)
                        }
                    }
                }
                .disabled(password.isEmpty)
            } header: {
                Text("修改密码")
            } footer: {
                Text("密码仅保存在本机钥匙串中，不上传云端。")
            }

            Section {
                Button("删除密码", role: .destructive) { confirmDelete = true }
            }
        }
        .navigationTitle(entry.label)
        .navigationBarTitleDisplayMode(.inline)
        .alert("删除「\(entry.label)」的密码？", isPresented: $confirmDelete) {
            Button("取消", role: .cancel) {}
            Button("删除", role: .destructive) {
                creds.forget(entry)
                dismiss()
            }
        } message: {
            Text("下次连接要重新输入。")
        }
    }
}

/// 信任的服务器: those whose fingerprint was checked on the first connection.
private struct TrustedServers: View {
    @ObservedObject var creds: SSHCredentials
    @State private var forgetting: SSHKnownServer?

    var body: some View {
        List {
            Section {
                if creds.known.isEmpty {
                    Text("暂无信任的服务器").foregroundStyle(Color.secondary)
                }
                ForEach(creds.known) { s in
                    VStack(alignment: .leading, spacing: 2) {
                        Text(s.server)
                        Text(s.fingerprint)
                            .font(.system(.caption, design: .monospaced))
                            .foregroundStyle(Color.secondary)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                    .swipeActions(allowsFullSwipe: false) {
                        Button("忘记") { forgetting = s }.tint(.red)
                    }
                }
            }
        }
        .navigationTitle("信任的服务器")
        .navigationBarTitleDisplayMode(.inline)
        .alert(
            "忘记「\(forgetting?.server ?? "")」的指纹？",
            isPresented: Binding(get: { forgetting != nil }, set: { if !$0 { forgetting = nil } }),
            presenting: forgetting
        ) { s in
            Button("取消", role: .cancel) {}
            Button("忘记", role: .destructive) { creds.forget(s) }
        } message: { _ in
            Text("下次连接要重新核对。")
        }
    }
}

/// A key's public half and fingerprint, to copy.
private struct SSHKeyDetail: View {
    let key: SSHKeyInfo

    var body: some View {
        Form {
            Section {
                SSHPublicKeyView(key: key.publicKey)
            } header: {
                Text("公钥")
            } footer: {
                Text("将以上公钥添加到服务器的 ~/.ssh/authorized_keys 即可使用此密钥登录。")
            }
            Section {
                LabeledContent("类型", value: key.type)
                LabeledContent("指纹") {
                    Text(key.fingerprint)
                        .font(.system(.footnote, design: .monospaced))
                        .textSelection(.enabled)
                }
                if key.added > 0 {
                    LabeledContent("添加于", value: Date(timeIntervalSince1970: TimeInterval(key.added)).formatted(date: .abbreviated, time: .shortened))
                }
            }
        }
        .navigationTitle(key.name)
        .navigationBarTitleDisplayMode(.inline)
    }
}

/// Adding a private key: pasted or from a file, with its passphrase if it has one.
private struct SSHAddKeySheet: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var creds: SSHCredentials
    @State private var name = ""
    @State private var text = ""
    @State private var passphrase = ""
    @State private var error: String?
    @State private var picking = false

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("名称（选填）", text: $name)
                }
                Section {
                    TextEditor(text: $text)
                        .font(.system(.footnote, design: .monospaced))
                        .frame(minHeight: 160)
                        .autocorrectionDisabled()
                        .textInputAutocapitalization(.never)
                    Button {
                        if let s = UIPasteboard.general.string { text = s }
                    } label: {
                        Label("粘贴", systemImage: "doc.on.clipboard")
                    }
                    Button {
                        picking = true
                    } label: {
                        Label("从文件导入", systemImage: "folder")
                    }
                } header: {
                    Text("私钥")
                } footer: {
                    Text("粘贴以 -----BEGIN 开头的完整私钥内容（如 ~/.ssh/id_ed25519）。")
                }
                Section {
                    SecureField("私钥口令（无口令可留空）", text: $passphrase)
                }
                if let error {
                    Section { Text(error).foregroundStyle(Color.red) }
                }
            }
            .navigationTitle("添加密钥")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("添加") {
                        if let e = creds.addKey(name: name, privateKey: text, passphrase: passphrase) {
                            error = e
                        } else {
                            dismiss()
                        }
                    }
                    .disabled(text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
            .fileImporter(isPresented: $picking, allowedContentTypes: [.data, .text]) { result in
                guard case let .success(url) = result else { return }
                let open = url.startAccessingSecurityScopedResource()
                defer { if open { url.stopAccessingSecurityScopedResource() } }
                if let s = try? String(contentsOf: url, encoding: .utf8) {
                    text = s
                    if name.isEmpty { name = url.lastPathComponent }
                } else {
                    error = "无法读取该文件"
                }
            }
        }
    }
}
