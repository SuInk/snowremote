import SwiftUI

// Switching between computers from wherever you are: the connected computer as a glass capsule atop
// the 窗口 and 终端 lists, which opens the 电脑 panel, and the window menu inside a remote window.

/// The connected computer, how it is reached, and a dot when a new computer nearby wants pairing.
/// Tapping it opens the 电脑 panel; holding it offers to disconnect.
struct ComputerCapsule: View {
    @EnvironmentObject private var model: AppModel
    let host: HostInfo

    var body: some View {
        let newNearby = model.otherComputers.contains { $0.saved == nil && !$0.onAccount && $0.reach != .offline }
        HStack {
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
                .overlay(alignment: .topTrailing) {
                    if newNearby {
                        Circle().fill(.blue).frame(width: 9, height: 9).offset(x: 2, y: -1)
                    }
                }
            }
            .buttonStyle(.plain)
            .glassCapsule()
            .contextMenu {
                Button(role: .destructive) { model.disconnect() } label: { Label("断开连接", systemImage: "xmark.circle") }
            }
            .accessibilityLabel("\(host.hostname)，\(model.route())，换电脑")
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 6)
    }
}
