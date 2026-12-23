import SwiftUI

/// Asks for the computer's login password to unlock its screen, and whether to keep it for next time.
struct UnlockSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @State private var password = ""
    @State private var save = true
    @State private var auto = true
    @State private var error: String?
    @FocusState private var focused: Bool
    @State private var refused = 0

    private var hostName: String { model.snapshot?.host.hostname ?? "电脑" }
    private var user: String { model.unlockSettings.loginUser.isEmpty ? model.snapshot?.host.loginUser ?? "" : model.unlockSettings.loginUser }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    SecureField(user.isEmpty ? "登录密码" : "\(user) 的登录密码", text: $password)
                        .textContentType(.password)
                        .focused($focused)
                        .onSubmit(submit)
                        .lockShake(refused)
                } header: {
                    Text("\(hostName) 的登录密码")
                } footer: {
                    if let error {
                        Text(error).foregroundStyle(.red)
                    } else if let s = model.unlockStatus, s.wrongPassword {
                        Text("保存的密码不对了（可能在电脑上改过密码），请重新输入。").foregroundStyle(.red)
                    } else {
                        Text("密码只为这台电脑加密后发过去，其他人都看不到。")
                    }
                }

                Section {
                    Toggle("记住密码", isOn: $save)
                    Toggle("电脑锁屏时自动解锁", isOn: $auto)
                        .disabled(!save)
                } footer: {
                    Text("密码加密后存在电脑上，这台手机只留一把能打开它的钥匙，以后解锁只发钥匙，密码不再经过网络。开启自动解锁后，连上电脑时如果它锁着屏，手机会自动帮它解锁。")
                }
            }
            .navigationTitle("解锁电脑")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("解锁", action: submit).disabled(password.isEmpty)
                }
            }
            .onAppear {
                focused = true
                if model.unlockSettings.saved { auto = model.unlockSettings.auto || model.unlockStatus?.wrongPassword == true }
            }
        }
        .presentationDetents([.medium, .large])
    }

    private func submit() {
        guard !password.isEmpty else { return }
        if let err = model.unlock(password: password, save: save, auto: save && auto) {
            error = err
            refused += 1
            return
        }
        password = ""
        dismiss()
    }
}

/// The lock state where it matters: what's happening, and the way to unlock.
struct LockBanner: View {
    @EnvironmentObject private var model: AppModel
    var dark = false

    var body: some View {
        let status = model.unlockStatus
        let phase = LockPhase(host: model.snapshot?.host, status: status)
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .top, spacing: 12) {
                LockGlyph(phase: phase).font(.title3)
                VStack(alignment: .leading, spacing: 3) {
                    Text(phase.title).fontWeight(.semibold)
                    Text(phase == .opened ? "可以看到和操作窗口了" : detail(status)).font(.subheadline)
                        .foregroundStyle(phase == .locked && status?.phase == .failed ? Color.red : Color.secondary)
                }
            }
            if model.unlockSettings.canUnlock || model.snapshot?.host.canUnlock == true {
                HStack(spacing: 10) {
                    Button {
                        model.unlockNow()
                    } label: {
                        Label(model.unlockSettings.saved ? "解锁" : "输入密码解锁", systemImage: "lock.open")
                            .frame(maxWidth: .infinity)
                    }
                    .glassProminentButtonStyle()
                    .disabled(phase != .locked)
                    if model.unlockSettings.saved {
                        Button("换个密码") { model.unlockSheet = true }
                            .glassButtonStyle()
                    }
                }
                .opacity(phase == .opened ? 0 : 1) // nothing left to press; the lock stays where it is
            }
        }
        .foregroundStyle(dark ? Color.white : Color.primary)
        .lockShake(model.unlockFailures)
    }

    private func detail(_ s: UnlockStatus?) -> String {
        if let s, s.phase != .done, !s.message.isEmpty { return s.message }
        if model.unlockSettings.saved {
            return model.unlockSettings.auto ? "已开启自动解锁，点「解锁」可以立即再试一次。" : "已保存这台电脑的密码，点「解锁」即可。"
        }
        return "解锁后才能看到和操作窗口。"
    }
}

/// 凭证 › 电脑登录密码: every computer this phone knows, saved or not. A password is saved while
/// connected to that computer (it keeps the password sealed, this phone only the key); taking one away
/// or turning auto-unlock on and off works any time.
struct UnlockPasswordsSection: View {
    @EnvironmentObject private var model: AppModel
    @State private var entries: [AppModel.UnlockEntry] = []

    var body: some View {
        Section {
            if entries.isEmpty {
                Text("还没有连接过电脑").foregroundStyle(Color.secondary)
            }
            ForEach(entries) { e in
                NavigationLink {
                    UnlockPasswordDetail(entry: e)
                } label: {
                    LabeledContent {
                        Text(e.saved ? "已保存" : "未保存")
                    } label: {
                        Label(e.name, systemImage: "laptopcomputer")
                    }
                }
            }
        } header: {
            Text("电脑登录密码")
        } footer: {
            Text("电脑锁屏时，手机用它帮电脑解锁。密码加密存在电脑上，这台手机只留打开它的钥匙。")
        }
        .onAppear { entries = model.unlockEntries() }
        .onChange(of: model.unlockSettings) { _, _ in entries = model.unlockEntries() }
    }
}

/// One computer's unlock password: save or change it (while connected to it), auto-unlock, delete.
private struct UnlockPasswordDetail: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let entry: AppModel.UnlockEntry
    @State private var auto = false
    @State private var confirmForget = false

    private var connectedHere: Bool { model.connection.phase == .connected && model.connection.host.hostID == entry.id }

    var body: some View {
        List {
            Section {
                LabeledContent("密码", value: entry.saved ? "已保存" : "未保存")
                if connectedHere, model.unlockSettings.canUnlock {
                    Button(entry.saved ? "修改密码" : "保存密码") { model.unlockSheet = true }
                }
            } footer: {
                if !connectedHere {
                    Text("连上这台电脑后才能保存或修改密码：密码要交给电脑加密保管。")
                }
            }
            if entry.saved {
                Section {
                    Toggle("锁屏时自动解锁", isOn: $auto)
                        .onChange(of: auto) { _, v in model.setAutoUnlock(v, for: entry.id) }
                    Button("删除保存的密码", role: .destructive) { confirmForget = true }
                }
            }
        }
        .navigationTitle(entry.name)
        .navigationBarTitleDisplayMode(.inline)
        .onAppear { auto = entry.auto }
        .confirmationDialog("删除后不能自动解锁这台电脑了。", isPresented: $confirmForget, titleVisibility: .visible) {
            Button("删除保存的密码", role: .destructive) {
                model.forgetUnlock(for: entry.id)
                dismiss()
            }
        }
    }
}
