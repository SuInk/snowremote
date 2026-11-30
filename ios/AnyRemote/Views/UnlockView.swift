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
                } header: {
                    Text("\(hostName) 的登录密码")
                } footer: {
                    if let error {
                        Text(error).foregroundStyle(.red)
                    } else if let s = model.unlockStatus, s.wrongPassword {
                        Text("保存的密码不对了（可能在电脑上改过密码），请重新输入。").foregroundStyle(.red)
                    } else {
                        Text("密码只为这台电脑加密后发过去，网关和其他人都看不到。")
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
        let working = status?.phase == .working
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .top, spacing: 12) {
                Image(systemName: working ? "lock.open.rotation" : "lock.fill")
                    .font(.title3)
                    .foregroundStyle(.orange)
                    .symbolEffect(.pulse, isActive: working)
                VStack(alignment: .leading, spacing: 3) {
                    Text(working ? "正在解锁…" : "电脑已锁屏").fontWeight(.semibold)
                    Text(detail(status)).font(.subheadline).foregroundStyle(status?.phase == .failed ? Color.red : Color.secondary)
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
                    .disabled(working)
                    if model.unlockSettings.saved {
                        Button("换个密码") { model.unlockSheet = true }
                            .glassButtonStyle()
                    }
                }
            }
        }
        .foregroundStyle(dark ? Color.white : Color.primary)
    }

    private func detail(_ s: UnlockStatus?) -> String {
        if let s, s.phase != .done, !s.message.isEmpty { return s.message }
        if model.unlockSettings.saved {
            return model.unlockSettings.auto ? "已开启自动解锁，点「解锁」可以立即再试一次。" : "已保存这台电脑的密码，点「解锁」即可。"
        }
        return "解锁后才能看到和操作窗口。"
    }
}

/// The connected computer's unlock settings, for 我的.
struct UnlockSettingsSection: View {
    @EnvironmentObject private var model: AppModel
    @State private var confirmForget = false

    var body: some View {
        let s = model.unlockSettings
        if model.connection.phase == .connected, s.canUnlock {
            Section {
                if s.saved {
                    Toggle(isOn: Binding(get: { s.auto }, set: { model.setAutoUnlock($0) })) {
                        Label("锁屏时自动解锁", systemImage: "lock.open")
                    }
                    Button { model.unlockSheet = true } label: { Label("更换保存的密码", systemImage: "key") }
                    Button(role: .destructive) { confirmForget = true } label: { Label("删除保存的密码", systemImage: "trash") }
                } else {
                    Button { model.unlockSheet = true } label: { Label("保存登录密码，用来解锁", systemImage: "key") }
                }
            } header: {
                Text("解锁 \(model.connection.host.hostname)")
            } footer: {
                Text("电脑锁屏时，手机可以帮它解锁。密码加密存在电脑上，这台手机只留打开它的钥匙；在电脑上改了登录密码后，需要重新输入一次。")
            }
            .confirmationDialog("删除后不能自动解锁这台电脑了。", isPresented: $confirmForget, titleVisibility: .visible) {
                Button("删除保存的密码", role: .destructive) { model.forgetUnlock() }
            }
        }
    }
}
