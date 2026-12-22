import SwiftUI

// Switching between computers from wherever you are: the connected computer as a glass capsule atop
// the 窗口 and 终端 lists, which opens the 电脑 panel, and the window menu inside a remote window.

/// The connected computer and how it is reached.
/// Tapping it opens the 电脑 panel; holding it offers to disconnect.
struct ComputerCapsule: View {
    @EnvironmentObject private var model: AppModel
    let host: HostInfo
    @State private var confirming: PowerAction?

    var body: some View {
        Button { model.showComputers = true } label: {
                HStack(spacing: 7) {
                    Image(systemName: "laptopcomputer").foregroundStyle(.tint)
                    Text(host.hostname).fontWeight(.semibold).foregroundStyle(Color.primary).lineLimit(1)
                    Text("·").foregroundStyle(.tertiary)
                    Circle().fill(.green).frame(width: 7, height: 7)
                    Text(model.route()).foregroundStyle(Color.secondary).lineLimit(1)
                    Image(systemName: "chevron.down").font(.caption2.weight(.bold)).foregroundStyle(Color.secondary)
                }
                .font(.subheadline)
                .padding(.horizontal, 12)
                .frame(height: 34)
            }
        .buttonStyle(.plain)
        .contextMenu {
            ChatButton(model: model)
            Button { model.filesSheet = true } label: { Label("电脑文件", systemImage: "folder") }
            Button { model.portForwardSheet = true } label: { Label("端口转发", systemImage: "arrow.left.arrow.right") }
            PowerMenu(host: host, confirming: $confirming)
            Button(role: .destructive) { model.disconnect() } label: { Label("断开连接", systemImage: "xmark.circle") }
        }
        .powerConfirmation($confirming, host: host.hostname, model: model)
        .accessibilityLabel("\(host.hostname)，\(model.route())，换电脑")
    }
}
