import SwiftUI

/// Translates unlock status / error messages produced by mobilecore and the remote host.
func unlockSay(_ msg: String) -> String {
    if msg.contains("密码不正确") || msg.contains("密码错误") {
        return say("密码错误，请重试", "Incorrect password. Try again.")
    }
    if msg.contains("仍处于锁屏状态") || msg == "未能解锁，请重试" {
        return say("未能解锁，请重试", "Couldn’t unlock. Try again.")
    }
    switch msg {
    case "正在唤醒屏幕并解锁电脑…":
        return say("正在唤醒屏幕并解锁电脑…", "Waking and unlocking the computer…")
    case "正在核对电脑的登录密码…":
        return say("正在核对电脑的登录密码…", "Verifying the computer’s login password…")
    case "没有连接电脑", "未连接":
        return say("没有连接电脑", "Not connected to a computer")
    case "请输入电脑的登录密码", "请输入登录密码":
        return say("请输入电脑的登录密码", "Enter the computer’s login password")
    case "远端 Mac 已点亮屏幕，但尚未开启「辅助功能」权限，无法自动输入锁屏密码":
        return say(msg, "The remote Mac woke up, but Accessibility access isn’t enabled yet to enter the lock-screen password")
    case "请在远程画面中的 Windows 登录界面解锁":
        return say(msg, "Unlock directly on the Windows sign-in screen in the remote view")
    default:
        return msg
    }
}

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

    private var hostName: String { model.snapshot?.host.hostname ?? say("电脑", "Computer") }
    private var user: String { model.unlockSettings.loginUser.isEmpty ? model.snapshot?.host.loginUser ?? "" : model.unlockSettings.loginUser }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    SecureField(user.isEmpty ? say("登录密码", "Login password") : say("\(user) 的登录密码", "\(user)’s login password"), text: $password)
                        .textContentType(.password)
                        .focused($focused)
                        .onChange(of: password) { _, v in if !v.isEmpty { error = nil } }
                        .onSubmit(submit)
                        .lockShake(refused)
                } header: {
                    Text(say("\(hostName) 的登录密码", "Login password for \(hostName)"))
                } footer: {
                    if let error {
                        Text(unlockSay(error)).foregroundStyle(.red)
                    } else if let s = model.unlockStatus, s.wrongPassword {
                        Text(say("已保存的密码验证未通过（电脑密码可能已更改），请重新输入。",
                                 "The saved password didn’t work (it may have changed on the computer). Enter it again.")).foregroundStyle(.red)
                    } else {
                        Text(say("密码经端到端加密后仅发送至该电脑", "Sent end-to-end encrypted only to this computer"))
                    }
                }

                Section {
                    Toggle(say("记住密码", "Remember password"), isOn: $save)
                    Toggle(say("电脑锁屏时自动解锁", "Auto-unlock when locked"), isOn: $auto)
                        .disabled(!save)
                } footer: {
                    Text(say("密码加密存储于远端电脑，本机仅保存解密密钥", "Encrypted on the computer; this device only stores the decryption key"))
                }
            }
            .navigationTitle(say("解锁电脑", "Unlock Computer"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(say("取消", "Cancel")) { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(say("解锁", "Unlock"), action: submit).disabled(password.isEmpty)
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
    static var sessionHelp: String {
        say("请稍候，登录界面可用后会自动显示。若一直未显示，请用原账号登录本机或重连 RDP，在 Windows 端 SnowRemote「设置 › 通用」中开启或更新「控制管理员窗口和锁屏」。",
            "Please wait — the sign-in screen will appear automatically once available. If it doesn’t appear, sign in locally with the same account or reconnect RDP, then enable or update “Control administrator windows and the lock screen” in SnowRemote Settings › General on Windows.")
    }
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
        return n.isEmpty ? say("电脑", "Computer") : n
    }
    private var windowsPrompt: Bool { model.snapshot?.host.os == "windows" && model.snapshot?.host.screenLocked == true }
    private var disconnected: Bool { model.snapshot?.host.sessionDisconnected == true }
    private var canUnlock: Bool { !disconnected && (model.unlockSettings.canUnlock || model.snapshot?.host.canUnlock == true) }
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
            Text(disconnected ? say("Windows 会话已断开", "Windows session disconnected") : phase == .opened ? say("\(name) 已解锁", "\(name) is unlocked") : windowsPrompt ? say("Windows 锁屏或安全提示", "Windows lock or security prompt") : say("\(name) 已锁屏", "\(name) is locked"))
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
            if disconnected {
                Text(Self.sessionHelp)
            } else if phase == .working {
                Text(say("正在解锁…", "Unlocking…"))
            } else if let failed, !failed.isEmpty {
                Text(unlockSay(failed)).foregroundStyle(Color(red: 1, green: 0.5, blue: 0.47))
            } else if let help = model.snapshot?.host.desktopPermissionHelp {
                Text(help)
            } else if windowsPrompt && !canUnlock {
                Text(say("请在被控电脑上处理系统提示或解锁，然后在 SnowRemote 设置中开启「控制管理员窗口和锁屏」。",
                         "Unlock the PC or respond to the prompt locally, then enable “Control administrator windows and the lock screen” in SnowRemote settings."))
            } else if !canUnlock {
                Text(say("需在远端电脑本地解锁后方可查看并操作画面", "Unlock directly on the computer to view and control the screen"))
            } else if !typed {
                Text(say("已保存登录密码，点击下方按钮即可解锁", "Saved login password · tap below to unlock"))
            } else {
                let user = model.unlockSettings.loginUser
                Text(user.isEmpty ? say("输入电脑的登录密码", "Enter the computer’s login password") : say("输入账户 \(user) 的登录密码", "Enter login password for \(user)"))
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
            .onChange(of: password) { _, v in if !v.isEmpty { error = nil } }
            .onSubmit(submit)
            .accessibilityLabel(say("登录密码", "Login password"))
            if !password.isEmpty {
                Button { shown.toggle(); focused = true } label: {
                    Image(systemName: shown ? "eye.slash" : "eye").frame(width: 36, height: 44)
                }
                .foregroundStyle(.white.opacity(0.7))
                .accessibilityLabel(shown ? say("隐藏密码", "Hide password") : say("显示密码", "Show password"))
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
            .accessibilityLabel(say("解锁", "Unlock"))
        }
        .buttonStyle(.bouncyIcon)
        .padding(.leading, 18)
        .padding(.trailing, 3)
        .frame(height: 50)
        .background(.white.opacity(focused ? 0.2 : 0.14), in: Capsule())
        .overlay(Capsule().strokeBorder(focused ? Color.accentColor : .white.opacity(0.24), lineWidth: 1.5))
        .lockShake(model.unlockFailures)
    }

    private var prompt: Text { Text(say("输入密码…", "Enter password…")).foregroundStyle(.white.opacity(0.46)) }

    private func savedButton(_ phase: LockPhase) -> some View {
        Button { model.unlockNow() } label: {
            Label(say("解锁并进入", "Unlock & Enter"), systemImage: "lock.open.fill").fontWeight(.semibold)
                .frame(maxWidth: .infinity, minHeight: 50)
                .background(Color.accentColor, in: Capsule())
                .contentShape(Capsule())
        }
        .buttonStyle(.bouncy)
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
                Label(typed ? say("记住密码并自动解锁", "Remember & auto-unlock") : say("自动解锁", "Auto-unlock"), systemImage: on ? "checkmark.square.fill" : "square")
                    .frame(minHeight: 44).contentShape(Rectangle())
            }
            .accessibilityAddTraits(on ? .isSelected : [])
            if model.unlockSettings.saved {
                Button(typed ? say("取消", "Cancel") : say("更换密码", "Change password")) {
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

/// 编辑 › 开机密码, and 密码和密钥: one computer's: save or change it (while connected to it: the computer keeps it sealed,
/// this phone only the key), auto-unlock, delete.
struct UnlockPasswordDetail: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let entry: AppModel.UnlockEntry
    @State private var auto = false
    @State private var confirmForget = false

    private var connectedHere: Bool { model.connection.phase == .connected && model.connection.host.hostID == entry.id }
    private var current: AppModel.UnlockEntry { model.unlockEntries().first { $0.id == entry.id } ?? entry }

    var body: some View {
        let cur = current
        List {
            Section {
                LabeledContent(say("密码", "Password"), value: cur.saved ? say("已保存", "Saved") : say("未保存", "Not saved"))
                if connectedHere, model.unlockSettings.canUnlock {
                    Button(cur.saved ? say("修改密码", "Change Password") : say("保存密码", "Save Password")) { model.unlockSheet = true }
                }
            } footer: {
                if !connectedHere {
                    Text(say("请先连接该电脑再保存或修改密码（密码需在远端电脑上加密存储）。",
                             "Connect to this computer first to save or change its password (stored encrypted on the computer)."))
                } else {
                    Text(say("密码加密存储于远端电脑，本机仅保存解密密钥。",
                             "Encrypted on the computer; this device only stores the decryption key."))
                }
            }
            if cur.saved {
                Section {
                    Toggle(say("锁屏时自动解锁", "Auto-unlock when locked"), isOn: $auto)
                        .onChange(of: auto) { _, v in model.setAutoUnlock(v, for: cur.id) }
                    Button(say("删除保存的密码", "Delete Saved Password"), role: .destructive) { confirmForget = true }
                }
            }
        }
        .navigationTitle(cur.name)
        .navigationBarTitleDisplayMode(.inline)
        .onAppear { auto = cur.auto }
        .onChange(of: model.unlockRevision) { _, _ in auto = current.auto }
        .alert(say("删除开机密码？", "Delete Saved Password?"), isPresented: $confirmForget) {
            Button(say("取消", "Cancel"), role: .cancel) {}
            Button(say("删除", "Delete"), role: .destructive) {
                model.forgetUnlock(for: cur.id)
                dismiss()
            }
        } message: {
            Text(say("删除后将无法自动解锁该电脑。", "This computer won’t unlock automatically anymore."))
        }
    }
}
