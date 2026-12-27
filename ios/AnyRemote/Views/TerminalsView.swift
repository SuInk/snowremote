import SwiftUI

/// Local-only preferences for the unified 工作台 tab.
enum WorkspacePrefs {
    /// Whether app windows are shown alongside terminals in 工作台.
    static let showWindowsKey = "workspaceShowWindows"
    /// Whether 工作台 groups items by computer (true by default) or shows a flat list.
    static let groupByComputerKey = "workspaceGroupByComputer"
}

/// One item in the user-curated 工作台 list (across any computer).
private enum WorkspaceItem: Identifiable {
    case liveApp(AppEntry, hostID: String, hostName: String, pinned: Bool)
    case pinnedApp(RemoteAppLink, computer: Computer?)
    case liveTerminal(TermSession, hostID: String, hostName: String)
    case savedTerminal(SavedTerminal, computer: Computer)

    var id: String {
        switch self {
        case .liveApp(let app, let hostID, _, _): "app:\(hostID):\(app.id)"
        case .pinnedApp(let link, _): "app:\(link.hostID):\(link.appID)"
        case .liveTerminal(let s, _, _): "term:\(s.sessionID)"
        case .savedTerminal(let t, let c): "saved:\(c.id):\(t.id)"
        }
    }

    var hostID: String {
        switch self {
        case .liveApp(_, let hostID, _, _): hostID
        case .pinnedApp(let link, _): link.hostID
        case .liveTerminal(_, let hostID, _): hostID
        case .savedTerminal(_, let c): c.id
        }
    }

    var hostName: String {
        switch self {
        case .liveApp(_, _, let hostName, _): hostName
        case .pinnedApp(let link, let c): c?.name ?? link.hostName
        case .liveTerminal(_, _, let hostName): hostName
        case .savedTerminal(_, let c): c.name
        }
    }
}

private struct WorkspaceGroup: Identifiable {
    let id: String
    let name: String
    let isConnected: Bool
    let isOnline: Bool
    let items: [WorkspaceItem]
}

/// 工作台: user-curated list of apps and terminals across computers, grouped by computer or flat.
struct WorkspaceView: View {
    @EnvironmentObject private var model: AppModel
    @State private var query = ""
    @State private var searching = false
    @State private var editing = false
    @State private var addingWindows: AppPicking?
    @State private var launchingApps: AppPicking?
    @AppStorage(SavedTerminals.key) private var savedRaw = ""
    @AppStorage(PinnedApps.key) private var pinnedRaw = "[]"
    @AppStorage("workspaceFlatOrder") private var flatOrderRaw = "[]"
    @AppStorage(WorkspacePrefs.showWindowsKey) private var showWindows = true
    @AppStorage(WorkspacePrefs.groupByComputerKey) private var groupByComputer = true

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
                .environment(\.editMode, .constant(editing ? .active : .inactive))
                .navigationTitle(say("工作台", "Workspace"))
                .toolbarTitleDisplayMode(.inlineLarge)
                .toolbar {
                    if editing {
                        ToolbarItem(placement: .confirmationAction) {
                            Button("完成") { withAnimation { editing = false } }
                                .fontWeight(.semibold)
                        }
                    } else {
                        ToolbarItemGroup(placement: .topBarTrailing) {
                            SearchButton(label: "搜索工作台", searching: $searching)
                            if !flatItems.isEmpty {
                                Button { withAnimation { groupByComputer.toggle() } } label: {
                                    Image(systemName: groupByComputer ? "rectangle.3.group" : "list.bullet")
                                }
                                .accessibilityLabel(groupByComputer ? "切换为平铺列表" : "按电脑分组")
                                Button { withAnimation { editing = true } } label: { Image(systemName: "checklist") }
                                    .accessibilityLabel("排序和管理")
                            }
                            if connected != nil || !model.computers.mine.isEmpty {
                                Menu {
                                    if let snap = connected {
                                        let hostName = name(of: snap)
                                        Section(hostName) {
                                            if snap.host.hasGUI {
                                                Button { addingWindows = AppPicking(id: snap.host.hostID, name: hostName) } label: {
                                                    Label("添加应用…", systemImage: "plus.app")
                                                }
                                                Button { launchingApps = AppPicking(id: snap.host.hostID, name: hostName) } label: {
                                                    Label("打开应用…", systemImage: "square.grid.2x2")
                                                }
                                            }
                                            Button { model.go(to: .newTerminal) } label: {
                                                Label("新建终端", systemImage: "apple.terminal")
                                            }
                                        }
                                    }
                                    let others = otherComputers
                                    if !others.isEmpty {
                                        Section("其他电脑") {
                                            ForEach(others) { c in
                                                Menu {
                                                    Button { addingWindows = AppPicking(id: c.id, name: c.name) } label: {
                                                        Label("添加应用…", systemImage: "plus.app")
                                                    }
                                                    if c.reach != .offline || model.canWake(c) {
                                                        Button { model.open(.newTerminal, on: c) } label: {
                                                            Label("新建终端", systemImage: "apple.terminal")
                                                        }
                                                    }
                                                } label: {
                                                    Label(c.name, systemImage: "desktopcomputer")
                                                }
                                            }
                                        }
                                    }
                                } label: {
                                    Image(systemName: "plus")
                                }
                                .accessibilityLabel("添加应用或新建终端")
                            }
                        }
                    }
                }
                .pageSearch($query, $searching, prompt: "搜索工作台")
                .navigationDestination(for: TermSession.self) { s in
                    TerminalScreen(session: s)
                }
                .sheet(isPresented: Binding(get: { model.newTerminalSheet && model.streaming == nil }, set: { model.newTerminalSheet = $0 })) { NewTerminalSheet() }
                .sheet(item: $launchingApps) { host in
                    LaunchAppSheet(host: host)
                }
                .sheet(item: $addingWindows) { host in
                    AddWindowsSheet(host: host)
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

    private var connected: StateSnapshot? {
        model.connection.phase == .connected && !model.enteringDesktop ? model.snapshot : nil
    }

    private static func title(_ s: TermSession) -> String { s.title.isEmpty ? "终端" : s.title }

    private func name(of snap: StateSnapshot) -> String {
        model.computerNames[snap.host.hostID] ?? (snap.host.hostname.isEmpty ? "这台电脑" : snap.host.hostname)
    }

    private func match(_ values: String...) -> Bool {
        let q = query.trimmingCharacters(in: .whitespaces)
        return q.isEmpty || values.contains { $0.localizedCaseInsensitiveContains(q) }
    }

    private func savedOrder() -> [String] {
        (try? JSONDecoder().decode([String].self, from: Data(flatOrderRaw.utf8))) ?? []
    }

    private func saveOrder(_ ids: [String]) {
        if let data = try? JSONEncoder().encode(ids), let s = String(data: data, encoding: .utf8) {
            flatOrderRaw = s
        }
    }

    private var flatItems: [WorkspaceItem] {
        let snap = connected
        let here = snap?.host.hostID ?? ""
        let hereName = snap.map(name(of:)) ?? ""
        let windowsEnabled = showWindows && (snap?.host.hasGUI ?? false)
        let openApps = windowsEnabled ? (snap?.apps ?? []).filter { $0.category != "terminal" && !$0.windows.isEmpty } : []
        let openByID = Dictionary(uniqueKeysWithValues: openApps.map { ($0.id, $0) })

        let urgentWinIDs = Set(openApps.flatMap { app in
            app.windows.filter { model.status(of: $0)?.needsYou == true }.map(\.windowID)
        })
        let sessions = (snap?.sessions ?? []).filter { $0.running && model.status(of: $0)?.needsYou != true }

        let pinnedLinks = PinnedApps.decode(pinnedRaw)
        let computersByID = Dictionary(uniqueKeysWithValues: model.computers.mine.map { ($0.id, $0) })

        var items: [WorkspaceItem] = []

        if !pinnedLinks.isEmpty {
            // User-curated apps across all computers (no computer sections).
            for link in pinnedLinks {
                guard match(link.appName, link.hostName) else { continue }
                if link.hostID == here, let live = openByID[link.appID] {
                    let calmWins = live.windows.filter { !urgentWinIDs.contains($0.windowID) }
                    if !calmWins.isEmpty {
                        var copy = live
                        copy.windows = calmWins
                        items.append(.liveApp(copy, hostID: here, hostName: hereName, pinned: true))
                        continue
                    }
                }
                items.append(.pinnedApp(link, computer: computersByID[link.hostID]))
            }
        } else {
            // Nothing pinned yet: show open windows on the connected computer so it works out of the box.
            for app in openApps where match(app.name) {
                let calmWins = app.windows.filter { !urgentWinIDs.contains($0.windowID) }
                if !calmWins.isEmpty {
                    var copy = app
                    copy.windows = calmWins
                    items.append(.liveApp(copy, hostID: here, hostName: hereName, pinned: false))
                }
            }
        }

        // Running terminals on connected computer.
        for s in sessions where match(Self.title(s), hereName) {
            items.append(.liveTerminal(s, hostID: here, hostName: hereName))
        }

        // Saved terminals on other computers.
        let lastTerminals = SavedTerminals.decode(savedRaw)
        for c in model.computers.mine where c.id != here {
            for t in (lastTerminals[c.id] ?? []) where match(t.name, c.name) {
                items.append(.savedTerminal(t, computer: c))
            }
        }

        // Apply user's drag order.
        let ord = savedOrder()
        if ord.isEmpty { return items }
        let rank = Dictionary(uniqueKeysWithValues: ord.enumerated().map { ($1, $0) })
        return items.sorted { (rank[$0.id] ?? Int.max) < (rank[$1.id] ?? Int.max) }
    }

    /// Other saved computers besides the currently connected one, online first while preserving list order.
    private var otherComputers: [Computer] {
        let here = connected?.host.hostID ?? ""
        let others = model.computers.mine.filter { $0.id != here }
        return others.filter { $0.reach != .offline } + others.filter { $0.reach == .offline }
    }

    /// Groups items by computer: currently connected computer first, then online computers, then offline,
    /// preserving the saved computer list order within each tier.
    private func groupedItems(from items: [WorkspaceItem]) -> [WorkspaceGroup] {
        let here = connected?.host.hostID ?? ""
        let computersByID = Dictionary(uniqueKeysWithValues: model.computers.mine.map { ($0.id, $0) })
        var buckets: [String: [WorkspaceItem]] = [:]
        var seenOrder: [String] = []
        for item in items {
            if buckets[item.hostID] == nil { seenOrder.append(item.hostID) }
            buckets[item.hostID, default: []].append(item)
        }

        var orderedHostIDs: [String] = []
        if !here.isEmpty, buckets[here] != nil {
            orderedHostIDs.append(here)
        }
        for c in otherComputers where buckets[c.id] != nil && !orderedHostIDs.contains(c.id) {
            orderedHostIDs.append(c.id)
        }
        for id in seenOrder where !orderedHostIDs.contains(id) {
            orderedHostIDs.append(id)
        }

        return orderedHostIDs.compactMap { hostID in
            guard let groupItems = buckets[hostID], !groupItems.isEmpty else { return nil }
            let computer = computersByID[hostID]
            let isConn = hostID == here && !here.isEmpty
            let isOn = isConn || (computer != nil && computer?.reach != .offline)
            let displayName = (isConn ? connected.map(name(of:)) : nil)
                ?? computer?.name
                ?? groupItems.first?.hostName
                ?? ""
            return WorkspaceGroup(id: hostID, name: displayName, isConnected: isConn, isOnline: isOn, items: groupItems)
        }
    }

    private func moveInGroup(_ group: WorkspaceGroup, from: IndexSet, to: Int, allItems: [WorkspaceItem]) {
        var groupIDs = group.items.map(\.id)
        groupIDs.move(fromOffsets: from, toOffset: to)
        let groupSet = Set(groupIDs)
        var iter = groupIDs.makeIterator()
        let merged = allItems.map { item -> String in
            groupSet.contains(item.id) ? (iter.next() ?? item.id) : item.id
        }
        saveOrder(merged)
    }

    private var list: some View {
        let snap = connected
        let q = query.trimmingCharacters(in: .whitespaces)
        let windowsEnabled = showWindows && (snap?.host.hasGUI ?? false)
        let apps = windowsEnabled ? (snap?.apps ?? []).filter { $0.category != "terminal" } : []
        let urgentSessions = (snap?.sessions ?? []).filter { $0.running && model.status(of: $0)?.needsYou == true && match(Self.title($0)) }
        let urgentWins: [(AppEntry, WindowInfo)] = apps.flatMap { app in
            app.windows.filter { model.status(of: $0)?.needsYou == true }.map { (app, $0) }
        }.filter { match($0.0.name, $0.1.title) }
        let items = flatItems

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
                let hereName = snap.map(name(of:)) ?? ""
                Section("等你处理") {
                    ForEach(urgentSessions) { SessionRow(session: $0, hostName: hereName) }
                    ForEach(urgentWins, id: \.1.windowID) { app, w in
                        AppRow(app: app, window: w, showStatus: true, query: q, hostName: hereName)
                    }
                }
            }

            if !items.isEmpty {
                if groupByComputer {
                    ForEach(groupedItems(from: items)) { group in
                        Section {
                            ForEach(group.items) { item in
                                row(for: item, query: q, showHost: false)
                            }
                            .onMove { from, to in
                                moveInGroup(group, from: from, to: to, allItems: items)
                            }
                            .onDelete { offsets in
                                for i in offsets { remove(group.items[i]) }
                            }
                        } header: {
                            HStack(spacing: 6) {
                                Circle()
                                    .fill(group.isConnected ? Color.green : (group.isOnline ? Color.accentColor : Color.secondary.opacity(0.4)))
                                    .frame(width: 7, height: 7)
                                Text(group.name.isEmpty ? "未命名电脑" : group.name)
                                if group.isConnected {
                                    Text("已连接")
                                        .font(.caption2)
                                        .foregroundStyle(.secondary)
                                }
                            }
                        }
                    }
                } else {
                    Section {
                        ForEach(items) { item in
                            row(for: item, query: q, showHost: true)
                        }
                        .onMove { from, to in
                            var ids = items.map(\.id)
                            ids.move(fromOffsets: from, toOffset: to)
                            saveOrder(ids)
                        }
                        .onDelete { offsets in
                            for i in offsets { remove(items[i]) }
                        }
                    }
                }
            } else if q.isEmpty, let snap {
                Section {
                    if snap.host.hasGUI {
                        Button { addingWindows = AppPicking(id: snap.host.hostID, name: name(of: snap)) } label: {
                            Label("添加应用到工作台…", systemImage: "plus.app")
                        }
                    }
                    Button { model.go(to: .newTerminal) } label: {
                        Label("新建终端", systemImage: "apple.terminal")
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .overlay {
            if !q.isEmpty, urgentSessions.isEmpty, urgentWins.isEmpty, items.isEmpty {
                ContentUnavailableView.search(text: q)
            } else if snap == nil, items.isEmpty, q.isEmpty {
                NotConnectedView()
            }
        }
        .easyRefresh {
            await model.refreshPulled()
            if showWindows { model.requestThumbnails(force: true) }
        }
    }

    @ViewBuilder
    private func row(for item: WorkspaceItem, query q: String, showHost: Bool) -> some View {
        switch item {
        case .liveApp(let app, _, let hostName, let pinned):
            VStack(spacing: 0) {
                AppRow(app: app, window: app.windows[0], showStatus: true, query: q, hostName: showHost ? hostName : "")
                ForEach(app.windows.dropFirst()) { w in
                    Divider().padding(.leading, 46).padding(.top, 10)
                    SubWindowRow(app: app, window: w, index: app.windows.firstIndex(where: { $0.windowID == w.windowID }) ?? 0)
                        .padding(.top, 10)
                }
            }
            .swipeActions(allowsFullSwipe: false) {
                if pinned, let snap = connected {
                    Button("移除") { PinnedApps.toggle(&pinnedRaw, host: snap.host, app: app) }.tint(.red)
                }
            }
        case .pinnedApp(let link, let computer):
            let offline = computer != nil && computer?.reach == .offline && !model.canWake(computer!)
            let host = computer?.name ?? link.hostName
            Button { model.open(app: link) } label: {
                HStack(spacing: 12) {
                    if connected?.host.hostID == link.hostID {
                        AppIconView(app: AppEntry(id: link.appID, name: link.appName), size: 32)
                            .opacity(0.6)
                    } else {
                        SavedAppIcon(link: link)
                            .frame(width: 32, height: 32)
                            .opacity(offline ? 0.45 : 0.75)
                    }
                    VStack(alignment: .leading, spacing: 2) {
                        Text(link.appName)
                            .font(.body.weight(.medium))
                            .foregroundStyle(offline ? Color.secondary : Color.primary)
                        if showHost {
                            if !host.isEmpty {
                                Text(host)
                                    .font(.subheadline)
                                    .foregroundStyle(Color.secondary)
                            }
                        } else {
                            Text(offline ? "已离线" : "未打开")
                                .font(.subheadline)
                                .foregroundStyle(Color.secondary)
                        }
                    }
                    Spacer(minLength: 0)
                }
            }
            .disabled(offline)
            .onAppear { if connected?.host.hostID == link.hostID { model.needIcon(link.appID) } }
            .swipeActions(allowsFullSwipe: false) {
                Button("移除") { PinnedApps.remove(&pinnedRaw, link) }.tint(.red)
            }
        case .liveTerminal(let s, _, let hostName):
            SessionRow(session: s, hostName: showHost ? hostName : "")
        case .savedTerminal(let t, let c):
            SavedTerminalRow(terminal: t, computer: c, showHost: showHost)
        }
    }

    private func remove(_ item: WorkspaceItem) {
        switch item {
        case .liveApp(let app, _, _, let pinned):
            if pinned, let snap = connected {
                PinnedApps.toggle(&pinnedRaw, host: snap.host, app: app)
            }
        case .pinnedApp(let link, _):
            PinnedApps.remove(&pinnedRaw, link)
        case .liveTerminal(let s, _, _):
            model.killTerminal(s)
        case .savedTerminal(let t, let c):
            SavedTerminals.remove(t.id, of: c.id)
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
    @Environment(\.menuPick) private var pick
    let terminal: SavedTerminal
    let computer: Computer
    var showHost = true

    var body: some View {
        let opening = model.wantedTerminal?.hostID == computer.id && model.wantedTerminal?.terminal.id == terminal.id
        Button { if !HoldGate.justHeld { model.open(terminal: terminal, on: computer) } } label: {
            HStack(spacing: 12) {
                Image(systemName: "apple.terminal")
                    .font(.title3)
                    .foregroundStyle(Color.accentColor)
                    .frame(width: 32)
                VStack(alignment: .leading, spacing: 2) {
                    Text(terminal.name).foregroundStyle(Color.primary)
                    let state = opening && model.waking[computer.id] != nil ? "正在唤醒电脑…" : "上次开着"
                    Text(!showHost || computer.name.isEmpty ? state : "\(computer.name) · \(state)")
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
        // Holding it opens its menu, only when let go without dragging: a pull that starts on a row
        // is the list's to refresh.
        .holdMenu {
            Button(role: .destructive) { pick { SavedTerminals.remove(terminal.id, of: computer.id) } } label: { Label("从列表移除", systemImage: "trash") }
        }
    }
}

/// One of the connected computer's terminals: what runs in it, and what an AI in it is doing.
private struct SessionRow: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.menuPick) private var pick
    let session: TermSession
    var hostName = ""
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
        // A button rather than a NavigationLink: letting go of a hold that opened the row's menu
        // must not also open the terminal.
        Button {
            if !HoldGate.justHeld { model.terminalPath.append(s) }
        } label: {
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
                    let detail = s.clients > 1 ? "\(s.doing) · \(s.clients) 台设备在用" : s.doing
                    Text([hostName, detail].filter { !$0.isEmpty }.joined(separator: " · "))
                        .font(.subheadline).foregroundStyle(Color.secondary)
                }
                Spacer(minLength: 0)
                if let st = model.status(of: s) {
                    AIStatusBadge(status: st)
                }
                Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(.tertiary)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .swipeActions {
            // Not .destructive: that takes the row away before the answer.
            Button("结束") { ending = true }.tint(.red)
        }
        .holdMenu {
            Button {
                pick {
                    if kept { SavedTerminals.remove(s.sessionID, of: host) } else if let snap = model.snapshot { SavedTerminals.add(s.sessionID, in: snap) }
                }
            } label: { Label(kept ? "不留在列表" : "留在列表", systemImage: kept ? "pin.slash" : "pin") }
            Button(role: .destructive) { pick { ending = true } } label: { Label("结束这个终端", systemImage: "xmark.circle") }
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

/// 打开电脑应用: lists open apps and all installed apps on the connected computer so any app can be
/// launched or jumped to straight from 工作台.
struct LaunchAppSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let host: AppPicking
    @State private var query = ""

    private var q: String { query.trimmingCharacters(in: .whitespaces) }
    private func match(_ s: String...) -> Bool { q.isEmpty || s.contains { $0.localizedCaseInsensitiveContains(q) } }

    var body: some View {
        let snap = model.connection.phase == .connected && model.snapshot?.host.hostID == host.id ? model.snapshot : nil
        let running = (snap?.apps ?? [])
            .filter { $0.category != "terminal" && !$0.windows.isEmpty && match($0.name) }
            .sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
        let openIDs = Set((snap?.apps ?? []).filter { !$0.windows.isEmpty }.map(\.id))
        let installed = model.installedApps
            .filter { !openIDs.contains($0.id) && match($0.name) }
            .sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }

        NavigationStack {
            List {
                if !running.isEmpty {
                    Section("正在运行") {
                        ForEach(running) { app in
                            Button {
                                if let w = app.windows.first {
                                    model.show(app, w)
                                }
                                dismiss()
                            } label: {
                                HStack(spacing: 12) {
                                    AppIconView(app: app, size: 30)
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(app.name).foregroundStyle(.primary)
                                        Text(app.windows.count == 1 ? (app.windows[0].title.isEmpty ? "1 个窗口" : app.windows[0].title) : "\(app.windows.count) 个窗口")
                                            .font(.subheadline).foregroundStyle(.secondary).lineLimit(1)
                                    }
                                }
                            }
                        }
                    }
                }
                if !installed.isEmpty {
                    Section("已安装") {
                        ForEach(installed) { app in
                            Button {
                                model.open(app: RemoteAppLink(hostID: host.id, hostName: host.name, appID: app.id, appName: app.name))
                                dismiss()
                            } label: {
                                HStack(spacing: 12) {
                                    AppIconView(app: AppEntry(id: app.id, name: app.name), size: 30)
                                    Text(app.name).foregroundStyle(.primary)
                                }
                            }
                            .onAppear { model.needIcon(app.id) }
                        }
                    }
                }
            }
            .overlay {
                if running.isEmpty && installed.isEmpty {
                    if !q.isEmpty {
                        ContentUnavailableView.search(text: q)
                    } else {
                        ContentUnavailableView("正在读取应用…", systemImage: "square.grid.2x2")
                    }
                }
            }
            .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "搜索应用")
            .navigationTitle("打开应用")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .principal) {
                    VStack(spacing: 0) {
                        Text("打开应用").font(.headline)
                        if !host.name.isEmpty {
                            Text(host.name).font(.caption).foregroundStyle(Color.secondary).lineLimit(1)
                        }
                    }
                }
                ToolbarItem(placement: .confirmationAction) { Button("完成") { dismiss() } }
            }
        }
        .onAppear {
            model.refreshState()
            model.requestInstalledApps()
        }
    }
}
