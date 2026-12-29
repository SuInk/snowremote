import SwiftUI

/// User preferences for the unified 工作台 tab.
enum WorkspacePrefs {
    /// Whether app windows are shown alongside terminals in 工作台.
    static let showWindowsKey = "workspaceShowWindows"
}

/// 工作台: unified view of what is running and waiting for you — AI agents needing attention on top,
/// then the connected computer's terminals and (optionally) app windows, plus resumable sessions on
/// other computers. Computers and SSH servers live in 电脑 without duplication.
struct WorkspaceView: View {
    @EnvironmentObject private var model: AppModel
    @State private var query = ""
    @State private var newOn = false
    @State private var addingWindows = false
    @State private var confirmingPower: PowerAction?
    @AppStorage(SavedTerminals.key) private var savedRaw = ""
    @AppStorage(PinnedApps.key) private var pinnedRaw = "[]"
    @AppStorage(PinnedApps.recentKey) private var recentRaw = "[]"
    @AppStorage("windowOrder") private var sort: WindowSort = .manual
    @AppStorage(WorkspacePrefs.showWindowsKey) private var showWindows = true

    var body: some View {
        NavigationStack(path: $model.terminalPath) {
            content
                .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always),
                            prompt: showWindows ? "搜索终端或窗口" : "搜索终端")
                .navigationTitle("工作台")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItemGroup(placement: .topBarTrailing) {
                        if connected != nil {
                            Button { newOn = true } label: { Image(systemName: "plus") }
                                .accessibilityLabel("新建终端")
                        }
                        workspaceMenu
                    }
                }
                .navigationDestination(for: TermSession.self) { s in
                    TerminalScreen(session: s)
                }
                .sheet(isPresented: $newOn) { NewTerminalSheet() }
                .sheet(isPresented: $addingWindows) {
                    if let snap = connected { AddWindowsSheet(snapshot: snap) }
                }
                .powerConfirmation($confirmingPower, host: connected?.host.hostname ?? "", model: model)
                .task(id: showWindows) {
                    guard showWindows else { return }
                    while !Task.isCancelled {
                        if let snap = connected, snap.host.hasGUI, model.streaming == nil {
                            model.requestThumbnails()
                        }
                        try? await Task.sleep(for: model.thumbnailInterval)
                    }
                }
        }
    }

    private var connected: StateSnapshot? {
        model.connection.phase == .connected && !model.enteringDesktop ? model.snapshot : nil
    }

    private func match(_ values: String...) -> Bool {
        let q = query.trimmingCharacters(in: .whitespaces)
        return q.isEmpty || values.contains { $0.localizedCaseInsensitiveContains(q) }
    }

    private var workspaceMenu: some View {
        let snap = connected
        let hasResized = showWindows && (snap?.host.resizedWindows ?? 0) > 0
        return Menu {
            Toggle(isOn: $showWindows) {
                Label("显示应用窗口", systemImage: "macwindow")
            }
            if let snap {
                Divider()
                if showWindows && snap.host.hasGUI {
                    Button { addingWindows = true } label: {
                        Label("筛选常用应用…", systemImage: "line.3.horizontal.decrease.circle")
                    }
                    Picker(selection: $sort) {
                        ForEach(WindowSort.allCases, id: \.self) { Text($0.rawValue).tag($0) }
                    } label: {
                        Label("窗口排序：\(sort.rawValue)", systemImage: "arrow.up.arrow.down")
                    }
                    .pickerStyle(.menu)
                    if snap.host.resizedWindows > 0 {
                        Button { model.restore(nil) } label: {
                            Label("还原 \(snap.host.resizedWindows) 个调成手机尺寸的窗口", systemImage: "arrow.uturn.backward")
                        }
                    }
                }
                ForEach(snap.displays) { d in
                    Button { model.streaming = .desktop(d) } label: {
                        Label(snap.displays.count > 1 ? model.displayLabel(d, in: snap.displays) : "整个桌面",
                              systemImage: "desktopcomputer")
                    }
                }
                Divider()
                ChatButton(model: model)
                Button { model.filesSheet = true } label: { Label("电脑文件", systemImage: "folder") }
                Button { model.portForwardSheet = true } label: { Label("端口转发", systemImage: "arrow.left.arrow.right") }
                PowerMenu(host: snap.host, confirming: $confirmingPower)
                Button(role: .destructive) { model.disconnect() } label: { Label("断开连接", systemImage: "xmark.circle") }
            }
        } label: {
            Image(systemName: hasResized ? "ellipsis.circle.fill" : "ellipsis.circle")
                .foregroundStyle(hasResized ? Color.orange : Color.accentColor)
        }
        .accessibilityLabel("工作台选项")
    }

    @ViewBuilder
    private var content: some View {
        let q = query.trimmingCharacters(in: .whitespaces)
        let snap = connected
        let here = snap?.host.hostID ?? ""
        let sessions = (snap?.sessions ?? []).filter { $0.running && match($0.title.isEmpty ? "终端" : $0.title) }
        let urgentSessions = sessions.filter { model.status(of: $0)?.needsYou == true }
        let calmSessions = sessions.filter { model.status(of: $0)?.needsYou != true }

        // App windows for the connected computer (only evaluated/shown when showWindows is on and host has GUI).
        let windowsEnabled = showWindows && (snap?.host.hasGUI ?? false)
        let apps = windowsEnabled ? (snap?.apps ?? []).filter { $0.category != "terminal" } : []
        let urgentWins: [(AppEntry, WindowInfo)] = apps.flatMap { app in
            app.windows.filter { model.status(of: $0)?.needsYou == true }.map { (app, $0) }
        }.filter { match($0.0.name, $0.1.title) }
        let urgentWinIDs = Set(urgentWins.map(\.1.windowID))

        let pinned = PinnedApps.ids(pinnedRaw, host: here)
        let onPage = PinnedApps.shown(open: apps.filter { !$0.windows.isEmpty }.map(\.id), added: pinned)
        let everything = pinned.isDisjoint(with: onPage)
        let groups: [AppGroup] = {
            var list: [AppGroup] = apps.filter { !q.isEmpty || onPage.contains($0.id) }.compactMap { app in
                let ws = app.windows.filter { !urgentWinIDs.contains($0.windowID) && match(app.name, $0.title) }
                return ws.isEmpty ? nil : AppGroup(app: app, windows: ws)
            }
            switch sort {
            case .name:
                list.sort { $0.app.name.localizedStandardCompare($1.app.name) == .orderedAscending }
            case .manual:
                let order = PinnedApps.order(pinnedRaw, host: here)
                list.sort { (order.firstIndex(of: $0.app.id) ?? .max) < (order.firstIndex(of: $1.app.id) ?? .max) }
            case .recent:
                break
            }
            return list
        }()
        let idleAI = windowsEnabled ? apps.filter { $0.isAICoding && $0.windows.isEmpty && ($0.installedGUI || $0.installedCLI) } : []

        // Other computers that actually have resumable terminals or (when showWindows) pinned/recent apps.
        let lastTerminals = SavedTerminals.decode(savedRaw)
        let pinnedLinks = PinnedApps.decode(pinnedRaw)
        let recentLinks = PinnedApps.decode(recentRaw)
        let otherComputers: [(computer: Computer, terminals: [SavedTerminal], apps: [RemoteAppLink])] = model.computers.mine.compactMap { c in
            guard c.id != here, c.reach != .offline || model.canWake(c) else { return nil }
            let ts = (lastTerminals[c.id] ?? []).filter { match($0.name, c.name) }
            let added = pinnedLinks.filter { $0.hostID == c.id }
            let rawApps = showWindows ? (added.isEmpty ? recentLinks.filter { $0.hostID == c.id } : added) : []
            let matchingApps = rawApps.filter { match($0.appName, c.name) }
            guard !ts.isEmpty || !matchingApps.isEmpty else { return nil }
            return (c, ts, matchingApps)
        }
        let dupNames = Set(Dictionary(grouping: otherComputers.map(\.computer), by: \.name).filter { $0.value.count > 1 }.keys)
        func displayName(_ c: Computer) -> String {
            dupNames.contains(c.name) ? "\(c.name) · \(c.id.prefix(4))" : c.name
        }

        if snap == nil && otherComputers.isEmpty && q.isEmpty {
            NotConnectedView()
        } else {
            List {
                if let snap, windowsEnabled {
                    let lock = snap.host.screenLocked || model.lockOpening
                    if lock || PermissionBanner.needed(snap.host) {
                        Section {
                            if lock { WindowsLockBanner(host: snap.host) }
                            if PermissionBanner.needed(snap.host) {
                                PermissionBanner(host: snap.host, compact: true)
                            }
                        }
                        .listRowInsets(EdgeInsets(top: 4, leading: 0, bottom: 4, trailing: 0))
                        .listRowBackground(Color.clear)
                    }
                }

                if !urgentSessions.isEmpty || !urgentWins.isEmpty {
                    Section("等你处理") {
                        ForEach(urgentSessions) { SessionRow(session: $0) }
                        ForEach(urgentWins, id: \.1.windowID) { app, w in
                            AppRow(app: app, window: w, showStatus: true)
                        }
                    }
                }

                if let snap {
                    let hostName = model.computerNames[here] ?? (snap.host.hostname.isEmpty ? "这台电脑" : snap.host.hostname)
                    if q.isEmpty || !calmSessions.isEmpty {
                        Section {
                            ForEach(calmSessions) { SessionRow(session: $0) }
                            if q.isEmpty {
                                Button { newOn = true } label: { Label("新建终端", systemImage: "plus.circle") }
                            }
                        } header: {
                            ComputerHeader(name: hostName, state: "已连接", on: true)
                        } footer: {
                            if sessions.isEmpty && q.isEmpty {
                                Text("终端在电脑上一直运行，手机断开后再连上还能接着用。")
                            }
                        }
                    }

                    if windowsEnabled && (q.isEmpty || !groups.isEmpty) {
                        Section {
                            ForEach(groups) { g in
                                VStack(spacing: 0) {
                                    AppRow(app: g.app, window: g.windows[0], showStatus: true)
                                    ForEach(g.windows.dropFirst()) { w in
                                        Divider().padding(.leading, 46)
                                        SubWindowRow(app: g.app, window: w, index: g.app.windows.firstIndex(where: { $0.windowID == w.windowID }) ?? 0)
                                            .padding(.vertical, 8)
                                    }
                                }
                            }
                            .onMove(perform: sort == .manual && q.isEmpty && !everything ? { from, to in
                                PinnedApps.move(&pinnedRaw, host: here, ids: groups.map(\.app.id), from: from, to: to)
                            } : nil)
                            if groups.isEmpty && q.isEmpty {
                                ForEach(idleAI) { IdleAIRow(app: $0) }
                                if let d = model.preferredDisplay(snap.displays) {
                                    Button { model.streaming = .desktop(d) } label: {
                                        Label("看整个桌面", systemImage: "desktopcomputer")
                                    }
                                }
                            } else if q.isEmpty {
                                Button { addingWindows = true } label: {
                                    Label(pinned.isEmpty ? "只显示常用的应用…" : "添加应用",
                                          systemImage: pinned.isEmpty ? "line.3.horizontal.decrease.circle" : "plus.circle")
                                }
                            }
                        } header: {
                            Text("应用窗口")
                        } footer: {
                            if everything, !pinned.isEmpty, !groups.isEmpty, q.isEmpty {
                                Text("你添加的应用都没打开，先显示所有窗口。")
                            }
                        }
                    }
                }

                ForEach(otherComputers, id: \.computer.id) { item in
                    Section {
                        ForEach(item.terminals) { SavedTerminalRow(terminal: $0, computer: item.computer) }
                        ForEach(item.apps) { link in
                            Button { model.open(app: link) } label: {
                                HStack(spacing: 12) {
                                    SavedAppIcon(link: link)
                                        .frame(width: 32, height: 32)
                                        .opacity(item.computer.reach == .offline ? 0.55 : 1)
                                    Text(link.appName)
                                        .font(.body.weight(.semibold))
                                        .foregroundStyle(item.computer.reach == .offline ? .secondary : .primary)
                                    Spacer()
                                }
                            }
                            .disabled(item.computer.reach == .offline && !model.canWake(item.computer))
                            .contextMenu {
                                if pinnedLinks.contains(where: { $0.id == link.id }) {
                                    Button(role: .destructive) { PinnedApps.remove(&pinnedRaw, link) } label: {
                                        Label("从工作台移除", systemImage: "minus.circle")
                                    }
                                }
                            }
                        }
                    } header: {
                        ComputerHeader(name: displayName(item.computer), state: item.computer.reach.text, on: item.computer.found)
                    }
                }

                if !q.isEmpty && urgentSessions.isEmpty && urgentWins.isEmpty && calmSessions.isEmpty && groups.isEmpty && otherComputers.isEmpty {
                    ContentUnavailableView.search(text: q)
                        .listRowBackground(Color.clear)
                }
            }
            .listStyle(.insetGrouped)
            .refreshable {
                model.refreshState()
                if showWindows { model.requestThumbnails(force: true) }
                try? await Task.sleep(for: .milliseconds(400))
            }
        }
    }
}

/// A terminal from the last time its computer was connected: a tap connects and goes back into it.
private struct SavedTerminalRow: View {
    @EnvironmentObject private var model: AppModel
    let terminal: SavedTerminal
    let computer: Computer

    var body: some View {
        let opening = model.wantedTerminal?.hostID == computer.id && model.wantedTerminal?.terminal.id == terminal.id
        Button { model.open(terminal: terminal, on: computer) } label: {
            HStack(spacing: 12) {
                Image(systemName: "apple.terminal")
                    .font(.title3)
                    .foregroundStyle(Color.accentColor)
                    .frame(width: 32)
                VStack(alignment: .leading, spacing: 2) {
                    Text(terminal.name).foregroundStyle(Color.primary)
                    Text(!opening ? "上次开着" : model.waking[computer.id] != nil ? "正在唤醒电脑…" : "正在打开…")
                        .font(.subheadline).foregroundStyle(Color.secondary)
                }
                Spacer(minLength: 0)
                if opening { ProgressView() }
            }
        }
        .disabled(opening)
    }
}

/// One of the connected computer's terminals: what runs in it, and what an AI in it is doing.
private struct SessionRow: View {
    @EnvironmentObject private var model: AppModel
    let session: TermSession
    @State private var ending = false

    private var matchedApp: AppEntry? {
        let t = session.title.trimmingCharacters(in: .whitespaces).lowercased()
        guard !t.isEmpty else { return nil }
        return model.snapshot?.apps.first { app in
            app.category != "terminal" && (app.name.lowercased() == t || app.id.lowercased() == t)
        }
    }

    var body: some View {
        let s = session
        NavigationLink(value: s) {
            HStack(spacing: 12) {
                if let app = matchedApp {
                    AppIconView(app: app, size: 32)
                        .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
                } else {
                    Image(systemName: "apple.terminal")
                        .font(.system(size: 16, weight: .semibold))
                        .foregroundStyle(.white.opacity(0.9))
                        .frame(width: 32, height: 32)
                        .background(TerminalTheme.chrome, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                }
                VStack(alignment: .leading, spacing: 2) {
                    Text(s.title.isEmpty ? "终端" : s.title)
                        .font(.body.weight(.medium))
                        .foregroundStyle(Color.primary)
                    Text(s.clients > 1 ? "运行中 · \(s.clients) 台设备在用" : "运行中")
                        .font(.subheadline).foregroundStyle(Color.secondary)
                }
                Spacer(minLength: 0)
                if let st = model.status(of: s) {
                    AIStatusBadge(status: st)
                }
            }
        }
        .swipeActions {
            // Not .destructive: that takes the row away before the answer.
            Button("结束") { ending = true }.tint(.red)
        }
        .contextMenu {
            Button(role: .destructive) { ending = true } label: { Label("结束这个终端", systemImage: "xmark.circle") }
        }
        .endTerminalConfirmation($ending, name: s.title.isEmpty ? "终端" : s.title) { model.killTerminal(s) }
    }
}

extension View {
    /// Asked before a terminal is ended, from the list and from its own screen: what runs in it stops too.
    func endTerminalConfirmation(_ asking: Binding<Bool>, name: String, end: @escaping () -> Void) -> some View {
        confirmationDialog("结束「\(name)」？", isPresented: asking, titleVisibility: .visible) {
            Button("结束", role: .destructive, action: end)
            Button("取消", role: .cancel) {}
        } message: {
            Text("里面正在运行的程序会一起停掉。")
        }
    }
}

/// 新建终端: a shell, or one of the AI coding tools the computer has, in a half sheet.
struct NewTerminalSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let host = model.snapshot?.host.hostname ?? ""
        let clis = (model.snapshot?.apps ?? []).filter { $0.installedCLI && $0.category != "terminal" }
        NavigationStack {
            List {
                Section {
                    Button { start("shell", "终端") } label: {
                        Label("终端（Shell）", systemImage: "apple.terminal")
                    }
                }
                if !clis.isEmpty {
                    Section("直接开始") {
                        ForEach(clis) { app in
                            Button { start(app.id, app.name) } label: { Label(app.name, systemImage: "sparkles") }
                        }
                    }
                }
            }
            .navigationTitle(host.isEmpty ? "新建终端" : "在 \(host) 上新建终端")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
            }
        }
        .presentationDetents([.medium])
    }

    private func start(_ preset: String, _ title: String) {
        model.createTerminal(preset: preset, title: title)
        dismiss()
    }
}
