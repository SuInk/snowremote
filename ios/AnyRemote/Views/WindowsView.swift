import SwiftUI

/// The connected computer's windows. The top bar holds the computer (a menu to switch) and, only when
/// something needs doing, a small status button (locked, missing permissions, resized windows), so
/// the list itself gets the screen.
struct WindowsView: View {
    @EnvironmentObject private var model: AppModel
    @State private var query = ""

    var body: some View {
        NavigationStack {
            Group {
                if let snap = model.snapshot, model.connection.phase == .connected {
                    WindowList(snapshot: snap, query: query)
                        .safeAreaInset(edge: .top, spacing: 0) { ComputerStrip() }
                        .searchable(text: $query, prompt: "搜索应用或窗口")
                        .refreshable {
                            model.refreshState()
                            try? await Task.sleep(for: .milliseconds(500))
                        }
                } else {
                    NotConnectedView()
                }
            }
            .navigationTitle("窗口")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if let snap = model.snapshot, model.connection.phase == .connected {
                    ToolbarItem(placement: .principal) { HostMenu(host: snap.host) }
                    if HostStatusMenu.needed(snap.host) {
                        ToolbarItem(placement: .topBarTrailing) { HostStatusMenu(host: snap.host) }
                    }
                }
            }
        }
    }
}

private struct WindowList: View {
    @EnvironmentObject private var model: AppModel
    let snapshot: StateSnapshot
    let query: String

    var body: some View {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        let ai = rows(snapshot.apps.filter(\.isAICoding), q, includeIdle: true)
        let others = rows(snapshot.apps.filter { !$0.isAICoding && $0.category != "terminal" }, q, includeIdle: false)
        let agents = snapshot.sessions.filter {
            $0.running && $0.aiStatus != nil && (q.isEmpty || $0.title.lowercased().contains(q))
        }
        List {
            if q.isEmpty, !snapshot.displays.isEmpty {
                Section("桌面") {
                    ForEach(snapshot.displays) { d in DesktopRow(display: d, count: snapshot.displays.count) }
                }
            }
            if !ai.isEmpty {
                Section("AI 编程") { ForEach(ai) { WindowRow(row: $0) } }
            }
            if !agents.isEmpty {
                Section("终端里的 AI") { ForEach(agents) { TerminalAgentRow(session: $0) } }
            }
            if !others.isEmpty {
                Section("其他窗口") { ForEach(others) { WindowRow(row: $0) } }
            }
            if ai.isEmpty && others.isEmpty && agents.isEmpty {
                ContentUnavailableView(q.isEmpty ? "电脑上没有打开的窗口" : "没有匹配的应用或窗口", systemImage: "macwindow")
                    .listRowBackground(Color.clear)
            }
        }
    }

    private func rows(_ apps: [AppEntry], _ q: String, includeIdle: Bool) -> [WindowRowModel] {
        var out: [WindowRowModel] = []
        for app in apps {
            if app.windows.isEmpty {
                if includeIdle, app.installedGUI || app.installedCLI,
                   q.isEmpty || app.name.lowercased().contains(q) {
                    out.append(WindowRowModel(app: app, window: nil, index: 0))
                }
                continue
            }
            for (i, w) in app.windows.enumerated() {
                if !q.isEmpty, !app.name.lowercased().contains(q), !w.title.lowercased().contains(q) { continue }
                out.append(WindowRowModel(app: app, window: w, index: i))
            }
        }
        return out
    }
}

private struct WindowRowModel: Identifiable {
    let app: AppEntry
    let window: WindowInfo?
    let index: Int

    var id: String { window.map { "w\($0.windowID)" } ?? "idle-\(app.id)" }

    var subtitle: String {
        guard let w = window else {
            return app.installedGUI ? "未打开 · 点按在电脑上启动" : "点按在终端里打开"
        }
        var sub = w.title == app.name ? "" : w.title
        if sub.isEmpty, app.windows.count > 1 { sub = "窗口 \(index + 1)" }
        let tag = w.minimized ? "已最小化" : (w.focused ? "前台" : "")
        switch (sub.isEmpty, tag.isEmpty) {
        case (_, true): return sub
        case (true, false): return tag
        case (false, false): return w.minimized ? "\(tag) · \(sub)" : "\(sub) · \(tag)"
        }
    }
}

private struct WindowRow: View {
    @EnvironmentObject private var model: AppModel
    let row: WindowRowModel

    var body: some View {
        Button {
            if row.window == nil {
                if row.app.installedGUI {
                    model.launchApp(row.app)
                } else if row.app.installedCLI {
                    model.createTerminal(preset: row.app.id, title: row.app.name)
                }
            } else if let w = row.window {
                model.streaming = StreamTarget(app: row.app, window: w)
            }
        } label: {
            HStack(spacing: 14) {
                AppIconView(app: row.app)
                VStack(alignment: .leading, spacing: 2) {
                    Text(row.app.name).font(.body.weight(.semibold)).foregroundStyle(Color.primary)
                    if !row.subtitle.isEmpty {
                        Text(row.subtitle).font(.subheadline).foregroundStyle(Color.secondary).lineLimit(1)
                    }
                }
                Spacer(minLength: 0)
                if let w = row.window, let st = model.status(of: w) {
                    AIStatusBadge(status: st)
                }
                Image(systemName: "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color(uiColor: .tertiaryLabel))
            }
        }
        .contextMenu {
            if let w = row.window {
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
                Divider()
                Button {
                    UIPasteboard.general.string = "\(row.app.name) — \(w.title) (\(Int(w.bounds.width))×\(Int(w.bounds.height)))"
                } label: {
                    Label("拷贝窗口标题", systemImage: "doc.on.doc")
                }
            } else if row.app.installedGUI {
                Button { model.launchApp(row.app) } label: { Label("在电脑上打开", systemImage: "play") }
            }
            if row.app.installedCLI && row.app.category != "terminal" {
                Button { model.createTerminal(preset: row.app.id, title: row.app.name) } label: {
                    Label("在终端里打开 \(row.app.name)", systemImage: "apple.terminal")
                }
            }
        }
        .swipeActions(edge: .trailing) {
            if let w = row.window {
                Button { model.focus(w) } label: { Label("置于最前", systemImage: "macwindow.on.rectangle") }
                    .tint(.accentColor)
                if w.resized {
                    Button { model.restore(w) } label: { Label("还原尺寸", systemImage: "arrow.uturn.backward") }
                        .tint(.orange)
                }
            }
        }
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
            Text("在「电脑」里选一台电脑，或者扫电脑上的二维码。")
        } actions: {
            Button("选择电脑") { model.tab = .computers }
                .glassProminentButtonStyle()
        }
    }
}

/// The app's icon from the computer, or its initial until the icon arrives.
struct AppIconView: View {
    @EnvironmentObject private var model: AppModel
    let app: AppEntry

    var body: some View {
        if let img = model.icons[app.id] {
            Image(uiImage: img)
                .resizable()
                .interpolation(.high)
                .frame(width: 40, height: 40)
        } else {
            AppMonogram(name: app.name)
                .frame(width: 40, height: 40)
        }
    }
}

/// The connected computer, as a menu to switch to another or disconnect.
/// What the computer needs before its windows can be used, as one small button in the top bar:
/// a lock to unlock it, a shield for missing permissions, a phone shape for resized windows.
private struct HostStatusMenu: View {
    @EnvironmentObject private var model: AppModel
    let host: HostInfo

    static func needed(_ host: HostInfo) -> Bool {
        host.screenLocked || missing(host) || host.resizedWindows > 0
    }

    private static func missing(_ host: HostInfo) -> Bool {
        host.hasGUI && (!host.screenRecordingGranted || !host.accessibilityGranted)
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
            if Self.missing(host) {
                Section("电脑的「系统设置 › 隐私与安全性」里要打开") {
                    if !host.screenRecordingGranted { Text("屏幕录制：看画面要用") }
                    if !host.accessibilityGranted { Text("辅助功能：点击和打字要用") }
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
        if Self.missing(host) { return "exclamationmark.shield.fill" }
        return "rectangle.portrait.arrowtriangle.2.inward"
    }

    private var lockText: String {
        if let s = model.unlockStatus, s.phase != .done, !s.message.isEmpty { return s.message }
        return model.unlockSettings.auto ? "电脑已锁屏 · 已开启自动解锁" : "电脑已锁屏"
    }
}

/// An AI agent running in one of the computer's terminals (Claude Code, Codex…), and what it's
/// doing; tapping opens the terminal.
private struct TerminalAgentRow: View {
    @EnvironmentObject private var model: AppModel
    let session: TermSession

    var body: some View {
        Button {
            model.terminalPath = [session]
            model.tab = .terminals
        } label: {
            HStack(spacing: 14) {
                Image(systemName: "apple.terminal.fill")
                    .font(.title3)
                    .foregroundStyle(.white)
                    .frame(width: 40, height: 40)
                    .background(Color.black.gradient, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                VStack(alignment: .leading, spacing: 2) {
                    Text(session.title.isEmpty ? "终端" : session.title)
                        .font(.body.weight(.semibold)).foregroundStyle(Color.primary).lineLimit(1)
                    Text(session.clients > 1 ? "终端 · \(session.clients) 台设备在用" : "终端")
                        .font(.subheadline).foregroundStyle(Color.secondary)
                }
                Spacer(minLength: 0)
                if let st = model.status(of: session) { AIStatusBadge(status: st) }
                Image(systemName: "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color(uiColor: .tertiaryLabel))
            }
        }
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

/// A whole screen: everything on it, the menu bar and the Dock included.
private struct DesktopRow: View {
    @EnvironmentObject private var model: AppModel
    let display: DisplayInfo
    let count: Int

    var body: some View {
        Button { model.streaming = .desktop(display) } label: {
            HStack(spacing: 12) {
                Image(systemName: count > 1 ? "display.2" : "desktopcomputer")
                    .font(.title2)
                    .foregroundStyle(.tint)
                    .frame(width: 40, height: 40)
                VStack(alignment: .leading, spacing: 2) {
                    Text(count > 1 ? "整个桌面 · \(display.name)" : "整个桌面").foregroundStyle(.primary)
                    Text(subtitle).font(.subheadline).foregroundStyle(.secondary)
                }
                Spacer()
            }
        }
    }

    private var subtitle: String {
        let size = "\(Int(display.bounds.width))×\(Int(display.bounds.height))"
        return count > 1 && display.main ? "主显示器 · \(size)" : "菜单栏、程序坞和所有窗口 · \(size)"
    }
}
