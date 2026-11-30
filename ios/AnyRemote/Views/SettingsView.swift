import SwiftUI

/// 设置: who is signed in, the computers this phone knows, how windows show, and about.
struct MeView: View {
    @EnvironmentObject private var model: AppModel
    @EnvironmentObject private var uu: UURemoteService
    @AppStorage("portraitMode") private var portraitMode = PortraitMode.columns.rawValue
    @AppStorage("streamQuality") private var streamQuality = StreamQuality.auto.rawValue
    @AppStorage("fullChroma") private var fullChroma = false

    var body: some View {
        NavigationStack {
            List {
                Section {
                    NavigationLink {
                        AccountView()
                    } label: {
                        HStack(spacing: 14) {
                            ZStack {
                                Circle().fill(Color.accentColor.gradient)
                                if model.signedIn, let first = model.accountUser.first {
                                    Text(String(first).uppercased())
                                        .font(.title2.weight(.semibold))
                                        .foregroundStyle(.white)
                                } else {
                                    Image(systemName: "person.fill")
                                        .font(.title2)
                                        .foregroundStyle(.white)
                                }
                            }
                            .frame(width: 56, height: 56)
                            VStack(alignment: .leading, spacing: 3) {
                                Text(model.signedIn ? model.accountUser : "登录账号")
                                    .font(.title3.weight(.semibold))
                                Text(model.signedIn ? (URL(string: model.accountGateway)?.host() ?? model.accountGateway) : "同一账号的电脑不用配对码，异地也能连")
                                    .font(.subheadline)
                                    .foregroundStyle(Color.secondary)
                                    .lineLimit(2)
                            }
                        }
                        .padding(.vertical, 6)
                    }
                }

                Section {
                    NavigationLink {
                        SavedComputersView()
                    } label: {
                        LabeledContent {
                            Text("\(model.saved.count) 台")
                        } label: {
                            Label("连过的电脑", systemImage: "laptopcomputer")
                        }
                    }
                    if model.signedIn, let devices = model.account?.devices {
                        LabeledContent {
                            Text("\(devices.filter { !$0.isSelf }.count) 台")
                        } label: {
                            Label("账号里的设备", systemImage: "person.2")
                        }
                    }
                } header: {
                    Text("电脑")
                }

                UUAccountSection(account: uu.account)

                UnlockSettingsSection()

                Section {
                    Picker(selection: $portraitMode) {
                        ForEach(PortraitMode.allCases) { m in Text(m.title).tag(m.rawValue) }
                    } label: {
                        Label("默认显示方式", systemImage: "rectangle.portrait")
                    }
                    Picker(selection: $streamQuality) {
                        ForEach(StreamQuality.allCases) { q in Text(q.title).tag(q.rawValue) }
                    } label: {
                        Label("画质", systemImage: "sparkles.tv")
                    }
                    Toggle(isOn: $fullChroma) {
                        Label("彩色文字更清晰", systemImage: "paintpalette")
                    }
                } header: {
                    Text("远程画面")
                } footer: {
                    Text((PortraitMode(rawValue: portraitMode) ?? .columns).detail + "。打开窗口后也可以在右上角随时切换。「彩色文字更清晰」保留完整的颜色细节，代码高亮等彩色小字不发虚，多用一些流量；手机解不了时会自动换回普通画面。")
                }

                Section {
                    LabeledContent("版本", value: Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "")
                    LabeledContent("本机 ID") {
                        Text(String(model.deviceID.prefix(16)))
                            .font(.system(.body, design: .monospaced))
                            .textSelection(.enabled)
                    }
                } header: {
                    Text("关于")
                } footer: {
                    Text("手机和电脑之间全程端到端加密，经网关连接时网关也看不到内容。")
                }
            }
            .navigationTitle("设置")
        }
    }
}

/// The computers this phone connected to, which it reconnects to without a pairing code.
private struct SavedComputersView: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        List {
            Section {
                ForEach(model.saved.sorted { $0.lastConnected > $1.lastConnected }) { s in
                    VStack(alignment: .leading, spacing: 3) {
                        Text(s.name)
                        Text("上次连接 " + s.lastConnected.formatted(.relative(presentation: .named)))
                            .font(.subheadline)
                            .foregroundStyle(Color.secondary)
                    }
                    .swipeActions {
                        Button("忘记", role: .destructive) {
                            model.forget(Computer(id: s.hostID, name: s.name, reach: .offline, onAccount: false, saved: s))
                        }
                    }
                }
            } footer: {
                Text("左滑可以忘记一台电脑。忘记后再连接它要重新输入配对码。")
            }
        }
        .overlay {
            if model.saved.isEmpty {
                ContentUnavailableView("还没有连过电脑", systemImage: "laptopcomputer")
            }
        }
        .navigationTitle("连过的电脑")
    }
}

struct AccountView: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        Group {
            if model.signedIn {
                SignedInView()
            } else {
                SignInForm()
            }
        }
        .navigationTitle("账号")
        .navigationBarTitleDisplayMode(.inline)
    }
}

private struct SignedInView: View {
    @EnvironmentObject private var model: AppModel
    @State private var confirmSignOut = false

    var body: some View {
        Form {
            Section {
                LabeledContent("用户名", value: model.accountUser)
                LabeledContent("网关", value: URL(string: model.accountGateway)?.host() ?? model.accountGateway)
            } footer: {
                Text("登录同一账号的电脑，这台手机直接就能连，不用配对码；不在同一网络时自动经网关连接。")
            }

            Section {
                if let devices = model.account?.devices {
                    ForEach(devices) { d in
                        HStack(spacing: 12) {
                            Image(systemName: d.isPhone ? "iphone" : "laptopcomputer")
                                .foregroundStyle(d.online || d.isSelf ? Color.accentColor : Color.secondary)
                                .frame(width: 28)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(d.deviceName.isEmpty ? "设备" : d.deviceName)
                                Text(d.isSelf ? "本机" : (d.online ? "在线" : "离线"))
                                    .font(.subheadline)
                                    .foregroundStyle(.secondary)
                            }
                        }
                        .swipeActions {
                            if !d.isSelf {
                                Button("移除", role: .destructive) { model.removeFromAccount(d) }
                            }
                        }
                    }
                } else if model.accountLoading {
                    ProgressView()
                }
            } header: {
                Text("设备")
            } footer: {
                if let err = model.accountError { Text(err).foregroundStyle(.red) }
            }

            Section {
                Button("退出登录", role: .destructive) { confirmSignOut = true }
            }
        }
        .refreshable { model.refreshAccount() }
        .onAppear { model.refreshAccount() }
        .confirmationDialog("退出登录后，同一账号的电脑需要重新用配对码连接。", isPresented: $confirmSignOut, titleVisibility: .visible) {
            Button("退出登录", role: .destructive) { model.signOut() }
        }
    }
}

private struct SignInForm: View {
    @EnvironmentObject private var model: AppModel
    @State private var gateway = ""
    @State private var username = ""
    @State private var password = ""
    @State private var signUp = false
    @State private var busy = false
    @State private var error: String?

    var body: some View {
        Form {
            Section {
                Picker("", selection: $signUp) {
                    Text("登录").tag(false)
                    Text("注册").tag(true)
                }
                .pickerStyle(.segmented)
                .listRowBackground(Color.clear)
                .listRowInsets(EdgeInsets())
            }

            Section {
                TextField("wss://relay.example.dev", text: $gateway)
                    .keyboardType(.URL)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
            } header: {
                Text("网关地址")
            }

            Section {
                TextField("用户名", text: $username)
                    .textContentType(.username)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                SecureField(signUp ? "密码（至少 8 位）" : "密码", text: $password)
                    .textContentType(signUp ? .newPassword : .password)
            } footer: {
                if let error {
                    Text(error).foregroundStyle(.red)
                } else if let err = model.accountError {
                    Text(err).foregroundStyle(.red)
                } else {
                    Text("同一账号的电脑和手机互相信任，连接时不用配对码。")
                }
            }

            Section {
                Button {
                    submit()
                } label: {
                    Group {
                        if busy { ProgressView().tint(.white) } else { Text(signUp ? "注册并登录" : "登录").font(.headline) }
                    }
                    .frame(maxWidth: .infinity, minHeight: 36)
                }
                .glassProminentButtonStyle()
                .buttonBorderShape(.capsule)
                .disabled(busy || gateway.isEmpty || username.isEmpty || password.isEmpty)
                .listRowBackground(Color.clear)
                .listRowInsets(EdgeInsets())
            }
        }
        .onAppear {
            if gateway.isEmpty { gateway = model.accountGateway }
            if username.isEmpty { username = model.accountUser }
        }
    }

    private func submit() {
        busy = true
        error = nil
        Task {
            error = await model.signIn(gateway: gateway, username: username, password: password, signUp: signUp)
            busy = false
            if error == nil { password = "" }
        }
    }
}
