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

/// The lock over a remote screen, laid out as the desktop app's (mac_devices.go
/// renderMacLockOverlayContent): the lock, the computer's name, and the password typed right here;
/// one button when it is saved.
struct LockPage: View {
    @EnvironmentObject private var model: AppModel
    /// The pane being operated: its password box takes the keyboard at once.
    let asks: Bool
    /// The phone's keyboard came up for the password, or went.
    var onKeyboard: (Bool) -> Void = { _ in }
    @State private var password = ""
    @State private var shown = false
    @State private var keep = true
    @State private var changing = false
    @State private var error: String?
    @FocusState private var focused: Bool

    private var name: String {
        let id = model.connection.host.hostID
        let n = model.computerNames[id] ?? model.snapshot?.host.hostname ?? ""
        return n.isEmpty ? "电脑" : n
    }
    private var canUnlock: Bool { model.unlockSettings.canUnlock || model.snapshot?.host.canUnlock == true }
    private var typed: Bool { !model.unlockSettings.saved || changing || model.unlockStatus?.wrongPassword == true }

    var body: some View {
        let status = model.unlockStatus
        let phase = LockPhase(host: model.snapshot?.host, status: status)
        VStack(spacing: 10) {
            LockGlyph(phase: phase)
                .font(.system(size: 24, weight: .medium))
                .frame(width: 60, height: 60)
                .background(.white.opacity(0.14), in: Circle())
                .overlay(Circle().strokeBorder(.white.opacity(0.22)))
            Text(phase == .opened ? "\(name) 已解锁" : "\(name) 已锁屏")
                .font(.title3.weight(.semibold)).lineLimit(1)
            // Opened: nothing left to press, and the lock stays where it is.
            VStack(spacing: 10) {
                note(phase, status)
                if canUnlock {
                    Group {
                        if typed { passwordBox(phase) } else { savedButton(phase) }
                    }
                    .padding(.top, 4)
                    options
                }
            }
            .opacity(phase == .opened ? 0 : 1)
        }
        .foregroundStyle(Color.white)
        .frame(maxWidth: 320)
        .padding(.horizontal, 24)
        .onAppear { if asks, canUnlock, typed { focused = true } }
        .onChange(of: focused) { _, now in onKeyboard(now) }
        .onDisappear { if focused { onKeyboard(false) } }
        .onChange(of: typed) { _, now in if asks, now { focused = true } }
        .onChange(of: phase) { _, now in if now == .opened { focused = false; password = ""; changing = false } }
        .onChange(of: model.unlockFailures) { _, _ in if asks, typed { focused = true } }
    }

    @ViewBuilder
    private func note(_ phase: LockPhase, _ s: UnlockStatus?) -> some View {
        let failed = error ?? (s?.phase == .failed ? s?.message : nil)
        Group {
            if phase == .working {
                Text("正在解锁…")
            } else if let failed, !failed.isEmpty {
                Text(failed).foregroundStyle(Color(red: 1, green: 0.5, blue: 0.47))
            } else if !canUnlock {
                Text("在电脑上解锁后，才能看到和操作画面")
            } else if !typed {
                Text("已保存登录密码，点一下就能解锁")
            } else {
                let user = model.unlockSettings.loginUser
                Text(user.isEmpty ? "输入电脑的登录密码" : "输入账户 \(user) 的登录密码")
            }
        }
        .font(.subheadline)
        .foregroundStyle(.white.opacity(0.72))
        .multilineTextAlignment(.center)
    }

    private func passwordBox(_ phase: LockPhase) -> some View {
        HStack(spacing: 4) {
            Group {
                if shown {
                    TextField("", text: $password, prompt: prompt)
                } else {
                    SecureField("", text: $password, prompt: prompt)
                }
            }
            .textContentType(.password)
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
            .submitLabel(.go)
            .focused($focused)
            .onSubmit(submit)
            .accessibilityLabel("登录密码")
            if !password.isEmpty {
                Button { shown.toggle(); focused = true } label: {
                    Image(systemName: shown ? "eye.slash" : "eye").frame(width: 36, height: 44)
                }
                .foregroundStyle(.white.opacity(0.7))
                .accessibilityLabel(shown ? "隐藏密码" : "显示密码")
            }
            Button(action: submit) {
                Group {
                    if phase == .working {
                        ProgressView().tint(.white)
                    } else {
                        Image(systemName: "arrow.right").font(.system(size: 16, weight: .semibold))
                    }
                }
                .frame(width: 38, height: 38)
                .background(password.isEmpty && phase != .working ? Color.white.opacity(0.14) : Color.accentColor, in: Circle())
                .frame(width: 44, height: 44)
                .contentShape(Rectangle())
            }
            .disabled(password.isEmpty || phase != .locked)
            .accessibilityLabel("解锁")
        }
        .buttonStyle(.plain)
        .padding(.leading, 18)
        .padding(.trailing, 3)
        .frame(height: 50)
        .background(.white.opacity(focused ? 0.2 : 0.14), in: Capsule())
        .overlay(Capsule().strokeBorder(focused ? Color.accentColor : .white.opacity(0.24), lineWidth: 1.5))
        .lockShake(model.unlockFailures)
    }

    private var prompt: Text { Text("输入密码…").foregroundStyle(.white.opacity(0.46)) }

    private func savedButton(_ phase: LockPhase) -> some View {
        Button { model.unlockNow() } label: {
            Label("解锁并进入", systemImage: "lock.open.fill").fontWeight(.semibold)
                .frame(maxWidth: .infinity, minHeight: 50)
                .background(Color.accentColor, in: Capsule())
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .opacity(phase == .working ? 0.6 : 1)
        .disabled(phase != .locked)
        .lockShake(model.unlockFailures)
    }

    private var options: some View {
        HStack(spacing: 8) {
            let on = typed ? keep : model.unlockSettings.auto
            Button {
                if typed { keep.toggle() } else { model.setAutoUnlock(!on) }
            } label: {
                Label(typed ? "记住，下次自动解锁" : "自动解锁", systemImage: on ? "checkmark.square.fill" : "square")
                    .frame(minHeight: 44).contentShape(Rectangle())
            }
            .accessibilityAddTraits(on ? .isSelected : [])
            if model.unlockSettings.saved {
                Button(typed ? "取消" : "换个密码") {
                    password = ""
                    error = nil
                    changing = !typed
                    if !changing { focused = false }
                }
                .frame(minHeight: 44)
                .padding(.leading, 12)
                .opacity(model.unlockStatus?.wrongPassword == true ? 0 : 1) // the saved one doesn't work: nothing to go back to
            }
        }
        .buttonStyle(.plain)
        .font(.footnote)
        .foregroundStyle(.white.opacity(0.8))
    }

    private func submit() {
        guard !password.isEmpty else { return }
        error = model.unlock(password: password, save: keep, auto: keep)
        if error == nil { password = "" }
    }
}

/// 服务器密码和密钥 › 已删除的电脑: login passwords still saved for computers no longer in the list, to be
/// taken away. The others' are in each computer's 编辑 page.
struct UnlockPasswordsSection: View {
    @EnvironmentObject private var model: AppModel
    @State private var entries: [AppModel.UnlockEntry] = []

    var body: some View {
        Group {
            if !entries.isEmpty {
                Section {
                    ForEach(entries) { e in
                        NavigationLink {
                            UnlockPasswordDetail(entry: e)
                        } label: {
                            Label(e.name, systemImage: "laptopcomputer")
                        }
                    }
                } header: {
                    Text("已删除的电脑")
                } footer: {
                    Text("还留着这些电脑的开机密码，不用了可以删掉。")
                }
            }
        }
        .onAppear(perform: load)
        .onChange(of: model.unlockSettings) { _, _ in load() }
    }

    private func load() {
        entries = model.unlockEntries().filter { e in e.saved && !model.saved.contains { $0.hostID == e.id } }
    }
}

/// 编辑 › 开机密码: one computer's: save or change it (while connected to it: the computer keeps it sealed,
/// this phone only the key), auto-unlock, delete.
struct UnlockPasswordDetail: View {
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
                } else {
                    Text("电脑锁屏时，手机用它帮电脑解锁。密码加密存在电脑上，这台手机只留打开它的钥匙。")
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
