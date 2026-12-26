import SwiftUI

/// Local-only preferences for the unified 工作台 tab.
enum WorkspacePrefs {
    /// Whether app windows are shown alongside terminals in 工作台.
    static let showWindowsKey = "workspaceShowWindows"
}

/// 工作台: unified view of terminals and (optionally) app windows — AI items needing attention on top,
/// then the connected computer's terminals and app windows, plus resumable items on other computers.
/// Computers and SSH servers live in 电脑 without duplication.
struct WorkspaceView: View {
    @EnvironmentObject private var model: AppModel
    @State private var query = ""
    @State private var searching = false
    @State private var addingWindows = false
    @AppStorage(SavedTerminals.key) private var savedRaw = ""
    @AppStorage(PinnedApps.key) private var pinnedRaw = "[]"
    @AppStorage(PinnedApps.recentKey) private var recentRaw = "[]"
    @AppStorage("terminalOrder") private var sort: ListSort = .manual
    @AppStorage(ManualOrder.key) private var orderRaw = ""
    @AppStorage(FoldedLists.key) private var foldedRaw = "[]"
    @AppStorage(WorkspacePrefs.showWindowsKey) private var showWindows = true

    private var nothing: Bool {
        connected == nil && model.computers.mine.isEmpty && model.terminalPath.isEmpty
    }

    var body: some View {
        if nothing {
            NavigationStack { ComputerList(embedded: true, title: say("工作台", "Workspace")) }
        } else {
            page
        }
    }

    private var page: some View {
        NavigationStack(path: $model.terminalPath) {
            list
                .navigationTitle(say("工作台", "Workspace"))
                .toolbarTitleDisplayMode(.inlineLarge)
                .toolbar {
                    ToolbarItemGroup(placement: .topBarTrailing) {
                        SearchButton(label: showWindows ? "搜索终端或窗口" : "搜索终端", searching: $searching)
                        if connected != nil {
                            Button { model.go(to: .newTerminal) } label: { Image(systemName: "plus") }
                                .accessibilityLabel("新建终端")
                        }
                        workspaceMenu
                    }
                }
                .pageSearch($query, $searching, prompt: showWindows ? "搜索终端或窗口" : "搜索终端")
                .navigationDestination(for: TermSession.self) { s in
                    TerminalScreen(session: s)
                }
                .sheet(isPresented: Binding(get: { model.newTerminalSheet && model.streaming == nil }, set: { model.newTerminalSheet = $0 })) { NewTerminalSheet() }
                .sheet(isPresented: $addingWindows) {
                    if let snap = connected {
                        AddWindowsSheet(host: AppPicking(id: snap.host.hostID, name: name(of: snap)))
                    }
                }
                .groupNamePrompt(on: .workspace)
                .presentsServers()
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
                    if snap.host.resizedWindows > 0 {
                        Button { model.restore(nil) } label: {
                            Label("还原 \(snap.host.resizedWindows) 个调整过的窗口", systemImage: "arrow.uturn.backward")
                        }
                    }
                }
                ForEach(snap.displays) { d in
                    Button { model.streaming = .desktop(d) } label: {
                        Label(snap.displays.count > 1 ? model.displayLabel(d, in: snap.displays) : "整个桌面",
                              systemImage: "desktopcomputer")
                    }
                }
            }
        } label: {
            Image(systemName: hasResized ? "ellipsis.circle.fill" : "ellipsis.circle")
                .foregroundStyle(hasResized ? Color.orange : Color.accentColor)
        }
        .accessibilityLabel("工作台选项")
    }

    private var connected: StateSnapshot? {
        model.connection.phase == .connected && !model.enteringDesktop ? model.snapshot : nil
    }

    private func ordered<T>(_ items: [T], _ list: String, id: (T) -> String, name: (T) -> String) -> [T] {
        switch sort {
        case .manual: ManualOrder.apply(items, ManualOrder.decode(orderRaw)[list] ?? [], id: id)
        case .recent: items.reversed()
        case .name: items.sorted { name($0).localizedStandardCompare(name($1)) == .orderedAscending }
        }
    }

    private static func title(_ s: TermSession) -> String { s.title.isEmpty ? "终端" : s.title }

    private func name(of snap: StateSnapshot) -> String {
        model.computerNames[snap.host.hostID] ?? (snap.host.hostname.isEmpty ? "这台电脑" : snap.host.hostname)
    }

    private func match(_ values: String...) -> Bool {
        let q = query.trimmingCharacters(in: .whitespaces)
        return q.isEmpty || values.contains { $0.localizedCaseInsensitiveContains(q) }
    }

    private var list: some View {
        let snap = connected
        let q = query.trimmingCharacters(in: .whitespaces)
        let here = snap?.host.hostID ?? ""
        let sessions = ordered((snap?.sessions ?? []).filter { $0.running && match(Self.title($0)) },
                               ManualOrder.terminals(here), id: \.sessionID, name: Self.title)
        let urgentSessions = sessions.filter { model.status(of: $0)?.needsYou == true }
        let calmSessions = sessions.filter { model.status(of: $0)?.needsYou != true }

        let windowsEnabled = showWindows && (snap?.host.hasGUI ?? false)
        let apps = windowsEnabled ? (snap?.apps ?? []).filter { $0.category != "terminal" } : []
        let urgentWins: [(AppEntry, WindowInfo)] = apps.flatMap { app in
            app.windows.filter { model.status(of: $0)?.needsYou == true }.map { (app, $0) }
        }.filter { match($0.0.name, $0.1.title) }
        let urgentWinIDs = Set(urgentWins.map(\.1.windowID))
        let pinned = PinnedApps.ids(pinnedRaw, host: here)
        let onPage = PinnedApps.shown(open: apps.filter { !$0.windows.isEmpty }.map(\.id), added: pinned)
        let everything = pinned.isDisjoint(with: onPage)
        let rawGroups: [AppGroup] = apps.filter { !q.isEmpty || onPage.contains($0.id) }.compactMap { app in
            let ws = app.windows.filter { !urgentWinIDs.contains($0.windowID) && match(app.name, $0.title) }
            return ws.isEmpty ? nil : AppGroup(app: app, windows: ws)
        }
        let groups = PinnedApps.sorted(rawGroups, sort, orderRaw, pinnedRaw, host: here, id: \.app.id, name: \.app.name)
        let idleAI = windowsEnabled ? apps.filter { $0.isAICoding && $0.windows.isEmpty && ($0.installedGUI || $0.installedCLI) } : []

        let lastTerminals = SavedTerminals.decode(savedRaw)
        let pinnedLinks = PinnedApps.decode(pinnedRaw)
        let recentLinks = PinnedApps.decode(recentRaw)
        let otherComputers: [(computer: Computer, terminals: [SavedTerminal], apps: [RemoteAppLink])] = model.computers.mine.compactMap { c in
            guard c.id != here, c.reach != .offline || model.canWake(c) else { return nil }
            let ts = ordered((lastTerminals[c.id] ?? []).filter { match($0.name, c.name) },
                             ManualOrder.terminals(c.id), id: \.id, name: \.name)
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

        return List {
            if let snap, windowsEnabled {
                let lock = snap.host.screenLocked || model.lockOpening
                if lock || PermissionBanner.needed(snap.host) {
                    Section {
                        if lock { WindowsLockBanner(host: snap.host) }
                        if PermissionBanner.needed(snap.host) { PermissionBanner(host: snap.host) }
                    }
                    .listRowInsets(EdgeInsets(top: 4, leading: 0, bottom: 4, trailing: 0))
                    .listRowBackground(Color.clear)
                }
            }

            if !urgentSessions.isEmpty || !urgentWins.isEmpty {
                Section("等你处理") {
                    ForEach(urgentSessions) { SessionRow(session: $0) }
                    ForEach(urgentWins, id: \.1.windowID) { app, w in
                        AppRow(app: app, window: w, showStatus: true, query: q)
                    }
                }
            }

            if let snap, q.isEmpty || !calmSessions.isEmpty {
                let open = FoldedLists.open($foldedRaw, ManualOrder.terminals(here))
                Section {
                    if open.wrappedValue || !q.isEmpty {
                        ForEach(calmSessions) { SessionRow(session: $0) }
                        if q.isEmpty {
                            Button { model.go(to: .newTerminal) } label: { Label("新建终端", systemImage: "plus.circle") }
                        }
                    }
                } header: {
                    ComputerHeader(name: name(of: snap), state: "已连接", on: true, open: q.isEmpty && !calmSessions.isEmpty ? open : nil) {
                        if q.isEmpty {
                            HStack(spacing: 0) {
                                ComputerDots(id: here, name: name(of: snap), page: .workspace).padding(.trailing, 6)
                                HeaderPlus(label: "在 \(name(of: snap)) 上新建终端") { model.go(to: .newTerminal) }
                            }
                        }
                    }
                }
            }

            if let snap, windowsEnabled, q.isEmpty || !groups.isEmpty {
                Section {
                    ForEach(groups) { g in
                        VStack(spacing: 0) {
                            AppRow(app: g.app, window: g.windows[0], showStatus: true, query: q)
                            ForEach(g.windows.dropFirst()) { w in
                                Divider().padding(.leading, 46).padding(.top, 10)
                                SubWindowRow(app: g.app, window: w, index: g.app.windows.firstIndex(where: { $0.windowID == w.windowID }) ?? 0)
                                    .padding(.top, 10)
                            }
                        }
                        .swipeActions(allowsFullSwipe: false) {
                            if pinned.contains(g.app.id) {
                                Button("移除") { PinnedApps.toggle(&pinnedRaw, host: snap.host, app: g.app) }.tint(.red)
                            }
                        }
                    }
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
                    ComputerHeader(name: displayName(item.computer), state: model.headerState(item.computer), on: item.computer.found) {
                        if q.isEmpty {
                            HStack(spacing: 0) {
                                ComputerDots(id: item.computer.id, name: displayName(item.computer), page: .workspace).padding(.trailing, 6)
                                HeaderPlus(label: "在 \(displayName(item.computer)) 上新建终端") { model.open(.newTerminal, on: item.computer) }
                            }
                        }
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .overlay {
            if !q.isEmpty, urgentSessions.isEmpty, urgentWins.isEmpty, calmSessions.isEmpty, groups.isEmpty, otherComputers.isEmpty {
                ContentUnavailableView.search(text: q)
            } else if snap == nil, otherComputers.isEmpty, q.isEmpty {
                NotConnectedView()
            }
        }
        .refreshable {
            await model.refreshPulled()
            if showWindows { model.requestThumbnails(force: true) }
        }
    }
}

/// + by a computer's ⋯: a new terminal there (not connected yet, it connects first), or an app for 窗口.
struct HeaderPlus: View {
    let label: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: "plus")
                .font(.body.weight(.semibold))
                .foregroundStyle(Color.secondary)
                .frame(width: 44, height: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.bouncyIcon)
        .padding(.vertical, -6)
        .padding(.trailing, -10)
        .accessibilityLabel(label)
    }
}

/// A terminal kept from when its computer was connected: a tap connects and goes back into it.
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
                    Text(opening && model.waking[computer.id] != nil ? "正在唤醒电脑…" : "上次开着")
                        .font(.subheadline).foregroundStyle(Color.secondary)
                }
                Spacer(minLength: 0)
                if opening { ProgressView() }
            }
        }
        .disabled(opening)
        .swipeActions {
            Button("删除", role: .destructive) { SavedTerminals.remove(terminal.id, of: computer.id) }
        }
        .contextMenu {
            Button(role: .destructive) { SavedTerminals.remove(terminal.id, of: computer.id) } label: { Label("从列表移除", systemImage: "trash") }
        }
    }
}

/// One of the connected computer's terminals: what runs in it, and what an AI in it is doing.
private struct SessionRow: View {
    @EnvironmentObject private var model: AppModel
    let session: TermSession
    @State private var ending = false
    @AppStorage(SavedTerminals.key) private var savedRaw = ""

    private var matchedApp: AppEntry? {
        let t = session.title.trimmingCharacters(in: .whitespaces).lowercased()
        guard !t.isEmpty else { return nil }
        return model.snapshot?.apps.first { app in
            app.category != "terminal" && (app.name.lowercased() == t || app.id.lowercased() == t)
        }
    }

    var body: some View {
        let s = session
        let host = model.snapshot?.host.hostID ?? ""
        let kept = SavedTerminals.decode(savedRaw)[host]?.contains { $0.id == s.sessionID } == true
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
                    Text(s.clients > 1 ? "\(s.doing) · \(s.clients) 台设备在用" : s.doing)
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
            Button {
                if kept { SavedTerminals.remove(s.sessionID, of: host) } else if let snap = model.snapshot { SavedTerminals.add(s.sessionID, in: snap) }
            } label: { Label(kept ? "不留在列表" : "留在列表", systemImage: kept ? "pin.slash" : "pin") }
            Button(role: .destructive) { ending = true } label: { Label("结束这个终端", systemImage: "xmark.circle") }
        }
        .endTerminalConfirmation($ending, name: s.title.isEmpty ? "终端" : s.title) { model.killTerminal(s) }
    }
}

extension View {
    /// Asked before a terminal is ended, from the list and from its own screen: what runs in it stops too.
    func endTerminalConfirmation(_ asking: Binding<Bool>, name: String, end: @escaping () -> Void) -> some View {
        alert("结束「\(name)」？", isPresented: asking) {
            Button("结束", role: .destructive, action: end)
            Button("取消", role: .cancel) {}
        } message: {
            Text("里面运行的程序会一起停掉。")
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
