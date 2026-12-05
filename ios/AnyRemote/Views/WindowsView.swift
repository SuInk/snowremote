import SwiftUI

/// The connected computer's windows, as cards with a still of each. The top bar holds the computer
/// (it opens the 电脑 panel), the whole desktop, and, only when something needs doing, a small
/// status button (locked, missing permissions, resized windows); the cards get the rest.
struct WindowsView: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        NavigationStack {
            Group {
                if let snap = model.snapshot, model.connection.phase == .connected {
                    WindowGrid(snapshot: snap)
                        .refreshable {
                            model.refreshState()
                            model.requestThumbnails(force: true)
                            try? await Task.sleep(for: .milliseconds(500))
                        }
                        .task {
                            // Fresh stills while the page is in view (not under a remote window).
                            while !Task.isCancelled {
                                if model.streaming == nil { model.requestThumbnails() }
                                try? await Task.sleep(for: .seconds(15))
                            }
                        }
                } else {
                    // No computer picked: the computers, one tap from their windows.
                    ComputerList(embedded: true)
                }
            }
            .navigationTitle("窗口")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if let snap = model.snapshot, model.connection.phase == .connected {
                    // The computer is the page's title: one line on top, the cards get the rest.
                    ToolbarItem(placement: .principal) { ComputerCapsule(host: snap.host) }
                    if HostStatusMenu.needed(snap.host) {
                        ToolbarItem(placement: .topBarTrailing) { HostStatusMenu(host: snap.host) }
                    }
                    if !snap.displays.isEmpty {
                        ToolbarItem(placement: .topBarTrailing) { DesktopButton(displays: snap.displays) }
                    }
                }
            }
        }
    }
}

private struct WindowGrid: View {
    @EnvironmentObject private var model: AppModel
    let snapshot: StateSnapshot

    private let columns = [GridItem(.flexible(), spacing: 12), GridItem(.flexible(), spacing: 12)]

    var body: some View {
        let ai = cards(snapshot.apps.filter(\.isAICoding))
        let others = cards(snapshot.apps.filter { !$0.isAICoding && $0.category != "terminal" })
        let agents = snapshot.sessions.filter { $0.running && $0.aiStatus != nil }
        // AI apps on the computer that aren't open: one menu, not a card each.
        let idle = snapshot.apps.filter { $0.isAICoding && $0.windows.isEmpty && ($0.installedGUI || $0.installedCLI) }
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 22) {
                if PermissionBanner.needed(snapshot.host) {
                    PermissionBanner(host: snapshot.host)
                }
                if !ai.isEmpty || !agents.isEmpty || !idle.isEmpty {
                    section("AI 编程", trailing: idle.isEmpty ? nil : AnyView(LaunchAIMenu(apps: idle))) {
                        ForEach(ai) { WindowCard(card: $0) }
                        ForEach(agents) { TerminalAgentCard(session: $0) }
                    }
                }
                if !others.isEmpty {
                    section("其他窗口") {
                        ForEach(others) { WindowCard(card: $0) }
                    }
                }
                if ai.isEmpty && others.isEmpty && agents.isEmpty {
                    ContentUnavailableView {
                        Label("电脑上没有打开的窗口", systemImage: "macwindow")
                    } actions: {
                        if let d = snapshot.displays.first(where: \.main) ?? snapshot.displays.first {
                            Button("看整个桌面") { model.streaming = .desktop(d) }
                                .glassProminentButtonStyle()
                        }
                        if !idle.isEmpty { LaunchAIMenu(apps: idle) }
                    }
                    .padding(.top, 80)
                }
            }
            .padding(.horizontal, 16)
            .padding(.top, 8)
            .padding(.bottom, 24)
        }
    }

    private func section<Content: View>(_ title: String, trailing: AnyView? = nil, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text(title).font(.subheadline.weight(.semibold)).foregroundStyle(Color.secondary)
                Spacer()
                if let trailing { trailing.font(.subheadline) }
            }
            .padding(.horizontal, 4)
            LazyVGrid(columns: columns, spacing: 16) { content() }
        }
    }

    private func cards(_ apps: [AppEntry]) -> [WindowCardModel] {
        apps.flatMap { app in app.windows.enumerated().map { WindowCardModel(app: app, window: $0.element, index: $0.offset) } }
    }
}

private struct WindowCardModel: Identifiable {
    let app: AppEntry
    let window: WindowInfo
    let index: Int

    var id: UInt32 { window.windowID }

    /// The window's own title when it says more than the app's name.
    var subtitle: String {
        var sub = window.title == app.name ? "" : window.title
        if sub.isEmpty, app.windows.count > 1 { sub = "窗口 \(index + 1)" }
        return sub
    }
}

/// One window: its last still, the app, and what an AI app is doing; tapping opens it.
private struct WindowCard: View {
    @EnvironmentObject private var model: AppModel
    let card: WindowCardModel

    var body: some View {
        let w = card.window
        Button {
            model.streaming = StreamTarget(app: card.app, window: w)
        } label: {
            VStack(alignment: .leading, spacing: 8) {
                Thumbnail(image: model.thumbnails[w.windowID], dimmed: w.minimized) {
                    AppIconView(app: card.app, size: 36)
                }
                .overlay(alignment: .topTrailing) {
                    if let st = model.status(of: w) {
                        AIStatusBadge(status: st)
                            .background(.regularMaterial, in: Capsule())
                            .padding(6)
                    }
                }
                .overlay(alignment: .bottomLeading) {
                    if w.minimized {
                        Text("已最小化")
                            .font(.caption2.weight(.semibold))
                            .padding(.horizontal, 7).padding(.vertical, 3)
                            .background(.regularMaterial, in: Capsule())
                            .padding(6)
                    }
                }
                HStack(spacing: 6) {
                    AppIconView(app: card.app, size: 18)
                    Text(card.app.name).font(.subheadline.weight(.semibold)).lineLimit(1)
                }
                .foregroundStyle(Color.primary)
                if !card.subtitle.isEmpty {
                    Text(card.subtitle).font(.caption).foregroundStyle(Color.secondary).lineLimit(1)
                        .padding(.top, -5)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .contextMenu {
            Button { model.focus(w) } label: { Label("在电脑上置于最前", systemImage: "macwindow.on.rectangle") }
            if w.resized {
                Button { model.restore(w) } label: { Label("还原窗口尺寸", systemImage: "arrow.uturn.backward") }
            }
            Menu {
                ForEach([(1280.0, 800.0), (1440, 900), (1680, 1050), (1920, 1080)], id: \.0) { size in
                    Button("\(Int(size.0)) × \(Int(size.1))") { model.resize(w, width: size.0, height: size.1) }
                }
            } label: {
                Label("调整窗口尺寸", systemImage: "arrow.up.left.and.arrow.down.right")
            }
            if card.app.installedCLI && card.app.category != "terminal" {
                Button { model.createTerminal(preset: card.app.id, title: card.app.name) } label: {
                    Label("在终端里打开 \(card.app.name)", systemImage: "apple.terminal")
                }
            }
            Divider()
            Button {
                UIPasteboard.general.string = "\(card.app.name) — \(w.title) (\(Int(w.bounds.width))×\(Int(w.bounds.height)))"
            } label: {
                Label("拷贝窗口标题", systemImage: "doc.on.doc")
            }
        }
        .accessibilityLabel([card.app.name, card.subtitle, model.status(of: w)?.text ?? ""].filter { !$0.isEmpty }.joined(separator: "，"))
    }
}

/// A window's still, filling a 16:10 frame; until one arrives, a placeholder.
private struct Thumbnail<Placeholder: View>: View {
    let image: UIImage?
    var dimmed = false
    @ViewBuilder var placeholder: Placeholder

    var body: some View {
        Color(uiColor: .secondarySystemFill)
            .aspectRatio(16 / 10, contentMode: .fit)
            .overlay {
                if let image {
                    Image(uiImage: image)
                        .resizable()
                        .scaledToFill()
                        .opacity(dimmed ? 0.45 : 1)
                } else {
                    placeholder
                }
            }
            .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
            .overlay {
                RoundedRectangle(cornerRadius: 14, style: .continuous)
                    .strokeBorder(Color(uiColor: .separator).opacity(0.5), lineWidth: 0.5)
            }
            .animation(.easeOut(duration: 0.2), value: image)
    }
}

/// A rounded square with the app's initial, standing in for its icon.
struct AppMonogram: View {
    let name: String

    var body: some View {
        let letter = String(name.trimmingCharacters(in: .whitespaces).prefix(1)).uppercased()
        let hue = Double(name.unicodeScalars.reduce(0) { ($0 &* 31 &+ Int($1.value)) % 360 }) / 360 // stable across launches
        RoundedRectangle(cornerRadius: 9, style: .continuous)
            .fill(Color(hue: hue, saturation: 0.25, brightness: 0.95))
            .frame(width: 38, height: 38)
            .overlay(
                Text(letter.isEmpty ? "?" : letter)
                    .font(.system(size: 17, weight: .bold, design: .rounded))
                    .foregroundStyle(Color(hue: hue, saturation: 0.8, brightness: 0.6))
            )
    }
}

/// Shown on the windows and terminals tabs before a computer is connected.
struct NotConnectedView: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        ContentUnavailableView {
            Label(model.connection.phase == .connecting ? "正在连接…" : "还没连接电脑", systemImage: "laptopcomputer")
        } description: {
            Text("选一台电脑，或者扫电脑上的二维码。")
        } actions: {
            Button("选择电脑") { model.showComputers = true }
                .glassProminentButtonStyle()
        }
    }
}

/// The app's icon from the computer, or its initial until the icon arrives.
struct AppIconView: View {
    @EnvironmentObject private var model: AppModel
    let app: AppEntry
    var size: CGFloat = 40

    var body: some View {
        if let img = model.icons[app.id] {
            Image(uiImage: img)
                .resizable()
                .interpolation(.high)
                .frame(width: size, height: size)
        } else {
            AppMonogram(name: app.name)
                .frame(width: size, height: size)
        }
    }
}

/// What the computer needs before its windows can be used, as one small button in the top bar:
/// a lock to unlock it, a shield for missing permissions, a phone shape for resized windows.
private struct HostStatusMenu: View {
    @EnvironmentObject private var model: AppModel
    let host: HostInfo

    static func needed(_ host: HostInfo) -> Bool {
        host.screenLocked || host.resizedWindows > 0
    }

    var body: some View {
        let working = model.unlockStatus?.phase == .working
        Menu {
            if host.screenLocked {
                Section(lockText) {
                    if host.canUnlock {
                        Button { model.unlockNow() } label: {
                            Label(model.unlockSettings.saved ? "解锁" : "输入密码解锁", systemImage: "lock.open")
                        }
                        .disabled(working)
                        if model.unlockSettings.saved {
                            Button { model.unlockSheet = true } label: { Label("换个密码", systemImage: "key") }
                        }
                    }
                }
            }
            if host.resizedWindows > 0 {
                Button { model.restore(nil) } label: {
                    Label("还原 \(host.resizedWindows) 个调成手机尺寸的窗口", systemImage: "arrow.uturn.backward")
                }
            }
        } label: {
            Image(systemName: icon)
                .foregroundStyle(.orange)
                .symbolEffect(.pulse, isActive: working)
        }
        .accessibilityLabel(host.screenLocked ? "电脑已锁屏" : "电脑状态")
    }

    private var icon: String {
        if host.screenLocked { return "lock.fill" }
        return "rectangle.portrait.arrowtriangle.2.inward"
    }

    private var lockText: String {
        if let s = model.unlockStatus, s.phase != .done, !s.message.isEmpty { return s.message }
        return model.unlockSettings.auto ? "电脑已锁屏 · 已开启自动解锁" : "电脑已锁屏"
    }
}

/// The computer is missing a permission: what stops working, and where to turn it on. A card atop
/// the windows, not an icon in the corner, since without it the phone can't do its job.
struct PermissionBanner: View {
    let host: HostInfo
    var compact = false

    static func needed(_ host: HostInfo) -> Bool {
        host.hasGUI && (!host.screenRecordingGranted || !host.accessibilityGranted)
    }

    private var lines: [(String, String)] {
        var l: [(String, String)] = []
        if !host.screenRecordingGranted { l.append(("屏幕录制", "看不到窗口画面和缩略图")) }
        if !host.accessibilityGranted { l.append(("辅助功能", "点击、打字、竖屏重排都用不了")) }
        return l
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Label {
                Text("\(host.hostname) 缺少权限").font(.subheadline.weight(.semibold))
            } icon: {
                Image(systemName: "exclamationmark.shield.fill").foregroundStyle(.orange)
            }
            ForEach(lines, id: \.0) { name, effect in
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Text(name).font(.subheadline.weight(.medium))
                    Text(effect).font(.subheadline).foregroundStyle(.secondary)
                }
            }
            if !compact {
                Text("在电脑上打开「系统设置 › 隐私与安全性」，在对应的项目里打开 AnyRemote；已经打开的，先关掉再重新打开。")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.orange.opacity(0.12), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 16, style: .continuous).stroke(Color.orange.opacity(0.35), lineWidth: 1))
    }
}

/// The AI apps on the computer that aren't open, to start one: on the computer, or in a terminal.
private struct LaunchAIMenu: View {
    @EnvironmentObject private var model: AppModel
    let apps: [AppEntry]

    var body: some View {
        Menu {
            ForEach(apps) { app in
                if app.installedGUI {
                    Button { model.launchApp(app) } label: { Label(app.name, systemImage: "play") }
                } else {
                    Button { model.createTerminal(preset: app.id, title: app.name) } label: {
                        Label("\(app.name)（终端）", systemImage: "apple.terminal")
                    }
                }
            }
        } label: {
            Label("打开", systemImage: "plus")
        }
    }
}

/// An AI agent running in one of the computer's terminals (Claude Code, Codex…), and what it's
/// doing; tapping opens the terminal.
private struct TerminalAgentCard: View {
    @EnvironmentObject private var model: AppModel
    let session: TermSession

    var body: some View {
        Button {
            model.terminalPath = [session]
            model.tab = .terminals
        } label: {
            VStack(alignment: .leading, spacing: 8) {
                Thumbnail(image: nil) {
                    Image(systemName: "apple.terminal.fill").font(.system(size: 30)).foregroundStyle(Color.secondary)
                }
                .overlay(alignment: .topTrailing) {
                    if let st = model.status(of: session) {
                        AIStatusBadge(status: st)
                            .background(.regularMaterial, in: Capsule())
                            .padding(6)
                    }
                }
                HStack(spacing: 6) {
                    Image(systemName: "apple.terminal").font(.footnote).frame(width: 18, height: 18)
                    Text(session.title.isEmpty ? "终端" : session.title).font(.subheadline.weight(.semibold)).lineLimit(1)
                }
                .foregroundStyle(Color.primary)
                Text(session.clients > 1 ? "终端 · \(session.clients) 台设备在用" : "终端")
                    .font(.caption).foregroundStyle(Color.secondary).lineLimit(1)
                    .padding(.top, -5)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

/// What an AI app is doing: working, waiting for a yes/no, or waiting for the next message.
/// Always the same size (same-length words, a dot rather than a spinner), so a change of state
/// only changes its colour and word, never the row's layout.
struct AIStatusBadge: View {
    let status: AIStatus
    @State private var pulse = false

    var body: some View {
        HStack(spacing: 5) {
            Circle()
                .fill(status.color)
                .frame(width: 7, height: 7)
                .opacity(status == .working && pulse ? 0.25 : 1)
                .animation(status == .working ? .easeInOut(duration: 0.7).repeatForever(autoreverses: true) : .default, value: pulse)
            Text(status.text)
                .font(.caption.weight(.semibold))
                .monospacedDigit()
        }
        .foregroundStyle(status.color)
        .frame(width: 62, height: 22)
        .background(status.color.opacity(0.12), in: Capsule())
        .animation(.easeInOut(duration: 0.2), value: status)
        .onAppear { pulse = true }
    }
}

/// The whole screen (menu bar and Dock included), as a button in the top bar; a menu when there are
/// several displays.
private struct DesktopButton: View {
    @EnvironmentObject private var model: AppModel
    let displays: [DisplayInfo]

    var body: some View {
        if displays.count == 1, let d = displays.first {
            Button { model.streaming = .desktop(d) } label: { Image(systemName: "desktopcomputer") }
                .accessibilityLabel("整个桌面")
        } else {
            Menu {
                ForEach(displays) { d in
                    Button { model.streaming = .desktop(d) } label: {
                        Label(d.main ? "\(d.name)（主显示器）" : d.name, systemImage: "display")
                    }
                }
            } label: {
                Image(systemName: "display.2")
            }
            .accessibilityLabel("整个桌面")
        }
    }
}
