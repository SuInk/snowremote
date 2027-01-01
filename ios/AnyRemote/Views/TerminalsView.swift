import SwiftUI

/// Local-only preferences for the unified 工作台 tab.
enum WorkspacePrefs {
    /// Whether app windows are shown alongside terminals in 工作台.
    static let showWindowsKey = "workspaceShowWindows"
    /// Whether waiting-for-reply reminders (等你处理 & badge) are shown in 工作台.
    static let showUrgentKey = "workspaceShowUrgent"
    static let groupByKey = "workspaceGroupBy"
    static let customGroupsKey = "workspaceCustomGroups"
    static let groupOfKey = "workspaceGroupOf"
    static let foldedGroupsKey = "workspaceFoldedGroups"
}

/// Exclude deleted apps from the automatic list even after removing the last pin.
/// RemoteAppLink.id scopes each removal to a single computer.
enum WorkspaceRemovedApps {
    static let key = "workspaceRemovedApps"

    static func ids(_ raw: String) -> Set<String> {
        (try? JSONDecoder().decode(Set<String>.self, from: Data(raw.utf8))) ?? []
    }

    static func set(_ removed: Bool, _ link: RemoteAppLink, in raw: inout String) {
        var all = ids(raw)
        if removed { all.insert(link.id) } else { all.remove(link.id) }
        if let data = try? JSONEncoder().encode(all.sorted()) {
            raw = String(decoding: data, as: UTF8.self)
        }
    }
}

enum WorkspaceGroupBy: String, CaseIterable {
    case custom = "custom"
    case byType = "type"
    case byComputer = "computer"
    case none = "none"

    var title: String {
        switch self {
        case .custom: return "我的分组"
        case .byType: return "按类型分组"
        case .byComputer: return "按电脑分组"
        case .none: return "不分组"
        }
    }
}

/// Keep the presented menu independent of AppModel's window, thumbnail and latency updates.
/// The actions write to the same page settings for the lifetime of this toolbar item.
struct WorkspaceGroupingMenu: View, Equatable {
    let grouping: WorkspaceGroupBy
    let showUrgent: Bool
    let canSelect: Bool
    let setGrouping: (WorkspaceGroupBy) -> Void
    let setUrgent: (Bool) -> Void
    let arrange: () -> Void

    nonisolated static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.grouping == rhs.grouping && lhs.showUrgent == rhs.showUrgent && lhs.canSelect == rhs.canSelect
    }

    var body: some View {
        Menu {
            Picker("分组方式", selection: Binding(get: { grouping }, set: setGrouping)) {
                ForEach(WorkspaceGroupBy.allCases, id: \.self) { mode in
                    Text(mode.title).tag(mode)
                }
            }
            Divider()
            Toggle(isOn: Binding(get: { showUrgent }, set: setUrgent)) {
                Label("待回复提醒", systemImage: showUrgent ? "bell.badge" : "bell.slash")
            }
            if canSelect {
                Divider()
                Button(action: arrange) { Label("排序和多选", systemImage: "checklist") }
            }
        } label: {
            Image(systemName: "checklist")
        }
        .accessibilityLabel("分组、提醒与选择")
    }
}

enum WorkspaceLayout {
    static func terminalID(_ session: String, host: String) -> String { "saved:\(host):\(session)" }

    /// Older versions used a second key while a saved terminal was connected.
    static func groups(_ stored: [String: String], aliases: [String: String]) -> [String: String] {
        var map = stored
        for (old, id) in aliases {
            if let group = map.removeValue(forKey: old), map[id] == nil { map[id] = group }
        }
        return map
    }

    static func assigning(_ ids: [String], to group: String?, in groups: [String: String]) -> [String: String] {
        var map = groups
        for id in ids { map[id] = group }
        return map
    }

    /// Reorder just the section being dragged, keeping other groups and offline items in place.
    static func moving(_ section: [String], from: IndexSet, to: Int, in order: [String]) -> [String] {
        let members = Set(section)
        var moved = section
        moved.move(fromOffsets: from, toOffset: to)
        var next = moved.makeIterator()
        return order.map { members.contains($0) ? (next.next() ?? $0) : $0 }
    }
}

/// One item in the user-curated 工作台 list (across any computer).
enum WorkspaceItem: Identifiable {
    case liveApp(AppEntry, hostID: String, hostName: String)
    case pinnedApp(RemoteAppLink, computer: Computer?)
    case liveTerminal(TermSession, hostID: String, hostName: String)
    case savedTerminal(SavedTerminal, computer: Computer)

    var id: String {
        switch self {
        case .liveApp(let app, let hostID, _): "app:\(hostID):\(app.id)"
        case .pinnedApp(let link, _): "app:\(link.hostID):\(link.appID)"
        case .liveTerminal(let s, let host, _): WorkspaceLayout.terminalID(s.sessionID, host: host)
        case .savedTerminal(let t, let c): WorkspaceLayout.terminalID(t.id, host: c.id)
        }
    }

    var appLink: RemoteAppLink? {
        switch self {
        case .liveApp(let app, let hostID, let hostName):
            return RemoteAppLink(hostID: hostID, hostName: hostName, appID: app.id, appName: app.name)
        case .pinnedApp(var link, let computer):
            link.hostName = computer?.name ?? link.hostName
            return link
        case .liveTerminal, .savedTerminal: return nil
        }
    }

    var name: String {
        switch self {
        case .liveApp(let app, _, _): app.name
        case .pinnedApp(let link, _): link.appName
        case .liveTerminal(let session, _, _): session.title.isEmpty ? "终端" : session.title
        case .savedTerminal(let terminal, _): terminal.name
        }
    }

    var detail: String {
        switch self {
        case .liveApp(let app, _, _):
            let title = app.windows.first?.title ?? ""
            return title.isEmpty || title == app.name ? "窗口" : title
        case .pinnedApp: return "未打开"
        case .liveTerminal(let session, _, _): return session.doing
        case .savedTerminal: return "上次打开"
        }
    }

    var hostID: String {
        switch self {
        case .liveApp(_, let hostID, _): hostID
        case .pinnedApp(let link, _): link.hostID
        case .liveTerminal(_, let hostID, _): hostID
        case .savedTerminal(_, let c): c.id
        }
    }

    var hostName: String {
        switch self {
        case .liveApp(_, _, let hostName): hostName
        case .pinnedApp(let link, let c): c?.name ?? link.hostName
        case .liveTerminal(_, _, let hostName): hostName
        case .savedTerminal(_, let c): c.name
        }
    }
}

/// Freeze the selection when asking. Removing shortcuts must never end a live session.
struct WorkspaceDeletePlan {
    let apps: [RemoteAppLink]
    let terminals: [(host: String, id: String)]
    let skipped: Int
    var count: Int { apps.count + terminals.count }

    init(_ items: [WorkspaceItem]) {
        apps = items.compactMap(\.appLink)
        terminals = items.compactMap {
            guard case .savedTerminal(let terminal, let computer) = $0 else { return nil }
            return (computer.id, terminal.id)
        }
        skipped = items.count - apps.count - terminals.count
    }

    var title: String {
        count == 0 ? "没有可删除的项目" : "从工作台删除这 \(count) 项？"
    }

    var note: String {
        if count == 0 { return "运行中的终端会保留。如需结束，请退出多选后左滑终端。" }
        return "只从工作台移除，不会关闭电脑上的应用或终端。"
            + (skipped > 0 ? "另有 \(skipped) 个运行中的终端会保留。" : "")
    }
}

/// 工作台: flat user-curated list of apps and terminals across computers.
struct WorkspaceView: View {
    @EnvironmentObject private var model: AppModel
    @State private var query = ""
    @State private var searching = false
    @State private var editing = false
    @State private var picked: Set<String> = []
    @State private var addingWindows: AppPicking?
    @State private var launchingApps: AppPicking?
    @AppStorage(SavedTerminals.key) private var savedRaw = ""
    @AppStorage(WorkspaceRemovedApps.key) private var removedRaw = "[]"
    @AppStorage(PinnedApps.key) private var pinnedRaw = "[]"
    @AppStorage("workspaceFlatOrder") private var flatOrderRaw = "[]"
    @AppStorage(WorkspacePrefs.showWindowsKey) private var showWindows = true
    @AppStorage(WorkspacePrefs.showUrgentKey) private var showUrgent = true
    @AppStorage(WorkspacePrefs.groupByKey) private var groupByRaw = WorkspaceGroupBy.byType.rawValue
    @AppStorage(WorkspacePrefs.customGroupsKey) private var customGroupsRaw = "[]"
    @AppStorage(WorkspacePrefs.groupOfKey) private var groupOfRaw = "{}"
    @AppStorage(WorkspacePrefs.foldedGroupsKey) private var foldedRaw = "[]"
    @State private var groupNameInput = ""
    @State private var groupDialogOpen = false
    @State private var renamingGroup: String?
    @State private var pendingGroupItems: [String] = []
    @State private var deletingGroup: String?
    @State private var deletingApp: RemoteAppLink?
    @State private var deletion: WorkspaceDeletePlan?
    private var groupBy: WorkspaceGroupBy { WorkspaceGroupBy(rawValue: groupByRaw) ?? .byType }

    private var customGroups: [String] {
        (try? JSONDecoder().decode([String].self, from: Data(customGroupsRaw.utf8))) ?? []
    }

    private var terminalAliases: [String: String] {
        var aliases: [String: String] = [:]
        for (host, terminals) in SavedTerminals.decode(savedRaw) {
            for t in terminals { aliases["term:" + t.id] = WorkspaceLayout.terminalID(t.id, host: host) }
        }
        if let snap = connected {
            for s in snap.sessions { aliases["term:" + s.id] = WorkspaceLayout.terminalID(s.id, host: snap.host.hostID) }
        }
        return aliases
    }

    private var groupOf: [String: String] {
        let map = (try? JSONDecoder().decode([String: String].self, from: Data(groupOfRaw.utf8))) ?? [:]
        guard map.keys.contains(where: { $0.hasPrefix("term:") }) else { return map }
        return WorkspaceLayout.groups(map, aliases: terminalAliases)
    }

    private var foldedGroups: Set<String> {
        Set((try? JSONDecoder().decode([String].self, from: Data(foldedRaw.utf8))) ?? [])
    }

    private func saveCustomGroups(_ groups: [String]) {
        if let d = try? JSONEncoder().encode(groups), let s = String(data: d, encoding: .utf8) { customGroupsRaw = s }
    }

    private func saveGroupOf(_ map: [String: String]) {
        if let d = try? JSONEncoder().encode(map), let s = String(data: d, encoding: .utf8) { groupOfRaw = s }
    }

    private func saveFolded(_ set: Set<String>) {
        if let d = try? JSONEncoder().encode(Array(set)), let s = String(data: d, encoding: .utf8) { foldedRaw = s }
    }

    private func toggleFold(_ key: String) {
        var f = foldedGroups
        if f.contains(key) { f.remove(key) } else { f.insert(key) }
        saveFolded(f)
    }

    private func setEditing(_ active: Bool) {
        withAnimation {
            picked.removeAll()
            editing = active
        }
    }

    private func assign(_ ids: [String], to group: String?) {
        saveGroupOf(WorkspaceLayout.assigning(ids, to: group, in: groupOf))
        if group != nil || editing { groupByRaw = WorkspaceGroupBy.custom.rawValue }
        if editing {
            saveFolded(foldedGroups.subtracting([group ?? ""]))
            picked.removeAll()
        }
    }

    private func commitGroupDialog() {
        let name = groupNameInput.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !name.isEmpty else { return }
        var groups = customGroups
        if let old = renamingGroup {
            if old != name, let idx = groups.firstIndex(of: old) {
                if groups.contains(name) {
                    groups.remove(at: idx)
                } else {
                    groups[idx] = name
                }
                saveCustomGroups(groups)
                var map = groupOf
                for (k, v) in map where v == old { map[k] = name }
                saveGroupOf(map)
                var f = foldedGroups
                if f.remove(old) != nil { f.insert(name); saveFolded(f) }
            }
        } else {
            if !groups.contains(name) {
                groups.append(name)
                saveCustomGroups(groups)
            }
            if !pendingGroupItems.isEmpty {
                assign(pendingGroupItems, to: name)
            } else {
                groupByRaw = WorkspaceGroupBy.custom.rawValue
            }
        }
        renamingGroup = nil
        pendingGroupItems = []
        groupNameInput = ""
    }

    private func deleteCustomGroup(_ name: String) {
        saveCustomGroups(customGroups.filter { $0 != name })
        var map = groupOf
        for (k, v) in map where v == name { map.removeValue(forKey: k) }
        saveGroupOf(map)
        var f = foldedGroups
        if f.remove(name) != nil { saveFolded(f) }
    }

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
            let items = flatItems
            list(items)
                .environment(\.editMode, .constant(editing ? .active : .inactive))
                .navigationTitle(editing ? (picked.isEmpty ? "管理工作台" : "已选 \(picked.count) 项") : say("工作台", "Workspace"))
                .toolbarTitleDisplayMode(editing ? .inline : .inlineLarge)
                .toolbar {
                    if editing {
                        ToolbarItem(placement: .confirmationAction) {
                            Button("完成") { setEditing(false) }
                                .fontWeight(.semibold)
                        }
                    } else {
                        ToolbarItem(id: "workspace.search", placement: .topBarTrailing) {
                            SearchButton(label: "搜索工作台", searching: $searching)
                        }
                        ToolbarItem(id: "workspace.grouping", placement: .topBarTrailing) {
                            WorkspaceGroupingMenu(
                                grouping: groupBy, showUrgent: showUrgent, canSelect: canSelect(items),
                                setGrouping: { groupByRaw = $0.rawValue }, setUrgent: { showUrgent = $0 },
                                arrange: { setEditing(true) }
                            ).equatable()
                        }
                        if connected != nil || !model.computers.mine.isEmpty {
                            ToolbarItem(id: "workspace.add", placement: .topBarTrailing) {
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
                                    Section {
                                        Button {
                                            renamingGroup = nil
                                            pendingGroupItems = []
                                            groupNameInput = ""
                                            groupDialogOpen = true
                                        } label: {
                                            Label("新建分组", systemImage: "folder.badge.plus")
                                        }
                                    }
                                } label: {
                                    Image(systemName: "plus")
                                }
                                .accessibilityLabel("添加应用、终端或分组")
                            }
                        }
                    }
                }
                .alert(renamingGroup == nil ? "新建分组" : "重命名分组", isPresented: $groupDialogOpen) {
                    TextField("分组名称", text: $groupNameInput)
                    Button("取消", role: .cancel) {
                        renamingGroup = nil
                        pendingGroupItems = []
                    }
                    Button(renamingGroup == nil ? "创建" : "保存") { commitGroupDialog() }
                        .disabled(groupNameInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
                .alert("删除分组「\(deletingGroup ?? "")」？", isPresented: Binding(get: { deletingGroup != nil }, set: { if !$0 { deletingGroup = nil } })) {
                    Button("取消", role: .cancel) {}
                    Button("删除", role: .destructive) {
                        if let g = deletingGroup { deleteCustomGroup(g) }
                    }
                } message: {
                    Text("分组内的应用和终端不会被删除，会移回未分组。")
                }
                .alert("从工作台删除「\(deletingApp?.appName ?? "")」？", isPresented: Binding(
                    get: { deletingApp != nil }, set: { if !$0 { deletingApp = nil } }
                ), presenting: deletingApp) { link in
                    Button("取消", role: .cancel) {}
                    Button("删除", role: .destructive) { removeApp(link) }
                } message: { link in
                    Text("只从工作台移除，不会关闭「\(link.hostName.isEmpty ? "电脑" : link.hostName)」上的应用。")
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
        let ids = (try? JSONDecoder().decode([String].self, from: Data(flatOrderRaw.utf8))) ?? []
        guard ids.contains(where: { $0.hasPrefix("term:") }) else { return ids }
        let aliases = terminalAliases
        var seen: Set<String> = []
        return ids.map { aliases[$0] ?? $0 }.filter { seen.insert($0).inserted }
    }

    private func saveOrder(_ ids: [String]) {
        if let data = try? JSONEncoder().encode(ids), let s = String(data: data, encoding: .utf8) {
            flatOrderRaw = s
        }
    }

    private var workspaceApps: [AppEntry] {
        guard showWindows, let snap = connected, snap.host.hasGUI else { return [] }
        let removed = WorkspaceRemovedApps.ids(removedRaw)
        return snap.apps.filter {
            $0.category != "terminal" && !removed.contains(snap.host.hostID + "/" + $0.id)
        }
    }

    private func canSelect(_ items: [WorkspaceItem]) -> Bool {
        if !items.isEmpty { return true }
        guard showUrgent, let snap = connected else { return false }
        return snap.sessions.contains { $0.running } || workspaceApps.contains { app in
            app.windows.contains { model.status(of: $0)?.needsYou == true }
        }
    }

    private var flatItems: [WorkspaceItem] {
        let snap = connected
        let here = snap?.host.hostID ?? ""
        let hereName = snap.map(name(of:)) ?? ""
        let openApps = workspaceApps.filter { !$0.windows.isEmpty }
        let openByID = Dictionary(uniqueKeysWithValues: openApps.map { ($0.id, $0) })

        let urgentWinIDs = Set(openApps.flatMap { app in
            app.windows.filter { showUrgent && model.status(of: $0)?.needsYou == true }.map(\.windowID)
        })
        let sessions = (snap?.sessions ?? []).filter { $0.running && (!showUrgent || model.status(of: $0)?.needsYou != true) }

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
                        items.append(.liveApp(copy, hostID: here, hostName: hereName))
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
                    items.append(.liveApp(copy, hostID: here, hostName: hereName))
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
        return ManualOrder.apply(items, savedOrder(), id: \.id)
    }

    /// Other saved computers besides the currently connected one, online first while preserving list order.
    private var otherComputers: [Computer] {
        let here = connected?.host.hostID ?? ""
        let others = model.computers.mine.filter { $0.id != here }
        return others.filter { $0.reach != .offline } + others.filter { $0.reach == .offline }
    }

    /// Group an app once even when several of its windows need attention.
    private func reminderItems(_ sessions: [TermSession], _ windows: [(AppEntry, WindowInfo)],
                               host: String, name: String, excluding items: [WorkspaceItem]) -> [WorkspaceItem] {
        guard showUrgent else { return [] }
        var seen = Set(items.map(\.id))
        var result = sessions.map { WorkspaceItem.liveTerminal($0, hostID: host, hostName: name) }
        for (app, window) in windows {
            var copy = app
            copy.windows = [window]
            let item = WorkspaceItem.liveApp(copy, hostID: host, hostName: name)
            if seen.insert(item.id).inserted { result.append(item) }
        }
        return result
    }

    private func list(_ items: [WorkspaceItem]) -> some View {
        let snap = connected
        let q = query.trimmingCharacters(in: .whitespaces)
        let windowsEnabled = showWindows && (snap?.host.hasGUI ?? false)
        let apps = workspaceApps
        let urgentSessions = (snap?.sessions ?? []).filter { $0.running && model.status(of: $0)?.needsYou == true && match(Self.title($0)) }
        let urgentWins: [(AppEntry, WindowInfo)] = apps.flatMap { app in
            app.windows.filter { model.status(of: $0)?.needsYou == true }.map { (app, $0) }
        }.filter { match($0.0.name, $0.1.title) }
        let hereName = snap.map(name(of:)) ?? ""
        let here = snap?.host.hostID ?? ""
        let reminders = reminderItems(urgentSessions, urgentWins, host: here, name: hereName, excluding: items)
        let ids = Set(items.map(\.id)).union(reminders.map(\.id))

        return List {
            if let snap, windowsEnabled, PermissionBanner.needed(snap.host) {
                Section {
                    PermissionBanner(host: snap.host)
                }
                .listRowInsets(EdgeInsets(top: 4, leading: 0, bottom: 4, trailing: 0))
                .listRowBackground(Color.clear)
            }

            if showUrgent, editing ? !reminders.isEmpty : (!urgentSessions.isEmpty || !urgentWins.isEmpty) {
                Section("待处理") {
                    // Keep each window's identity across the transition, with just one selectable row per app.
                    let shown = editing ? reminders.compactMap { item -> (AppEntry, WindowInfo)? in
                        guard case .liveApp(let app, _, _) = item, let window = app.windows.first else { return nil }
                        return (app, window)
                    } : urgentWins
                    ForEach(urgentSessions) { session in
                        SessionRow(session: session, hostName: hereName)
                            .modifier(selection(for: .liveTerminal(session, hostID: here, hostName: hereName),
                                                first: session.id == urgentSessions.first?.id,
                                                last: shown.isEmpty && session.id == urgentSessions.last?.id))
                    }
                    ForEach(shown, id: \.1.windowID) { app, w in
                        let item = WorkspaceItem.liveApp(app, hostID: here, hostName: hereName)
                        AppRow(app: app, window: w, showStatus: true, query: q, hostName: hereName)
                            .swipeActions { deleteButton(item) }
                            .modifier(selection(for: item, first: urgentSessions.isEmpty && w.windowID == shown.first?.1.windowID,
                                                last: w.windowID == shown.last?.1.windowID))
                    }
                }
            }

            if !items.isEmpty || (groupBy == .custom && !customGroups.isEmpty && q.isEmpty) {
                if groupBy == .none {
                    Section { rows(items, query: q) }
                } else if groupBy == .custom {
                    let groups = customGroups
                    let map = groupOf
                    let folded = foldedGroups
                    ForEach(groups, id: \.self) { g in
                        let gItems = items.filter { map[$0.id] == g }
                        if q.isEmpty || !gItems.isEmpty {
                            let open = !folded.contains(g) || !q.isEmpty
                            Section {
                                if open {
                                    if gItems.isEmpty {
                                        Text("暂无项目，长按应用或终端可移入此分组")
                                            .font(.footnote)
                                            .foregroundStyle(.secondary)
                                    } else {
                                        rows(gItems, query: q)
                                    }
                                }
                            } header: {
                                HStack(spacing: 6) {
                                    Button {
                                        withAnimation(.snappy) { toggleFold(g) }
                                    } label: {
                                        HStack(spacing: 4) {
                                            Text("\(g) \(gItems.count)")
                                            Image(systemName: open ? "chevron.down" : "chevron.right")
                                                .font(.caption2.weight(.semibold))
                                        }
                                        .foregroundStyle(.secondary)
                                    }
                                    .buttonStyle(.plain)
                                    Spacer()
                                    Menu {
                                        Button {
                                            renamingGroup = g
                                            pendingGroupItems = []
                                            groupNameInput = g
                                            groupDialogOpen = true
                                        } label: {
                                            Label("重命名", systemImage: "pencil")
                                        }
                                        Button(role: .destructive) {
                                            deletingGroup = g
                                        } label: {
                                            Label("删除分组", systemImage: "trash")
                                        }
                                    } label: {
                                        Image(systemName: "ellipsis")
                                            .font(.subheadline)
                                            .foregroundStyle(.secondary)
                                            .frame(width: 28, height: 24)
                                            .contentShape(Rectangle())
                                    }
                                }
                                .textCase(nil)
                            }
                        }
                    }
                    let ungrouped = items.filter {
                        guard let g = map[$0.id] else { return true }
                        return !groups.contains(g)
                    }
                    if !ungrouped.isEmpty {
                        let ungroupedOpen = !folded.contains("") || !q.isEmpty
                        Section {
                            if ungroupedOpen {
                                rows(ungrouped, query: q)
                            }
                        } header: {
                            if !groups.isEmpty {
                                Button {
                                    withAnimation(.snappy) { toggleFold("") }
                                } label: {
                                    HStack(spacing: 4) {
                                        Text("未分组 \(ungrouped.count)")
                                        Image(systemName: ungroupedOpen ? "chevron.down" : "chevron.right")
                                            .font(.caption2.weight(.semibold))
                                    }
                                    .foregroundStyle(.secondary)
                                }
                                .buttonStyle(.plain)
                                .textCase(nil)
                            }
                        }
                    }
                } else if groupBy == .byType {
                    let appItems = items.filter {
                        if case .liveApp = $0 { return true }
                        if case .pinnedApp = $0 { return true }
                        return false
                    }
                    let termItems = items.filter {
                        if case .liveTerminal = $0 { return true }
                        if case .savedTerminal = $0 { return true }
                        return false
                    }
                    if !appItems.isEmpty {
                        Section("应用") {
                            rows(appItems, query: q)
                        }
                    }
                    if !termItems.isEmpty {
                        Section("终端") {
                            rows(termItems, query: q)
                        }
                    }
                } else {
                    let hostOrder = items.reduce(into: [String]()) { if !$0.contains($1.hostID) { $0.append($1.hostID) } }
                    ForEach(hostOrder, id: \.self) { hostID in
                        let groupItems = items.filter { $0.hostID == hostID }
                        let title = groupItems.first?.hostName.isEmpty == false ? groupItems.first!.hostName : "设备"
                        Section(title) {
                            rows(groupItems, query: q, showHost: false)
                        }
                    }
                }
            } else if !editing, q.isEmpty, let snap {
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
        .animation(.default, value: editing)
        .toolbar(editing ? .hidden : .automatic, for: .tabBar)
        .toolbar {
            if editing {
                ToolbarItem(placement: .topBarLeading) {
                    let all = !ids.isEmpty && ids.isSubset(of: picked)
                    Button(all ? "全不选" : "全选") { picked = all ? [] : ids }
                        .disabled(ids.isEmpty)
                }
            }
        }
        .safeAreaInset(edge: .bottom) {
            if editing {
                ArrangeActions(empty: picked.isEmpty, delete: {
                    deletion = WorkspaceDeletePlan((items + reminders).filter { picked.contains($0.id) })
                }) {
                    CardSubmenu(title: "移到分组", symbol: "folder") {
                        groupActions(for: Array(picked))
                    }
                }
                .alert(deletion?.title ?? "", isPresented: Binding(
                    get: { deletion != nil }, set: { if !$0 { deletion = nil } }
                ), presenting: deletion) { plan in
                    if plan.count > 0 {
                        Button("删除", role: .destructive) {
                            for link in plan.apps { removeApp(link) }
                            for terminal in plan.terminals { SavedTerminals.remove(terminal.id, of: terminal.host) }
                            picked.removeAll()
                        }
                    }
                    Button(plan.count == 0 ? "好" : "取消", role: .cancel) {}
                } message: { plan in
                    Text(plan.note)
                }
            }
        }
        .onChange(of: ids) { _, current in
            picked.formIntersection(current)
            if editing && current.isEmpty { setEditing(false) }
        }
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
    private func groupActions(for ids: [String]) -> some View {
        let map = groupOf
        ForEach(customGroups, id: \.self) { group in
            let current = !ids.isEmpty && ids.allSatisfy { map[$0] == group }
            Button {
                assign(ids, to: current && !editing ? nil : group)
            } label: {
                if current { Label(group, systemImage: "checkmark") }
                else { Text(group) }
            }
            .disabled(editing && current)
        }
        if ids.contains(where: { map[$0] != nil }) {
            Button { assign(ids, to: nil) } label: {
                if editing { CardMenuChoice(title: "不分组") }
                else { Label("移出分组", systemImage: "folder.badge.minus") }
            }
        }
        Divider()
        Button {
            renamingGroup = nil
            pendingGroupItems = ids
            groupNameInput = ""
            groupDialogOpen = true
        } label: {
            Label("新建分组…", systemImage: "folder.badge.plus")
        }
    }

    private func rows(_ items: [WorkspaceItem], query: String, showHost: Bool = true) -> some View {
        ForEach(items) { item in
            row(for: item, query: query, showHost: showHost)
                .modifier(selection(for: item, showHost: showHost, first: item.id == items.first?.id, last: item.id == items.last?.id))
        }
        .onMove { from, to in
            let saved = savedOrder()
            let known = Set(saved)
            let order = saved + flatItems.map(\.id).filter { !known.contains($0) }
            saveOrder(WorkspaceLayout.moving(items.map(\.id), from: from, to: to, in: order))
        }
    }

    /// Leave the original row mounted so icons, badges and previews move together with the tick.
    private func selection(for item: WorkspaceItem, showHost: Bool = true, first: Bool, last: Bool) -> some ViewModifier {
        let label = [item.name, showHost ? item.hostName : "", item.detail].filter { !$0.isEmpty }.joined(separator: ", ")
        return WorkspaceCard(first: first, last: last, selection: ArrangeCard(
            on: editing, name: label, picked: picked.contains(item.id), draggable: false,
            toggle: { if picked.remove(item.id) == nil { picked.insert(item.id) } }))
    }

    @ViewBuilder
    private func row(for item: WorkspaceItem, query q: String, showHost: Bool) -> some View {
        Group {
            switch item {
            case .liveApp(let app, _, let hostName):
                VStack(spacing: 0) {
                    AppRow(app: app, window: app.windows[0], showStatus: showUrgent, query: q, hostName: showHost ? hostName : "")
                    ForEach(app.windows.dropFirst()) { w in
                        Divider().padding(.leading, 46).padding(.top, 10)
                        SubWindowRow(app: app, window: w, index: app.windows.firstIndex(where: { $0.windowID == w.windowID }) ?? 0)
                            .padding(.top, 10)
                    }
                }
                .swipeActions { deleteButton(item) }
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
                .swipeActions { deleteButton(item) }
            case .liveTerminal(let s, _, let hostName):
                SessionRow(session: s, hostName: showHost ? hostName : "")
            case .savedTerminal(let t, let c):
                SavedTerminalRow(terminal: t, computer: c, showHost: showHost)
            }
        }
        .contextMenu {
            Menu { groupActions(for: [item.id]) } label: {
                Label("移到分组", systemImage: "folder")
            }
        }
    }

    private func deleteButton(_ item: WorkspaceItem) -> some View {
        // A destructive swipe button would animate the row away before confirmation.
        Button("删除") { deletingApp = item.appLink }.tint(.red)
            .accessibilityHint("从工作台移除，不会关闭电脑上的应用")
    }

    private func removeApp(_ link: RemoteAppLink) {
        WorkspaceRemovedApps.set(true, link, in: &removedRaw)
        PinnedApps.remove(&pinnedRaw, link)
    }
}

/// The list owns the reorder handle. Inset its background too, leaving the tick outside the group.
private struct WorkspaceCard: ViewModifier {
    let first: Bool
    let last: Bool
    let selection: ArrangeCard

    func body(content: Content) -> some View {
        content
            .padding(.leading, 16)
            .modifier(selection)
            .listRowInsets(EdgeInsets(top: 12, leading: 0, bottom: 12, trailing: 16))
            .listRowBackground(
                UnevenRoundedRectangle(topLeadingRadius: first ? 24 : 0, bottomLeadingRadius: last ? 24 : 0)
                    .fill(Color(uiColor: .secondarySystemGroupedBackground))
                    .padding(.leading, selection.on ? tickWidth : 0)
                    .animation(.default, value: selection.on)
            )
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
                    let state = opening && model.waking[computer.id] != nil ? "正在唤醒电脑…" : "上次打开"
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
            } label: { Label(kept ? "取消固定在列表" : "固定在列表", systemImage: kept ? "pin.slash" : "pin") }
            Button(role: .destructive) { pick { ending = true } } label: { Label("结束终端", systemImage: "xmark.circle") }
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
            Text("该终端内正在运行的进程将一并终止。")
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
