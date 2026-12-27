import SwiftUI

/// Local-only preferences for the unified 工作台 tab.
enum WorkspacePrefs {
    /// Whether app windows are shown alongside terminals in 工作台.
    static let showWindowsKey = "workspaceShowWindows"
}

/// User-defined custom groups in 工作台: can hold terminals and apps from any computer.
struct WorkspaceGroup: Codable, Identifiable, Equatable {
    var id: String
    var name: String
    var items: [String] // item keys: "t:<hostID>:<sessionID>" or "a:<hostID>:<appID>"
}

enum WorkspaceGroups {
    static let key = "workspaceCustomGroups"

    static func terminalKey(host: String, sessionID: String) -> String { "t:\(host):\(sessionID)" }
    static func appKey(host: String, appID: String) -> String { "a:\(host):\(appID)" }

    static func decode(_ raw: String) -> [WorkspaceGroup] {
        (try? JSONDecoder().decode([WorkspaceGroup].self, from: Data(raw.utf8))) ?? []
    }

    static func encode(_ groups: [WorkspaceGroup]) -> String {
        (try? String(data: JSONEncoder().encode(groups), encoding: .utf8)) ?? "[]"
    }

    @discardableResult
    static func addGroup(_ raw: inout String, name: String) -> WorkspaceGroup? {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        var list = decode(raw)
        let g = WorkspaceGroup(id: UUID().uuidString, name: trimmed, items: [])
        list.append(g)
        raw = encode(list)
        return g
    }

    static func renameGroup(_ raw: inout String, id: String, name: String) {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        var list = decode(raw)
        if let i = list.firstIndex(where: { $0.id == id }) {
            list[i].name = trimmed
            raw = encode(list)
        }
    }

    static func deleteGroup(_ raw: inout String, id: String) {
        let list = decode(raw).filter { $0.id != id }
        raw = encode(list)
    }

    static func assign(_ raw: inout String, itemKey: String, toGroup groupID: String?) {
        var list = decode(raw)
        for i in list.indices {
            list[i].items.removeAll { $0 == itemKey }
        }
        if let groupID, let i = list.firstIndex(where: { $0.id == groupID }) {
            list[i].items.append(itemKey)
        }
        raw = encode(list)
    }

    static func groupID(of itemKey: String, in raw: String) -> String? {
        decode(raw).first { $0.items.contains(itemKey) }?.id
    }

    static func assignedKeys(in raw: String) -> Set<String> {
        Set(decode(raw).flatMap(\.items))
    }
}

/// Context-menu submenu for assigning any terminal or app row to a custom 工作台 group.
struct WorkspaceGroupMenu: View {
    @AppStorage(WorkspaceGroups.key) private var groupsRaw = "[]"
    let itemKey: String
    let onCreateNew: () -> Void

    var body: some View {
        let groups = WorkspaceGroups.decode(groupsRaw)
        let current = WorkspaceGroups.groupID(of: itemKey, in: groupsRaw)
        Menu {
            ForEach(groups) { g in
                Button {
                    WorkspaceGroups.assign(&groupsRaw, itemKey: itemKey, toGroup: g.id)
                } label: {
                    if current == g.id {
                        Label(g.name, systemImage: "checkmark")
                    } else {
                        Text(g.name)
                    }
                }
            }
            if !groups.isEmpty { Divider() }
            Button { onCreateNew() } label: {
                Label("新建分组…", systemImage: "folder.badge.plus")
            }
            if current != nil {
                Divider()
                Button(role: .destructive) {
                    WorkspaceGroups.assign(&groupsRaw, itemKey: itemKey, toGroup: nil)
                } label: {
                    Label("移出分组", systemImage: "folder.badge.minus")
                }
            }
        } label: {
            Label("移到分组", systemImage: "folder")
        }
    }
}

/// 工作台: unified view of terminals and (optionally) app windows — every item clearly shows which
/// computer it belongs to, with custom user groups and custom app pinning across computers.
struct WorkspaceView: View {
    @EnvironmentObject private var model: AppModel
    @State private var query = ""
    @State private var searching = false
    @State private var addingForHost: AppPicking?
    @State private var groupAlert: GroupAlert?
    @State private var groupNameInput = ""
    @AppStorage(SavedTerminals.key) private var savedRaw = ""
    @AppStorage(PinnedApps.key) private var pinnedRaw = "[]"
    @AppStorage(PinnedApps.recentKey) private var recentRaw = "[]"
    @AppStorage("terminalOrder") private var sort: ListSort = .manual
    @AppStorage(ManualOrder.key) private var orderRaw = ""
    @AppStorage(FoldedLists.key) private var foldedRaw = "[]"
    @AppStorage(WorkspacePrefs.showWindowsKey) private var showWindows = true
    @AppStorage(WorkspaceGroups.key) private var groupsRaw = "[]"

    private enum GroupAlert: Identifiable {
        case create(assignItemKey: String?)
        case rename(WorkspaceGroup)
        var id: String {
            switch self {
            case .create(let k): return "create:\(k ?? "")"
            case .rename(let g): return "rename:\(g.id)"
            }
        }
        var title: String {
            switch self {
            case .create: return "新建工作台分组"
            case .rename: return "重命名分组"
            }
        }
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
                .sheet(item: $addingForHost) { AddWindowsSheet(host: $0) }
                .alert(groupAlert?.title ?? "", isPresented: Binding(get: { groupAlert != nil }, set: { if !$0 { groupAlert = nil } })) {
                    TextField("分组名称", text: $groupNameInput)
                    Button("取消", role: .cancel) { groupAlert = nil }
                    Button("确定") {
                        let alert = groupAlert
                        groupAlert = nil
                        switch alert {
                        case .create(let itemKey):
                            if let created = WorkspaceGroups.addGroup(&groupsRaw, name: groupNameInput), let itemKey {
                                WorkspaceGroups.assign(&groupsRaw, itemKey: itemKey, toGroup: created.id)
                            }
                        case .rename(let g):
                            WorkspaceGroups.renameGroup(&groupsRaw, id: g.id, name: groupNameInput)
                        case nil: break
                        }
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

    private func startNewGroup(assigning itemKey: String? = nil) {
        groupNameInput = ""
        groupAlert = .create(assignItemKey: itemKey)
    }

    private var workspaceMenu: some View {
        let snap = connected
        let hasResized = showWindows && (snap?.host.resizedWindows ?? 0) > 0
        return Menu {
            Button { startNewGroup() } label: {
                Label("新建分组…", systemImage: "folder.badge.plus")
            }
            if let snap, snap.host.hasGUI {
                Button { addingForHost = AppPicking(id: snap.host.hostID, name: name(of: snap)) } label: {
                    Label("添加应用…", systemImage: "plus.app")
                }
            }
            Toggle(isOn: $showWindows) {
                Label("显示应用窗口", systemImage: "macwindow")
            }
            if let snap {
                Divider()
                if showWindows && snap.host.hasGUI && snap.host.resizedWindows > 0 {
                    Button { model.restore(nil) } label: {
                        Label("还原 \(snap.host.resizedWindows) 个调整过的窗口", systemImage: "arrow.uturn.backward")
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

    private enum ResolvedItem: Identifiable {
        case liveTerminal(session: TermSession, hostName: String, key: String)
        case liveApp(app: AppEntry, windows: [WindowInfo], hostName: String, key: String)
        case pinnedClosedApp(link: RemoteAppLink, hostName: String, key: String)
        case savedTerminal(terminal: SavedTerminal, computer: Computer, hostName: String, key: String)
        case otherApp(link: RemoteAppLink, computer: Computer, hostName: String, key: String)

        var id: String {
            switch self {
            case .liveTerminal(_, _, let k), .liveApp(_, _, _, let k), .pinnedClosedApp(_, _, let k),
                 .savedTerminal(_, _, _, let k), .otherApp(_, _, _, let k):
                return k
            }
        }
    }

    @ViewBuilder
    private func renderResolved(_ item: ResolvedItem, query q: String) -> some View {
        switch item {
        case .liveTerminal(let s, let hostName, let key):
            SessionRow(session: s, computerName: hostName, groupKey: key) { startNewGroup(assigning: $0) }
        case .liveApp(let app, let ws, let hostName, let key):
            VStack(spacing: 0) {
                AppRow(app: app, window: ws[0], showStatus: true, query: q, computerName: hostName, groupKey: key) { startNewGroup(assigning: $0) }
                ForEach(ws.dropFirst()) { w in
                    Divider().padding(.leading, 46).padding(.top, 10)
                    SubWindowRow(app: app, window: w, index: app.windows.firstIndex(where: { $0.windowID == w.windowID }) ?? 0)
                        .padding(.top, 10)
                }
            }
        case .pinnedClosedApp(let link, let hostName, let key):
            Button { model.open(app: link) } label: {
                HStack(spacing: 12) {
                    AppIconView(app: AppEntry(id: link.appID, name: link.appName), size: 32)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(link.appName).font(.body.weight(.semibold)).foregroundStyle(.primary)
                        Text("\(hostName) · 未打开，点一下启动").font(.subheadline).foregroundStyle(.secondary).lineLimit(1)
                    }
                    Spacer()
                }
            }
            .contextMenu {
                WorkspaceGroupMenu(itemKey: key) { startNewGroup(assigning: key) }
                Divider()
                Button(role: .destructive) { PinnedApps.remove(&pinnedRaw, link) } label: {
                    Label("从工作台移除", systemImage: "minus.circle")
                }
            }
        case .savedTerminal(let t, let c, let hostName, let key):
            SavedTerminalRow(terminal: t, computer: c, computerName: hostName, groupKey: key) { startNewGroup(assigning: $0) }
        case .otherApp(let link, let c, let hostName, let key):
            Button { model.open(app: link) } label: {
                HStack(spacing: 12) {
                    SavedAppIcon(link: link)
                        .frame(width: 32, height: 32)
                        .opacity(c.reach == .offline ? 0.55 : 1)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(link.appName)
                            .font(.body.weight(.semibold))
                            .foregroundStyle(c.reach == .offline ? .secondary : .primary)
                        Text("\(hostName) · \(c.reach.text)")
                            .font(.subheadline).foregroundStyle(.secondary).lineLimit(1)
                    }
                    Spacer()
                }
            }
            .disabled(c.reach == .offline && !model.canWake(c))
            .contextMenu {
                WorkspaceGroupMenu(itemKey: key) { startNewGroup(assigning: key) }
                if PinnedApps.decode(pinnedRaw).contains(where: { $0.id == link.id }) {
                    Divider()
                    Button(role: .destructive) { PinnedApps.remove(&pinnedRaw, link) } label: {
                        Label("从工作台移除", systemImage: "minus.circle")
                    }
                }
            }
        }
    }

    private var list: some View {
        let snap = connected
        let q = query.trimmingCharacters(in: .whitespaces)
        let here = snap?.host.hostID ?? ""
        let hereName = snap.map(name(of:)) ?? ""
        let sessions = ordered((snap?.sessions ?? []).filter { $0.running && match(Self.title($0), hereName) },
                               ManualOrder.terminals(here), id: \.sessionID, name: Self.title)
        let urgentSessions = sessions.filter { model.status(of: $0)?.needsYou == true }
        let calmSessions = sessions.filter { model.status(of: $0)?.needsYou != true }

        let windowsEnabled = showWindows && (snap?.host.hasGUI ?? false)
        let apps = windowsEnabled ? (snap?.apps ?? []).filter { $0.category != "terminal" } : []
        let urgentWins: [(AppEntry, WindowInfo)] = apps.flatMap { app in
            app.windows.filter { model.status(of: $0)?.needsYou == true }.map { (app, $0) }
        }.filter { match($0.0.name, $0.1.title, hereName) }
        let urgentWinIDs = Set(urgentWins.map(\.1.windowID))
        let pinnedLinks = PinnedApps.decode(pinnedRaw)
        let recentLinks = PinnedApps.decode(recentRaw)
        let pinned = PinnedApps.ids(pinnedRaw, host: here)
        let onPage = PinnedApps.shown(open: apps.filter { !$0.windows.isEmpty }.map(\.id), added: pinned)
        let everything = pinned.isDisjoint(with: onPage)
        let rawGroups: [AppGroup] = apps.filter { !q.isEmpty || onPage.contains($0.id) }.compactMap { app in
            let ws = app.windows.filter { !urgentWinIDs.contains($0.windowID) && match(app.name, $0.title, hereName) }
            return ws.isEmpty ? nil : AppGroup(app: app, windows: ws)
        }
        let groups = PinnedApps.sorted(rawGroups, sort, orderRaw, pinnedRaw, host: here, id: \.app.id, name: \.app.name)
        let openAppIDs = Set(groups.map(\.app.id)).union(Set(urgentWins.map(\.0.id)))
        let pinnedClosedHere: [RemoteAppLink] = windowsEnabled ? pinnedLinks.filter {
            $0.hostID == here && !openAppIDs.contains($0.appID) && match($0.appName, hereName)
        } : []
        let idleAI = windowsEnabled ? apps.filter { $0.isAICoding && $0.windows.isEmpty && ($0.installedGUI || $0.installedCLI) } : []

        let lastTerminals = SavedTerminals.decode(savedRaw)
        let otherActionable = model.computers.mine.filter { $0.id != here && ($0.reach != .offline || model.canWake($0)) }
        let dupNames = Set(Dictionary(grouping: otherActionable, by: \.name).filter { $0.value.count > 1 }.keys)
        func displayName(_ c: Computer) -> String {
            dupNames.contains(c.name) ? "\(c.name) · \(c.id.prefix(4))" : c.name
        }

        // Build lookup map of all items by stable key so custom groups can display items from any computer.
        var byKey: [String: ResolvedItem] = [:]
        if snap != nil {
            for s in calmSessions {
                let k = WorkspaceGroups.terminalKey(host: here, sessionID: s.sessionID)
                byKey[k] = .liveTerminal(session: s, hostName: hereName, key: k)
            }
            for g in groups {
                let k = WorkspaceGroups.appKey(host: here, appID: g.app.id)
                byKey[k] = .liveApp(app: g.app, windows: g.windows, hostName: hereName, key: k)
            }
            for link in pinnedClosedHere {
                let k = WorkspaceGroups.appKey(host: here, appID: link.appID)
                byKey[k] = .pinnedClosedApp(link: link, hostName: hereName, key: k)
            }
        }
        for c in otherActionable {
            let cName = displayName(c)
            let ts = ordered((lastTerminals[c.id] ?? []).filter { match($0.name, cName) },
                             ManualOrder.terminals(c.id), id: \.id, name: \.name)
            for t in ts {
                let k = WorkspaceGroups.terminalKey(host: c.id, sessionID: t.id)
                byKey[k] = .savedTerminal(terminal: t, computer: c, hostName: cName, key: k)
            }
            let added = pinnedLinks.filter { $0.hostID == c.id }
            let rawApps = showWindows ? (added.isEmpty ? recentLinks.filter { $0.hostID == c.id } : added) : []
            for link in rawApps where match(link.appName, cName) {
                let k = WorkspaceGroups.appKey(host: c.id, appID: link.appID)
                byKey[k] = .otherApp(link: link, computer: c, hostName: cName, key: k)
            }
        }

        let customGroups = WorkspaceGroups.decode(groupsRaw)
        let assigned = WorkspaceGroups.assignedKeys(in: groupsRaw)

        let ungroupedCalm = calmSessions.filter { !assigned.contains(WorkspaceGroups.terminalKey(host: here, sessionID: $0.sessionID)) }
        let ungroupedApps = groups.filter { !assigned.contains(WorkspaceGroups.appKey(host: here, appID: $0.app.id)) }
        let ungroupedPinnedClosed = pinnedClosedHere.filter { !assigned.contains(WorkspaceGroups.appKey(host: here, appID: $0.appID)) }

        let otherComputers: [(computer: Computer, terminals: [SavedTerminal], apps: [RemoteAppLink])] = otherActionable.compactMap { c in
            let cName = displayName(c)
            let ts = ordered((lastTerminals[c.id] ?? []).filter { match($0.name, cName) },
                             ManualOrder.terminals(c.id), id: \.id, name: \.name)
                .filter { !assigned.contains(WorkspaceGroups.terminalKey(host: c.id, sessionID: $0.id)) }
            let added = pinnedLinks.filter { $0.hostID == c.id }
            let rawApps = showWindows ? (added.isEmpty ? recentLinks.filter { $0.hostID == c.id } : added) : []
            let matchingApps = rawApps.filter { match($0.appName, cName) && !assigned.contains(WorkspaceGroups.appKey(host: c.id, appID: $0.appID)) }
            guard !ts.isEmpty || !matchingApps.isEmpty else { return nil }
            return (c, ts, matchingApps)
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
                    ForEach(urgentSessions) { s in
                        let k = WorkspaceGroups.terminalKey(host: here, sessionID: s.sessionID)
                        SessionRow(session: s, computerName: hereName, groupKey: k) { startNewGroup(assigning: $0) }
                    }
                    ForEach(urgentWins, id: \.1.windowID) { app, w in
                        let k = WorkspaceGroups.appKey(host: here, appID: app.id)
                        AppRow(app: app, window: w, showStatus: true, query: q, computerName: hereName, groupKey: k) { startNewGroup(assigning: $0) }
                    }
                }
            }

            // Custom user-defined groups (items from any computer, each clearly labeled with its computer name).
            ForEach(customGroups) { g in
                let resolved = g.items.compactMap { byKey[$0] }
                if q.isEmpty || !resolved.isEmpty {
                    Section {
                        if resolved.isEmpty {
                            Text("长按任意终端或应用，选「移到分组」添加到这里。")
                                .font(.footnote).foregroundStyle(.secondary)
                        } else {
                            ForEach(resolved) { renderResolved($0, query: q) }
                        }
                    } header: {
                        HStack {
                            Label(g.name, systemImage: "folder")
                                .font(.subheadline.weight(.semibold))
                                .foregroundStyle(.primary)
                            Spacer()
                            Menu {
                                Button {
                                    groupNameInput = g.name
                                    groupAlert = .rename(g)
                                } label: { Label("重命名分组", systemImage: "pencil") }
                                Button(role: .destructive) {
                                    WorkspaceGroups.deleteGroup(&groupsRaw, id: g.id)
                                } label: { Label("删除分组", systemImage: "trash") }
                            } label: {
                                Image(systemName: "ellipsis")
                                    .foregroundStyle(.secondary)
                                    .frame(width: 32, height: 24)
                            }
                        }
                        .textCase(nil)
                    }
                }
            }

            if let snap, q.isEmpty || !ungroupedCalm.isEmpty {
                let open = FoldedLists.open($foldedRaw, ManualOrder.terminals(here))
                Section {
                    if open.wrappedValue || !q.isEmpty {
                        ForEach(ungroupedCalm) { s in
                            let k = WorkspaceGroups.terminalKey(host: here, sessionID: s.sessionID)
                            SessionRow(session: s, computerName: hereName, groupKey: k) { startNewGroup(assigning: $0) }
                        }
                        if q.isEmpty {
                            Button { model.go(to: .newTerminal) } label: { Label("新建终端", systemImage: "plus.circle") }
                        }
                    }
                } header: {
                    ComputerHeader(name: hereName, state: "已连接", on: true, open: q.isEmpty && !ungroupedCalm.isEmpty ? open : nil) {
                        if q.isEmpty {
                            HStack(spacing: 0) {
                                ComputerDots(id: here, name: hereName, page: .workspace).padding(.trailing, 6)
                                HeaderPlus(label: "在 \(hereName) 上新建终端") { model.go(to: .newTerminal) }
                            }
                        }
                    }
                }
            }

            if let snap, windowsEnabled, q.isEmpty || !ungroupedApps.isEmpty || !ungroupedPinnedClosed.isEmpty {
                Section {
                    ForEach(ungroupedApps) { g in
                        let k = WorkspaceGroups.appKey(host: here, appID: g.app.id)
                        VStack(spacing: 0) {
                            AppRow(app: g.app, window: g.windows[0], showStatus: true, query: q, computerName: hereName, groupKey: k) { startNewGroup(assigning: $0) }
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
                    ForEach(ungroupedPinnedClosed) { link in
                        let k = WorkspaceGroups.appKey(host: here, appID: link.appID)
                        renderResolved(.pinnedClosedApp(link: link, hostName: hereName, key: k), query: q)
                    }
                    if ungroupedApps.isEmpty && ungroupedPinnedClosed.isEmpty && q.isEmpty {
                        ForEach(idleAI) { IdleAIRow(app: $0) }
                        if let d = model.preferredDisplay(snap.displays) {
                            Button { model.streaming = .desktop(d) } label: {
                                Label("看整个桌面", systemImage: "desktopcomputer")
                            }
                        }
                    }
                    if q.isEmpty {
                        Button { addingForHost = AppPicking(id: here, name: hereName) } label: {
                            Label(pinned.isEmpty ? "自定义添加应用…" : "添加应用",
                                  systemImage: "plus.app")
                        }
                    }
                } header: {
                    Text("\(hereName) · 应用窗口")
                        .textCase(nil)
                } footer: {
                    if everything, !pinned.isEmpty, !ungroupedApps.isEmpty, q.isEmpty {
                        Text("你添加的应用都没打开，先显示所有窗口。")
                    }
                }
            }

            ForEach(otherComputers, id: \.computer.id) { item in
                let cName = displayName(item.computer)
                Section {
                    ForEach(item.terminals) { t in
                        let k = WorkspaceGroups.terminalKey(host: item.computer.id, sessionID: t.id)
                        SavedTerminalRow(terminal: t, computer: item.computer, computerName: cName, groupKey: k) { startNewGroup(assigning: $0) }
                    }
                    ForEach(item.apps) { link in
                        let k = WorkspaceGroups.appKey(host: item.computer.id, appID: link.appID)
                        renderResolved(.otherApp(link: link, computer: item.computer, hostName: cName, key: k), query: q)
                    }
                    if q.isEmpty && showWindows {
                        Button { addingForHost = AppPicking(id: item.computer.id, name: cName) } label: {
                            Label("添加 \(cName) 的应用", systemImage: "plus.app")
                        }
                    }
                } header: {
                    ComputerHeader(name: cName, state: model.headerState(item.computer), on: item.computer.found) {
                        if q.isEmpty {
                            HStack(spacing: 0) {
                                ComputerDots(id: item.computer.id, name: cName, page: .workspace).padding(.trailing, 6)
                                HeaderPlus(label: "在 \(cName) 上新建终端") { model.open(.newTerminal, on: item.computer) }
                            }
                        }
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .overlay {
            if !q.isEmpty, urgentSessions.isEmpty, urgentWins.isEmpty, byKey.isEmpty {
                ContentUnavailableView.search(text: q)
            } else if snap == nil, otherComputers.isEmpty, customGroups.isEmpty, q.isEmpty {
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
    var computerName: String? = nil
    var groupKey: String? = nil
    var onNewGroupForItem: ((String) -> Void)? = nil

    var body: some View {
        let opening = model.wantedTerminal?.hostID == computer.id && model.wantedTerminal?.terminal.id == terminal.id
        let stateText = opening && model.waking[computer.id] != nil ? "正在唤醒电脑…" : "上次开着"
        let subtitle = computerName.map { "\($0) · \(stateText)" } ?? stateText
        Button { model.open(terminal: terminal, on: computer) } label: {
            HStack(spacing: 12) {
                Image(systemName: "apple.terminal")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(.white.opacity(0.85))
                    .frame(width: 32, height: 32)
                    .background(TerminalTheme.chrome, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                VStack(alignment: .leading, spacing: 2) {
                    Text(terminal.name).foregroundStyle(Color.primary)
                    Text(subtitle)
                        .font(.subheadline).foregroundStyle(Color.secondary).lineLimit(1)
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
            if let groupKey {
                WorkspaceGroupMenu(itemKey: groupKey) { onNewGroupForItem?(groupKey) }
                Divider()
            }
            Button(role: .destructive) { SavedTerminals.remove(terminal.id, of: computer.id) } label: { Label("从列表移除", systemImage: "trash") }
        }
    }
}

/// One of the connected computer's terminals: what runs in it, and what an AI in it is doing.
private struct SessionRow: View {
    @EnvironmentObject private var model: AppModel
    let session: TermSession
    var computerName: String? = nil
    var groupKey: String? = nil
    var onNewGroupForItem: ((String) -> Void)? = nil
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
        let baseDetail = s.clients > 1 ? "\(s.doing) · \(s.clients) 台设备在用" : s.doing
        let shownDetail = computerName.map { "\($0) · \(baseDetail)" } ?? baseDetail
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
                    Text(shownDetail)
                        .font(.subheadline).foregroundStyle(Color.secondary).lineLimit(1)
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
            if let groupKey {
                WorkspaceGroupMenu(itemKey: groupKey) { onNewGroupForItem?(groupKey) }
                Divider()
            }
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
