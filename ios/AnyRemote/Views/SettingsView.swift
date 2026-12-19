import SwiftUI

/// 设置: Tailscale first (how computers are found and reached), unlocking, 通用 (how windows show),
/// and 关于 last.
struct MeView: View {
    @EnvironmentObject private var model: AppModel
    @AppStorage("portraitMode") private var portraitMode = PortraitMode.columns.rawValue
    @AppStorage("streamQuality") private var streamQuality = StreamQuality.auto.rawValue
    @State private var wgEditing = false
    @State private var wgDraft = ""

    static let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""

    var body: some View {
        NavigationStack {
            List {
                TailnetSection()

                WireGuardSection(editing: $wgEditing, draft: $wgDraft)

                UnlockSettingsSection()

                Section {
                    NavigationLink {
                        SSHCredentialsView(core: model.core)
                    } label: {
                        Label("SSH 凭证", systemImage: "key")
                    }
                } footer: {
                    Text("登录服务器用的密钥、记住的密码和信任的服务器。")
                }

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
                } header: {
                    Text("通用")
                } footer: {
                    Text("连上电脑后，也能在窗口右上角切换。")
                }

                Section {
                    NavigationLink {
                        AboutView()
                    } label: {
                        Label("关于 AnyRemote", systemImage: "info.circle")
                    }
                    LabeledContent("版本", value: Self.version)
                }
            }
            .navigationTitle("设置")
            .sheet(isPresented: $wgEditing) {
                WireGuardEditor(text: $wgDraft)
            }
        }
    }
}

/// 设置 › 关于: the version, this phone's ID, and how the connection is kept private.
struct AboutView: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        List {
            Section {
                VStack(spacing: 8) {
                    Image(systemName: "laptopcomputer.and.iphone")
                        .font(.system(size: 44))
                        .foregroundStyle(Color.accentColor)
                    Text("AnyRemote").font(.title2.weight(.semibold))
                    Text("版本 \(MeView.version)").font(.subheadline).foregroundStyle(Color.secondary)
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, 12)
            }
            Section {
                LabeledContent("本机 ID") {
                    Text(String(model.deviceID.prefix(16)))
                        .font(.system(.body, design: .monospaced))
                        .textSelection(.enabled)
                }
            } footer: {
                Text("手机和电脑之间全程端到端加密，经 Tailscale 中继时中继也看不到内容。")
            }
        }
        .navigationTitle("关于")
        .navigationBarTitleDisplayMode(.inline)
    }
}
