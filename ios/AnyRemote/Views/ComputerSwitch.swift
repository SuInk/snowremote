import SwiftUI

// Switching between computers from wherever you are: a strip of computers atop the 窗口 and 终端
// lists, the computer's name in the top bar as a menu, and the window menu inside a remote window.

/// The computers to switch to, one tap each: the connected one first and marked, then the ones that
/// answer, then the remembered ones. Hidden when there's only the one.
struct ComputerStrip: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        let others = model.otherComputers.sorted { a, b in
            (a.reach == .offline ? 1 : 0, a.name) < (b.reach == .offline ? 1 : 0, b.name)
        }
        if !others.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    chip(name: model.connection.host.hostname, dot: .green, current: true) {}
                    ForEach(others) { c in
                        chip(name: c.name, dot: c.reach == .offline ? Color(uiColor: .systemGray3) : c.reach.color, current: false) {
                            model.switchTo(c)
                        }
                    }
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 6)
            }
            .background(.bar)
        }
    }

    private func chip(name: String, dot: Color, current: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 6) {
                Circle().fill(dot).frame(width: 7, height: 7)
                Text(name).font(.subheadline.weight(current ? .semibold : .regular)).lineLimit(1)
            }
            .padding(.horizontal, 12)
            .frame(height: 32)
            .background(current ? Color.accentColor.opacity(0.15) : Color(uiColor: .secondarySystemFill), in: Capsule())
            .foregroundStyle(current ? Color.accentColor : Color.primary)
        }
        .buttonStyle(.plain)
        .disabled(current)
        .accessibilityLabel(current ? "\(name)，已连接" : "切换到 \(name)")
    }
}

extension Computer.Reach {
    var color: Color {
        switch self {
        case .lan: return .green
        case .tailscale: return .teal
        case .relay: return .purple
        case .uu: return .orange
        case .gateway: return .blue
        case .offline: return Color(uiColor: .systemGray3)
        }
    }
}

struct HostMenu: View {
    @EnvironmentObject private var model: AppModel
    let host: HostInfo

    var body: some View {
        Menu {
            let others = model.otherComputers
            if !others.isEmpty {
                Section("切换到") {
                    ForEach(others) { c in
                        Button { model.switchTo(c) } label: { Label(c.name, systemImage: "laptopcomputer") }
                    }
                }
            }
            Section(model.route()) {
                Button { model.portForwardSheet = true } label: { Label("端口转发", systemImage: "arrow.left.arrow.right") }
                Button { model.tab = .computers } label: { Label("管理电脑", systemImage: "list.bullet") }
            }
            Button(role: .destructive) { model.disconnect() } label: { Label("断开连接", systemImage: "xmark.circle") }
        } label: {
            HStack(spacing: 6) {
                Circle().fill(.green).frame(width: 7, height: 7)
                Text(host.hostname).font(.headline).foregroundStyle(Color.primary).lineLimit(1)
                Image(systemName: "chevron.down").font(.caption.weight(.bold)).foregroundStyle(Color.secondary)
            }
        }
        .accessibilityLabel("\(host.hostname)，\(model.route())")
    }
}

