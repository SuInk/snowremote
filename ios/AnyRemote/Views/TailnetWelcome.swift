import SwiftUI

/// The first screen, while the built-in Tailscale node isn't on a tailnet: sign in to Tailscale (or a
/// Headscale server) and the computers on the same account show up by themselves.
struct TailnetWelcome: View {
    @EnvironmentObject private var model: AppModel
    @State private var tapped = false
    @State private var editingControl = false
    @State private var controlDraft = ""

    var body: some View {
        let st = model.tailnet
        ScrollView {
            VStack(spacing: 0) {
                ZStack {
                    RoundedRectangle(cornerRadius: 22, style: .continuous)
                        .fill(Color(red: 0.07, green: 0.07, blue: 0.08))
                    Image("LaunchLogo").resizable().scaledToFit()
                }
                .overlay(RoundedRectangle(cornerRadius: 22, style: .continuous).strokeBorder(Color.white.opacity(0.1), lineWidth: 0.5))
                .frame(width: 92, height: 92)
                .accessibilityHidden(true)
                .padding(.top, 56)

                Text("AnyRemote")
                    .font(.largeTitle.weight(.bold))
                    .padding(.top, 20)
                Text("登录 Tailscale 后，同一账号里的电脑会自动出现，不用配对")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .padding(.top, 10)

                Button {
                    tapped = true
                    model.tailnetLogin()
                } label: {
                    Group {
                        if tapped, st.state == "starting" || st.state == "off" {
                            ProgressView().tint(.white)
                        } else {
                            Text("登录 Tailscale").font(.headline)
                        }
                    }
                    .frame(maxWidth: .infinity, minHeight: 44)
                }
                .glassProminentButtonStyle()
                .buttonBorderShape(.roundedRectangle(radius: 14))
                .padding(.top, 40)

                if st.state == "error" {
                    Text(st.error ?? "Tailscale 启动失败")
                        .font(.footnote)
                        .foregroundStyle(.red)
                        .multilineTextAlignment(.center)
                        .padding(.top, 12)
                }

                Button {
                    controlDraft = model.tailnetControlURL
                    editingControl = true
                } label: {
                    Text(model.tailnetControlURL.isEmpty ? "使用自建服务器（Headscale）" : "自建服务器：\(model.tailnetControlURL)")
                        .font(.footnote)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
                .padding(.top, 20)
            }
            .padding(.horizontal, 24)
            .frame(maxWidth: 480)
            .frame(maxWidth: .infinity)
        }
        .background(Color(.systemGroupedBackground))
        .alert("自建服务器", isPresented: $editingControl) {
            TextField("https://headscale.example.com", text: $controlDraft)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .keyboardType(.URL)
            Button("取消", role: .cancel) {}
            Button("保存") { model.setTailnetControl(controlDraft) }
        } message: {
            Text("填你的 Headscale 地址，再点「登录 Tailscale」；留空用 Tailscale 官方。")
        }
    }
}
