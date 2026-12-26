import Mobilecore
import SwiftUI
import UniformTypeIdentifiers

// 设置 › 服务器密码和密钥: what this phone signs in to servers with. Its own key (to copy to a server), keys
// added from elsewhere, the passwords remembered, and the servers whose fingerprints it trusts.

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
        passwords = decode(core.sshPasswordsJSON()) ?? []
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

    func forget(_ p: SSHSavedPassword) {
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

    init(core: MobilecoreCore?) {
        _creds = StateObject(wrappedValue: SSHCredentials(core: core))
    }

    var body: some View {
        List {
            Section {
                if creds.passwords.isEmpty {
                    Text("没有记住的密码").foregroundStyle(Color.secondary)
                }
                ForEach(creds.passwords) { p in
                    VStack(alignment: .leading, spacing: 2) {
                        Text(p.label)
                        Text(p.target).font(.footnote).foregroundStyle(Color.secondary)
                    }
                    .swipeActions {
                        Button("忘记", role: .destructive) { creds.forget(p) }
                    }
                }
            } header: {
                Text("记住的密码")
            } footer: {
                Text("输入密码时打开「记住密码」，下次就不用再输。密码只存在这台手机上，左滑可以忘记。")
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
                Text("把公钥加到服务器的 ~/.ssh/authorized_keys 里，以后登录不用输密码。")
            }

            Section {
                NavigationLink {
                    TrustedServers(creds: creds)
                } label: {
                    LabeledContent { Text("\(creds.known.count) 台") } label: { Label("信任的服务器", systemImage: "checkmark.shield") }
                }
            }

            UnlockPasswordsSection()
        }
        .navigationTitle("服务器密码和密钥")
        .navigationBarTitleDisplayMode(.inline)
        .onAppear { creds.load() }
        .sheet(isPresented: $adding) {
            SSHAddKeySheet(creds: creds)
        }
        .confirmationDialog(
            "删除密钥「\(removing?.name ?? "")」？",
            isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } }),
            titleVisibility: .visible,
            presenting: removing
        ) { k in
            Button("删除密钥", role: .destructive) { creds.remove(k) }
        } message: { _ in
            Text("只从这台手机上删除，原来的密钥文件不受影响。")
        }
    }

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

/// 信任的服务器: those whose fingerprint was checked on the first connection.
private struct TrustedServers: View {
    @ObservedObject var creds: SSHCredentials

    var body: some View {
        List {
            Section {
                if creds.known.isEmpty {
                    Text("还没有信任的服务器").foregroundStyle(Color.secondary)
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
                    .swipeActions {
                        Button("忘记", role: .destructive) { creds.forget(s) }
                    }
                }
            } footer: {
                Text("第一次连接时核对过指纹的服务器。忘记后，下次连接会重新让你核对。")
            }
        }
        .navigationTitle("信任的服务器")
        .navigationBarTitleDisplayMode(.inline)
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
                Text("把这一行加到服务器的 ~/.ssh/authorized_keys 里，就能用这把密钥登录。")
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
                    TextField("名字（可不填）", text: $name)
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
                    Text("以 -----BEGIN 开头的整段内容，比如电脑上的 ~/.ssh/id_ed25519。")
                }
                Section {
                    SecureField("密钥的密码（没有就不填）", text: $passphrase)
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
                    error = "读不了这个文件"
                }
            }
        }
    }
}
