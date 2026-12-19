import SwiftUI

/// 设置: four rows — 账号, 网络, 凭证, 通用 — with the details one level down, and the version in
/// small print at the bottom.
struct MeView: View {
    @EnvironmentObject private var model: AppModel
    @State private var wgEditing = false
    @State private var wgDraft = ""

    static let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""

    var body: some View {
        NavigationStack {
            List {
                Section {
                    NavigationLink {
                        AccountSettingsView()
                    } label: {
                        LabeledContent {
                            Text(accountStatus)
                        } label: {
                            Label("账号", systemImage: "person.crop.circle")
                        }
                    }
                    NavigationLink {
                        NetworkSettingsView(wgEditing: $wgEditing, wgDraft: $wgDraft)
                    } label: {
                        LabeledContent {
                            Text(networkStatus)
                        } label: {
                            Label("网络", systemImage: "network")
                        }
                    }
                    NavigationLink {
                        SSHCredentialsView(core: model.core)
                    } label: {
                        Label("凭证", systemImage: "key")
                    }
                    NavigationLink {
                        GeneralSettingsView()
                    } label: {
                        Label("通用", systemImage: "gearshape")
                    }
                } footer: {
                    Text("AnyRemote \(Self.version)")
                        .frame(maxWidth: .infinity)
                        .padding(.top, 24)
                }
            }
            .navigationTitle("设置")
            .sheet(isPresented: $wgEditing) {
                WireGuardEditor(text: $wgDraft)
            }
        }
    }

    private var accountStatus: String {
        model.tailnet.running ? "Tailscale 已登录" : "未登录"
    }

    private var networkStatus: String {
        let wg = model.wireguard
        let ts = model.tailnet.running
        if wg.running {
            let ip = wg.addresses?.first.map { String($0.split(separator: "/").first ?? "") } ?? ""
            return ts ? "Tailscale · WireGuard" : "WireGuard · \(ip)"
        }
        return ts ? "Tailscale 已连上" : "仅局域网"
    }
}

/// 设置 › 账号: the Tailscale sign-in and its control server. (The AnyRemote account goes here too.)
struct AccountSettingsView: View {
    var body: some View {
        List {
            TailnetSection(part: .account)
        }
        .navigationTitle("账号")
        .navigationBarTitleDisplayMode(.inline)
    }
}

/// 设置 › 网络: the built-in Tailscale and WireGuard networks.
struct NetworkSettingsView: View {
    @Binding var wgEditing: Bool
    @Binding var wgDraft: String

    var body: some View {
        List {
            TailnetSection(part: .network)
            WireGuardSection(editing: $wgEditing, draft: $wgDraft)
        }
        .navigationTitle("网络")
        .navigationBarTitleDisplayMode(.inline)
    }
}

/// 设置 › 通用: how windows show, the picture quality, and 关于.
struct GeneralSettingsView: View {
    @AppStorage("portraitMode") private var portraitMode = PortraitMode.columns.rawValue
    @AppStorage("streamQuality") private var streamQuality = StreamQuality.auto.rawValue

    var body: some View {
        List {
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
            } footer: {
                Text("连上电脑后，也能在窗口右上角切换。")
            }
            Section {
                NavigationLink {
                    AboutView()
                } label: {
                    Label("关于 AnyRemote", systemImage: "info.circle")
                }
            }
        }
        .navigationTitle("通用")
        .navigationBarTitleDisplayMode(.inline)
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
