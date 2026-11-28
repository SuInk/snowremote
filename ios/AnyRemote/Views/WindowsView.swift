import SwiftUI

/// The connected computer's windows. Opening one (the remote picture) comes in the next phase.
struct WindowsView: View {
    @EnvironmentObject private var model: AppModel
    @State private var query = ""

    var body: some View {
        NavigationStack {
            Group {
                if let snap = model.snapshot, model.connection.phase == .connected {
                    WindowList(snapshot: snap, query: query)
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
        List {
            Section {
                HostMenu(host: snapshot.host)
                    .listRowBackground(Color.clear)
                    .listRowInsets(EdgeInsets(top: 0, leading: 4, bottom: 0, trailing: 0))
            }
            HostBanners(host: snapshot.host)
            if !ai.isEmpty {
                Section("AI 编程") { ForEach(ai) { WindowRow(row: $0) } }
            }
            if !others.isEmpty {
                Section("其他窗口") { ForEach(others) { WindowRow(row: $0) } }
            }
            if ai.isEmpty && others.isEmpty {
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
private struct HostMenu: View {
    @EnvironmentObject private var model: AppModel
    let host: HostInfo

    var body: some View {
        Menu {
            let others = model.otherComputers
            if !others.isEmpty {
                Section("切换到") {
                    ForEach(others) { c in
                        Button { model.connect(c) } label: { Label(c.name, systemImage: "laptopcomputer") }
                    }
                }
            }
            Button { model.tab = .computers } label: { Label("管理电脑", systemImage: "list.bullet") }
            Button(role: .destructive) { model.disconnect() } label: { Label("断开连接", systemImage: "xmark.circle") }
        } label: {
            HStack(spacing: 8) {
                Image(systemName: "laptopcomputer").foregroundStyle(.tint)
                Text(host.hostname).fontWeight(.semibold).foregroundStyle(Color.primary)
                Circle().fill(.green).frame(width: 7, height: 7)
                Text(model.connection.p2p ? "P2P 直连" : (model.connection.isRelay ? "经网关" : "已连接"))
                    .foregroundStyle(Color.secondary)
                Image(systemName: "chevron.down").font(.caption.weight(.semibold)).foregroundStyle(Color.secondary)
            }
            .font(.subheadline)
        }
    }
}

/// What the computer needs before its windows can be used.
private struct HostBanners: View {
    @EnvironmentObject private var model: AppModel
    let host: HostInfo

    var body: some View {
        if host.screenLocked {
            Section {
                Label {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("电脑已锁屏").fontWeight(.semibold)
                        Text("解锁后才能看到和操作窗口。").font(.subheadline).foregroundStyle(Color.secondary)
                    }
                } icon: {
                    Image(systemName: "lock.fill").foregroundStyle(.orange)
                }
            }
        }
        if host.hasGUI && (!host.screenRecordingGranted || !host.accessibilityGranted) {
            Section {
                Label {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("电脑缺少权限").fontWeight(.semibold)
                        Text(missingPermissions).font(.subheadline).foregroundStyle(Color.secondary)
                    }
                } icon: {
                    Image(systemName: "exclamationmark.shield.fill").foregroundStyle(.orange)
                }
            }
        }
        if host.resizedWindows > 0 {
            Section {
                HStack {
                    Label("\(host.resizedWindows) 个窗口被调成了手机尺寸", systemImage: "rectangle.portrait")
                    Spacer()
                    Button("全部还原") { model.restore(nil) }
                        .glassButtonStyle()
                        .controlSize(.small)
                }
            }
        }
    }

    private var missingPermissions: String {
        var parts: [String] = []
        if !host.screenRecordingGranted { parts.append("屏幕录制（看画面要用）") }
        if !host.accessibilityGranted { parts.append("辅助功能（点击和打字要用）") }
        return "请在电脑的「系统设置 › 隐私与安全性」里打开：" + parts.joined(separator: "、")
    }
}
