import SwiftUI

/// The 电脑 panel: the connected computer, the computers found on the LAN and the tailnet, the
/// remembered ones that are offline, and SSH servers to add. Opened from the capsule atop 窗口 and 终端.
struct ComputersView: View {
    var body: some View {
        NavigationStack {
            ComputerList(embedded: false)
        }
        .presentationDetents([.fraction(0.75), .large])
        .presentationDragIndicator(.visible)
        .modelPrompts(when: true)
    }
}

enum DeviceGroupBy: String, CaseIterable {
    case custom
    case proto
    case network

    var title: String {
        switch self {
        case .custom: return "我的分组"
        case .proto: return "按连接方式"
        case .network: return "按网络"
        }
    }
}

/// The computers to pick from: in the 电脑 panel, and on 窗口 while no computer is picked. While
/// outside a device group or Tailscale, show how to pair.
struct ComputerList: View {
    @EnvironmentObject private var model: AppModel
    @EnvironmentObject private var announcements: AnnouncementsModel
    @EnvironmentObject private var updates: AppStoreUpdates
    @StateObject private var serverProber = ServerProber()
    @AppStorage("computersGroupBy") private var groupByRaw = DeviceGroupBy.custom.rawValue
    @AppStorage("autoDiscoveredOpen") private var autoDiscoveredOpen = true
    @AppStorage("ignoredAutoDiscovered") private var ignoredAutoRaw = "{}"
    private var groupBy: DeviceGroupBy { DeviceGroupBy(rawValue: groupByRaw) ?? .custom }

    private var ignoredAutoMap: [String: String] {
        (try? JSONDecoder().decode([String: String].self, from: Data(ignoredAutoRaw.utf8))) ?? [:]
    }

    private func setIgnoredAuto(_ map: [String: String]) {
        if let data = try? JSONEncoder().encode(map), let str = String(data: data, encoding: .utf8) {
            ignoredAutoRaw = str
        }
    }

    private func ignoreAuto(key: String, name: String) {
        withAnimation(.snappy) {
            var map = ignoredAutoMap
            map[key] = name.isEmpty ? "电脑" : name
            setIgnoredAuto(map)
        }
    }

    private func unignoreAuto(key: String) {
        withAnimation(.snappy) {
            var map = ignoredAutoMap
            map.removeValue(forKey: key)
            setIgnoredAuto(map)
        }
    }

    private func unignoreAllAuto() {
        withAnimation(.snappy) {
            setIgnoredAuto([:])
        }
    }

    private static func serverIgnoreKey(_ s: FoundService) -> String {
        "srv:\(s.way.rawValue):\(s.name)"
    }
    /// 编辑: computers are dragged by their handles to another place or group, and ticked to be moved
    /// or deleted together.
    @State private var arranging = false
    @State private var query = ""
    @State private var searching = false
    /// The ones ticked, by host ID.
    @State private var picked: Set<String> = []
    @State private var pickedServers: Set<String> = []
    /// The card being dragged by its handle, and how far.
    @State private var drag: CardDrag?
    /// Where the titles ("g:…") and the cards ("c:…") are in the list, to tell where a dragged card goes.
    @State private var frames = CardFrames()
    @State private var adding = false
    @State private var showingDiscovery = false
    @State private var selectedNearby: Computer?
    @State private var selectedService: FoundService?
    @State private var failure: ConnectFailure?
    /// 编辑 is shown by the list, not by the row: rows are made anew as computers come and go, which
    /// threw away what was changed on the page.
    @State private var editing: EditedComputer?
    @State private var deletingComputer: Computer?
    /// The group whose title's menu asked to delete it.
    @State private var deletingGroup: String?

    /// Where the dragged card would go: under a title or another card, and where that shows.
    private func target(_ all: [Computer], _ groups: [String?]) -> (group: String?, after: String?, line: CGFloat)? {
        guard let drag, let from = frames["c:" + drag.id] else { return nil }
        let at = from.midY + drag.by
        var found: (group: String?, after: String?, line: CGFloat)?
        for g in groups {
            guard let title = frames["g:" + (g ?? "")] else { continue }
            let rows = all.filter { model.groupOf[$0.id] == g && $0.id != drag.id }
            let open = model.groupOpen(g)
            // The first title takes what is dragged above it; a folded group, at its end.
            if found == nil || title.midY < at { found = (g, open ? nil : rows.last?.id, title.maxY + 5) }
            guard open else { continue }
            for c in rows {
                if let f = frames["c:" + c.id], f.midY < at { found = (g, c.id, f.maxY + 5) }
            }
        }
        return found
    }

    private func drop(_ all: [Computer], _ groups: [String?]) {
        if let drag, let to = target(all, groups) {
            let rows = groups.map { g in (g, all.filter { model.groupOf[$0.id] == g }.map(\.id)) }
            withAnimation(.snappy) {
                model.arrange(CardDrag.placed(rows, moving: drag.id, to: to.group, after: to.after))
                model.setGroupOpen(to.group, true) // dropped into a folded one, it would be gone from sight
            }
        }
        drag = nil
    }

    @ViewBuilder
    private func computerRow(_ computer: Computer, current: String, showID: Bool) -> some View {
        if computer.id == current {
            CurrentConnectionRow(editing: $editing)
        } else {
            ComputerRow(computer: computer, showID: showID, editing: $editing, deletingComputer: $deletingComputer)
        }
    }

    private func arrangedComputerRow(_ computer: Computer, current: String, showID: Bool,
                                     computers: [Computer], sections: [String?]) -> some View {
        let id = computer.id
        let arrangement = ArrangeCard(
            on: arranging, name: computer.name, picked: picked.contains(id), lifted: drag?.id == id,
            toggle: { if picked.remove(id) == nil { picked.insert(id) } },
            moved: { drag = CardDrag(id: id, by: $0.translation.height) },
            dropped: { drop(computers, sections) },
            cancelled: { drag = nil }
        )
        return computerRow(computer, current: current, showID: showID)
            .modifier(arrangement)
            .modifier(PlaceInList(key: "c:" + id, frames: frames))
            .cardRow()
    }

    // Keep each grouping mode in its own builder so Swift can type-check the list incrementally.
    private struct ListItems {
        let computers: [Computer]
        let servers: [SSHHost]
        let current: String
        let unlisted: Bool
        let queryEmpty: Bool
        let duplicateNames: Set<String>
    }

    @ViewBuilder
    private func customSection(_ group: String?, items: ListItems, sections: [String?],
                               active: Bool, autoCount: Int) -> some View {
        let rows: [Computer] = items.computers.filter { model.groupOf[$0.id] == group }
        let servers: [SSHHost] = items.servers.filter { model.groupOf[$0.id] == group }
        let extra = items.unlisted && model.groupOf[items.current] == group
        let count = rows.count + servers.count + (extra ? 1 : 0)
        // The ungrouped section is left out when every computer is in a group, or while empty
        // and 自动发现 is already showing above it. In 编辑 it stays last to drag into.
        let hideEmpty = group == nil && count == 0 && (!model.computerGroups.isEmpty || autoCount > 0)
        if arranging || (items.queryEmpty ? !hideEmpty : count > 0) {
            Section {
                if model.groupOpen(group) || !items.queryEmpty {
                    ForEach(rows) { c in
                        arrangedComputerRow(c, current: items.current, showID: items.duplicateNames.contains(c.name),
                                            computers: items.computers, sections: sections)
                    }
                    if extra {
                        CurrentConnectionRow(editing: $editing).cardRow()
                    }
                    ForEach(servers) { h in
                        // CardMenu fades its dots in place. Switching menu types would rebuild the row.
                        ServerRow(host: h, dots: items.queryEmpty, reach: serverProber.reach(of: h))
                            .modifier(ArrangeCard(
                                on: arranging, name: h.displayTitle, picked: pickedServers.contains(h.id),
                                draggable: false,
                                toggle: { if pickedServers.remove(h.id) == nil { pickedServers.insert(h.id) } }))
                    }
                }
            } header: {
                // Still looking: a small spinner by the title, not a row of its own.
                FoldHeader(title: "\(group ?? say("我的设备", "My computers")) \(count)",
                           open: Binding(get: { model.groupOpen(group) }, set: { model.setGroupOpen(group, $0) }),
                           busy: group == nil && !active && !items.computers.contains(where: \.found)
                               && (items.computers.isEmpty || items.computers.contains { $0.reach == .looking })) {
                    if let group {
                        FoldMenuButton(title: "重命名", symbol: "pencil") { model.groupPrompt = GroupPrompt(renaming: group) }
                        FoldMenuButton(title: "删除分组", symbol: "trash", destructive: true) { deletingGroup = group }
                    } else {
                        FoldMenuButton(title: "新建分组", symbol: "folder.badge.plus") { model.groupPrompt = GroupPrompt() }
                    }
                }
                .modifier(PlaceInList(key: "g:" + (group ?? ""), frames: frames))
            }
        }
    }

    @ViewBuilder
    private func protocolSections(_ items: ListItems) -> some View {
        let anyCount = items.computers.count + (items.unlisted ? 1 : 0)
        if anyCount > 0 {
            Section {
                ForEach(items.computers) { c in
                    computerRow(c, current: items.current, showID: items.duplicateNames.contains(c.name))
                        .cardRow()
                }
                if items.unlisted { CurrentConnectionRow(editing: $editing).cardRow() }
            } header: {
                Text("SnowRemote \(anyCount)").font(.subheadline.weight(.semibold)).foregroundStyle(Color.secondary)
            }
        }
        ForEach([("rdp", "RDP"), ("vnc", "VNC"), ("ssh", "SSH")], id: \.0) { kind, label in
            let groupServers = items.servers.filter { $0.kind == kind }
            if !groupServers.isEmpty {
                Section {
                    ForEach(groupServers) { h in
                        ServerRow(host: h, dots: items.queryEmpty, reach: serverProber.reach(of: h))
                    }
                } header: {
                    Text("\(label) \(groupServers.count)").font(.subheadline.weight(.semibold)).foregroundStyle(Color.secondary)
                }
            }
        }
    }

    @ViewBuilder
    private func networkSections(_ items: ListItems) -> some View {
        let lanComputers = items.computers.filter { $0.reach == .lan }
        let lanServers = items.servers.filter { ServerRoute.of($0.addr) == .lan && serverProber.reach(of: $0) != .offline }
        let tsComputers = items.computers.filter { $0.reach == .tailscale }
        let tsServers = items.servers.filter { ServerRoute.of($0.addr) == .tailscale && serverProber.reach(of: $0) != .offline }
        let remoteServers = items.servers.filter { ServerRoute.of($0.addr) == .remote && serverProber.reach(of: $0) != .offline }
        let offComputers = items.computers.filter { $0.reach == .offline || $0.reach == .looking }
        let offServers = items.servers.filter { serverProber.reach(of: $0) == .offline }
        let netGroups: [(String, [Computer], [SSHHost])] = [
            ("局域网", lanComputers, lanServers),
            ("Tailscale", tsComputers, tsServers),
            ("远程", items.computers.filter { $0.reach == .relay }, remoteServers),
            ("离线", offComputers, offServers),
        ]
        ForEach(netGroups, id: \.0) { label, comps, srvs in
            let extraHere = items.unlisted && label == "局域网"
            let cnt = comps.count + srvs.count + (extraHere ? 1 : 0)
            if cnt > 0 {
                Section {
                    ForEach(comps) { c in
                        computerRow(c, current: items.current, showID: items.duplicateNames.contains(c.name))
                            .cardRow()
                    }
                    if extraHere { CurrentConnectionRow(editing: $editing).cardRow() }
                    ForEach(srvs) { h in
                        ServerRow(host: h, dots: items.queryEmpty, reach: serverProber.reach(of: h))
                    }
                } header: {
                    Text("\(label) \(cnt)").font(.subheadline.weight(.semibold)).foregroundStyle(Color.secondary)
                }
            }
        }
    }

    /// Shown in a tab's page rather than the panel: no close button, the tab's title.
    var embedded: Bool
    /// The tab's title when embedded.
    var title = "窗口"

    private func finishDiscovery() {
        if let computer = selectedNearby {
            selectedNearby = nil
            model.switchTo(computer)
        } else if let service = selectedService {
            selectedService = nil
            model.add(service)
        }
    }

    private func discoverySheet(ignored: [String: String]) -> some View {
        AutoDiscoverySheet(
            ignoredMap: ignored,
            onRestore: { unignoreAuto(key: $0) },
            onRestoreAll: { unignoreAllAuto() },
            onSelectComputer: { computer in
                unignoreAuto(key: computer.id)
                selectedNearby = computer
                showingDiscovery = false
            },
            onSelectService: { service in
                unignoreAuto(key: Self.serverIgnoreKey(service))
                selectedService = service
                showingDiscovery = false
            },
            onIgnore: { key, name in
                ignoreAuto(key: key, name: name)
            }
        )
    }

    @ToolbarContentBuilder
    private func listToolbar(_ items: ListItems, autoCount: Int) -> some ToolbarContent {
        let all = items.computers
        let allServers = items.servers
        if !embedded, !arranging {
            ToolbarItem(placement: .cancellationAction) {
                Button { model.showComputers = false } label: { Image(systemName: "xmark") }
                    .accessibilityLabel("关闭")
            }
        }
        // No refresh button: computers are looked for all along, and pulling the list down looks
        // afresh. Both icons: a foldable iPhone puts icons in a column at the side and leaves words
        // at the top, which had set 编辑 apart from +.
        if arranging {
            ToolbarItem(placement: .topBarLeading) {
                let any = !all.isEmpty || !allServers.isEmpty
                let every = any && all.allSatisfy { picked.contains($0.id) } && allServers.allSatisfy { pickedServers.contains($0.id) }
                Button(every ? "全不选" : "全选") {
                    if every {
                        picked = []
                        pickedServers = []
                    } else {
                        picked = Set(all.map(\.id))
                        pickedServers = Set(allServers.map(\.id))
                    }
                }
            }
            ToolbarItem(placement: .confirmationAction) {
                Button("完成") { withAnimation { arranging = false; picked = []; pickedServers = []; drag = nil } }.fontWeight(.semibold)
            }
        } else {
            ToolbarItemGroup(placement: .topBarTrailing) {
                if embedded {
                    NavigationLink {
                        MessageCenterView()
                    } label: {
                        Label(say("消息中心", "Messages"), systemImage: announcements.unread > 0 ? "bell.badge" : "bell")
                    }
                    .accessibilityValue(String(announcements.unread))
                }
                SearchButton(label: "搜索电脑或服务器", searching: $searching)
                // Grouping mode, new group, & multi-select/reorder in one clean menu.
                if !all.isEmpty || !allServers.isEmpty || !model.computerGroups.isEmpty || autoCount > 0 {
                    Menu {
                        Picker("分组方式", selection: $groupByRaw) {
                            ForEach(DeviceGroupBy.allCases, id: \.rawValue) { mode in
                                Text(mode.title).tag(mode.rawValue)
                            }
                        }
                        Divider()
                        Button { model.groupPrompt = GroupPrompt() } label: {
                            Label("新建分组", systemImage: "folder.badge.plus")
                        }
                        if !all.isEmpty || !allServers.isEmpty || !model.computerGroups.isEmpty {
                            Button {
                                withAnimation {
                                    CardSwipes.shared.open = nil
                                    groupByRaw = DeviceGroupBy.custom.rawValue
                                    arranging = true
                                }
                            } label: {
                                Label("排序和多选", systemImage: "checklist")
                            }
                        }
                    } label: {
                        Image(systemName: "checklist")
                    }
                    .accessibilityLabel("分组与排序")
                }
                Menu {
                    Button { showingDiscovery = true } label: {
                        Label(say("发现新设备", "Discover new devices"), systemImage: "desktopcomputer")
                    }
                    Button { adding = true } label: {
                        Label(say("手动添加", "Add manually"), systemImage: "plus.rectangle.on.rectangle")
                    }
                } label: { Image(systemName: "plus") }
                    .accessibilityLabel("添加设备")
            }
        }
    }

    private var listTitle: String {
        if arranging {
            let count = picked.count + pickedServers.count
            return count == 0 ? "管理电脑" : "已选 \(count) 台"
        }
        return embedded ? title : say("电脑", "Computers")
    }

    var body: some View {
        let lists = model.computers
        let active = model.connection.phase == .connected || model.connection.isConnecting
        let current = active ? (model.connection.host.hostID.isEmpty ? model.dialing.id : model.connection.host.hostID) : ""
        // Each group in its own section, then the ones in none (我的设备). Unadded network discoveries
        // stay in 自动发现 at the top until connected or paired.
        let placed = model.inOrder(lists.mine)
        let up = { (c: Computer) in model.onTop.contains(c.id) || c.id == current }
        let q = query.trimmingCharacters(in: .whitespaces)
        let all = (placed.filter(up) + placed.filter { !up($0) }).filter { q.isEmpty || $0.name.localizedCaseInsensitiveContains(q) }
        let allServers = model.sshHosts.filter { q.isEmpty || $0.matches(q) }
        let ignored = ignoredAutoMap
        let autoComputers = lists.nearbyOnly.filter {
            ($0.found || $0.id == current || model.failure($0) != nil)
                && (q.isEmpty || $0.name.localizedCaseInsensitiveContains(q))
                && ($0.id == current || ignored[$0.id] == nil)
        }
        let autoServers = model.foundServers.filter {
            (q.isEmpty || $0.name.localizedCaseInsensitiveContains(q) || $0.host.localizedCaseInsensitiveContains(q))
                && ignored[Self.serverIgnoreKey($0)] == nil
        }
        let autoCount = autoComputers.count + autoServers.count
        // Dialed by address, or gone from the list: the current one still gets a row, at its group's end.
        let unlisted = active && q.isEmpty && !all.contains { $0.id == current } && !autoComputers.contains { $0.id == current }
        // Names shown more than once get a short ID, to tell the computers apart.
        let names = Dictionary(grouping: all, by: \.name).filter { $0.value.count > 1 }.keys
        let sections: [String?] = model.computerGroups.map { Optional($0) } + [nil]
        let items = ListItems(computers: all, servers: allServers, current: current, unlisted: unlisted,
                              queryEmpty: q.isEmpty, duplicateNames: Set(names))
        // The same list in 编辑: a tick and a handle come onto the cards, and nothing moves.
        let deviceList = List {
            if embedded, q.isEmpty, !searching, !arranging {
                if let invite = updates.migrationReminder {
                    Section { TestFlightMigrationCard(invite: invite).cardRow() }
                } else if let release = updates.reminder {
                    Section { AppStoreUpdateCard(release: release).cardRow() }
                }
            }
            if embedded, q.isEmpty, let a = announcements.shown {
                Section { AnnouncementCard(announcement: a).cardRow() }
            }
            if q.isEmpty, model.localNetworkOff {
                Section {
                    Button {
                        if let u = URL(string: UIApplication.openSettingsURLString) { UIApplication.shared.open(u) }
                    } label: {
                        Label {
                            VStack(alignment: .leading, spacing: 2) {
                                Text("未开启「本地网络」权限").foregroundStyle(Color.primary)
                                Text("无法在局域网内直连电脑，跨网中转会导致延迟升高或无法连接。").font(.footnote).foregroundStyle(Color.secondary)
                            }
                        } icon: { Image(systemName: "wifi.exclamationmark") }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 12)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .deviceCard()
                    .cardRow()
                }
            }
            if q.isEmpty, !arranging, autoCount > 0 {
                Section {
                    NearbyDiscoveryBanner(
                        count: autoCount,
                        previewNames: autoComputers.map(\.name) + autoServers.map(\.name)
                    ) {
                        showingDiscovery = true
                    }
                    .cardRow()
                }
            }
            if groupBy == .custom || arranging {
                ForEach(sections, id: \.self) { group in
                    customSection(group, items: items, sections: sections, active: active, autoCount: autoCount)
                }
            } else if groupBy == .proto {
                protocolSections(items)
            } else {
                networkSections(items)
            }

            if !model.signedIn, !model.onSomeAccount, q.isEmpty {
                Section {
                    if all.isEmpty && autoCount == 0 {
                        Text("在电脑访问 snowremote.com 打开 SnowRemote，同一 Wi-Fi 下会自动出现。")
                            .font(.subheadline).foregroundStyle(.secondary)
                    }
                    Button {
                        model.showComputers = false
                        model.tab = .me
                    } label: {
                        Text(say("登录账号，跨网直连同账号设备", "Sign in to connect your devices anywhere")).font(.footnote).foregroundStyle(Color.accentColor)
                            .frame(maxWidth: .infinity)
                    }
                    .padding(.horizontal, 4)
                    .listRowBackground(Color.clear)
                    .listRowSeparator(.hidden)
                }
                .modifier(NotArranged(on: arranging))
            }

            // A failure no row owns: its label, and the panel, as a card has them.
            if let f = model.unlistedFailure {
                Section {
                    Button { failure = f } label: {
                        HStack(spacing: 6) {
                            Circle().fill(Color.orange).frame(width: 7, height: 7)
                            Text(f.label).foregroundStyle(Color.secondary)
                            Image(systemName: "chevron.right").font(.caption2.weight(.semibold)).foregroundStyle(Color(uiColor: .tertiaryLabel))
                        }
                        .font(.footnote)
                        .frame(minHeight: 32)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityHint("查看原因")
                    .padding(.horizontal, 4)
                    .listRowBackground(Color.clear)
                    .listRowSeparator(.hidden)
                }
            }
        }

        let interactiveList = deviceList
            .environment(\.arrangingCards, arranging)
            .alert("删除「\(deletingComputer?.name ?? "")」？", isPresented: Binding(
                get: { deletingComputer != nil },
                set: { if !$0 { deletingComputer = nil } }
            ), presenting: deletingComputer) { c in
                Button("删除", role: .destructive) {
                    deletingComputer = nil
                    model.removeLinkedDevice(c.id)
                }
                Button("取消", role: .cancel) { deletingComputer = nil }
            } message: { c in
                Text(DeletePlan.note(for: c, password: model.unlockSaved.contains(c.id)))
            }
            .alert("删除分组「\(deletingGroup ?? "")」？", isPresented: Binding(
                get: { deletingGroup != nil },
                set: { if !$0 { deletingGroup = nil } }
            ), presenting: deletingGroup) { g in
                Button("删除", role: .destructive) { model.deleteGroup(g) }
                Button("取消", role: .cancel) {}
            } message: { _ in
                Text("分组内的电脑不会被删除，将移回未分组。")
            }
            .overlay {
                if !q.isEmpty, all.isEmpty, autoCount == 0, !model.sshHosts.contains(where: { $0.matches(q) }) {
                    ContentUnavailableView.search(text: q)
                }
            }
            .overlay {
                GeometryReader { list in
                    let origin = list.frame(in: .global).origin
                    if let drag, let c = all.first(where: { $0.id == drag.id }), let from = frames["c:" + c.id] {
                        let to = target(all, sections)
                        ZStack(alignment: .topLeading) {
                            if let to {
                                Capsule().fill(Color.accentColor).frame(width: from.width, height: 4)
                                    .offset(x: from.minX - origin.x, y: to.line - 2 - origin.y)
                            }
                            computerRow(c, current: current, showID: names.contains(c.name))
                                .modifier(ArrangeCard(on: true, name: c.name, picked: picked.contains(c.id)))
                                .frame(width: from.width, height: from.height)
                                .shadow(color: .black.opacity(0.25), radius: 12, y: 4)
                                .offset(x: from.minX - origin.x, y: from.minY + drag.by - origin.y)
                        }
                        .environment(\.arrangingCards, true)
                        .allowsHitTesting(false)
                        .accessibilityHidden(true)
                    }
                }
            }

        let styledList = interactiveList
            .sensoryFeedback(.selection, trigger: drag?.id)
            // Moved into a new group: done with those ticked.
            .onChange(of: model.computerGroups) { picked = []; pickedServers = [] }
            // Plain: a grouped or sidebar list rounds each row its own (large) way over the cards.
            .listStyle(.plain)
            .easyRefresh {
                withAnimation(Bounce.card) { CardSwipes.shared.open = nil }
                serverProber.probe(model.sshHosts, onTailscale: model.onTailscale)
                await model.refreshPulled()
            }
            .onAppear { serverProber.probe(model.sshHosts, onTailscale: model.onTailscale) }
            .onChange(of: model.sshHosts) { _, hosts in serverProber.probe(hosts, onTailscale: model.onTailscale) }
            .sheet(item: $editing) { ComputerEditView(id: $0.id, name: $0.name) }
            .groupNamePrompt(on: .computers)
            .listRowSpacing(10)
            .scrollDisabled(CardSwipes.shared.dragging || drag != nil)
            .scrollContentBackground(.hidden)
            .background(Color(uiColor: .systemGroupedBackground))

        let page = styledList
            // Its bar takes the tabs' place, as in 文件 and 照片.
            .toolbar(arranging && embedded ? .hidden : .automatic, for: .tabBar)
            .safeAreaInset(edge: .bottom) {
                if arranging {
                    ArrangeBar(
                        picked: all.filter { picked.contains($0.id) },
                        pickedServers: allServers.filter { pickedServers.contains($0.id) },
                        current: current
                    ) { picked = []; pickedServers = [] }
                }
            }
            .navigationTitle(listTitle)
            .toolbarTitleDisplayMode(embedded && !arranging ? .inlineLarge : .inline)
            .pageSearch($query, $searching, prompt: "搜索电脑或服务器")
            .toolbar { listToolbar(items, autoCount: autoCount) }

        return page
            .sheet(item: $failure) { f in FailureSheet(name: model.dialing.name, failure: f) { model.retryUnlisted() } }
            .sheet(isPresented: $showingDiscovery, onDismiss: { finishDiscovery() }) {
                discoverySheet(ignored: ignored)
            }
            .sheet(isPresented: $adding) { SSHHostEditor(host: SSHHost(), title: "手动添加") }
            .presentsServers()
            .onChange(of: lists.mine.map(\.id)) { _, mineIDs in
                let map = ignoredAutoMap
                let stale = mineIDs.filter { map[$0] != nil }
                if !stale.isEmpty {
                    var next = map
                    for id in stale { next.removeValue(forKey: id) }
                    setIgnoredAuto(next)
                }
            }
    }
}

/// The connected computer, marked, with its screen: tap to go into its whole desktop.
/// While connecting, just a spinner; 断开 is in its long-press menu.
private struct CurrentConnectionRow: View {
    @EnvironmentObject private var model: AppModel
    @State private var confirmingPower: PowerAction?
    @Binding var editing: EditedComputer?

    private func shownName(_ s: ConnectionState) -> String {
        if let n = model.computerNames[s.host.hostID] { return n }
        return !s.host.hostname.isEmpty ? s.host.hostname : (model.dialing.name.isEmpty ? "电脑" : model.dialing.name)
    }

    private var unlocking: Bool {
        model.connection.phase == .connected && model.unlockStatus?.phase == .working
    }

    var body: some View {
        card
    }

    private var card: some View {
        let s = model.connection
        return Group {
            // Green only once its desktop is up: until then it is still on its way.
            if s.isConnecting || model.enteringDesktop || unlocking {
                Button { if !CardSwipe.justSwiped, !HoldGate.justHeld { takeOver(s) } } label: {
                    HStack(spacing: 14) {
                        ScreenThumb(image: model.cardPicture(s.host.hostID.isEmpty ? model.dialing.id : s.host.hostID),
                                    badge: .init(text: unlocking ? say("解锁中", "Unlocking") : say("连接中", "Connecting"), color: .orange))
                        row(s)
                    }
                    .padding(.trailing, cardMenuWidth)
                    .deviceCard()
                }
                .buttonStyle(.bouncyCard)
                .cardMenu(name: shownName(s)) { menu(s) }
            } else {
                Button { if !CardSwipe.justSwiped, !HoldGate.justHeld { open(s) } } label: { content(s) }
                    .buttonStyle(.bouncyCard)
                    .cardMenu(name: shownName(s)) { menu(s) }
            }
        }
        .onAppear {
            model.loadScreenStill(s.host.hostID)
            model.requestScreenStill()
            model.measureLatency()
        }
        .cardSwipe(
            (s.host.hostID.isEmpty ? [] : [CardAction("编辑", "pencil", .gray) {
                editing = EditedComputer(id: s.host.hostID, name: shownName(s))
            }])
                + [CardAction("断开", "xmark", .red) { model.disconnect() }]
        )
        // Holding it: straight to what the computer is used for, without going through its desktop.
        .powerConfirmation($confirmingPower, host: s.host.hostname, model: model)
    }

    /// What the card's ⋯ has, and holding it.
    private func menu(_ s: ConnectionState) -> some View {
        let lists = model.computers
        return ComputerMenu(id: s.host.hostID, name: shownName(s),
                            computer: (lists.mine + lists.nearbyOnly).first { $0.id == s.host.hostID },
                            live: true, editing: $editing, confirmingPower: $confirmingPower)
    }

    /// The app was trying by itself: a tap tries for the person, who may be asked for at the computer.
    private func takeOver(_ s: ConnectionState) {
        if s.phase == .connected { model.refreshState(); return }
        guard model.dialingByItself else { return }
        let id = s.host.hostID.isEmpty ? model.dialing.id : s.host.hostID
        let lists = model.computers
        if let c = (lists.mine + lists.nearbyOnly).first(where: { $0.id == id }) { model.switchTo(c) }
    }

    private func open(_ s: ConnectionState) {
            if s.phase == .connected, let c = model.computers.mine.first(where: { $0.id == s.host.hostID })
                ?? model.computers.nearbyOnly.first(where: { $0.id == s.host.hostID }) {
                model.switchTo(c)
            } else if s.phase == .connected, let snap = model.snapshot,
                      let d = model.preferredDisplay(snap.displays) {
                model.streaming = .desktop(d)
            } else if s.phase == .connected {
                model.retryDesktop()
            }
    }

    private func content(_ s: ConnectionState) -> some View {
            HStack(spacing: 14) {
                ScreenThumb(image: model.cardPicture(s.host.hostID), badge: .init(text: "已连接", color: .green))
                row(s)
            }
            .padding(.trailing, cardMenuWidth)
            .deviceCard()
    }

    private func row(_ s: ConnectionState) -> some View {
        HStack(spacing: 14) {
            VStack(alignment: .leading, spacing: 4) {
                Text(shownName(s))
                    .font(.body.weight(.semibold))
                    .foregroundStyle(Color.primary)
                if s.phase == .connecting, !s.approvalCode.isEmpty {
                    Text(say("请在电脑上点允许", "Click Allow on the computer")).font(.footnote).foregroundStyle(Color.secondary).lineLimit(1)
                    Text(s.approvalCode).font(.title3.monospacedDigit().weight(.semibold)).foregroundStyle(Color.primary)
                } else if unlocking {
                    HStack(spacing: 6) {
                        ProgressView().controlSize(.mini)
                        Text(say("正在解锁…", "Unlocking…"))
                            .font(.subheadline)
                            .foregroundStyle(Color.secondary)
                            .lineLimit(1)
                    }
                } else if s.isConnecting || model.enteringDesktop {
                    HStack(spacing: 6) {
                        ProgressView().controlSize(.mini)
                        Text(s.phase == .connected ? say("正在打开…", "Opening…") : say("正在连接…", "Connecting…"))
                            .font(.subheadline)
                            .foregroundStyle(Color.secondary)
                            .lineLimit(1)
                    }
                } else {
                    RouteLine(route: model.route(), short: model.route(short: true), ms: model.rttMs, wraps: !s.route.isEmpty)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.vertical, 4)
    }
}

/// How the connected computer is reached, and how long it takes. The time is never cut off: where the
/// two don't fit side by side the route is said shorter, then the time goes under it — or, for a short
/// one (局域网, P2P), stays beside it in smaller letters.
struct RouteLine: View {
    let route: String
    let short: String
    let ms: Int?
    /// Tailscale and WireGuard: too long for one line on a narrow phone.
    let wraps: Bool

    var body: some View {
        ViewThatFits(in: .horizontal) {
            line(route)
            line(short)
            if wraps {
                VStack(alignment: .leading, spacing: 2) {
                    Text(short).lineLimit(1)
                    if let ms { Text("\(ms) ms").lineLimit(1) }
                }
            } else {
                line(short).dynamicTypeSize(...DynamicTypeSize.xLarge).minimumScaleFactor(0.5)
            }
        }
        .font(.subheadline.monospacedDigit())
        .foregroundStyle(Color.secondary)
    }

    private func line(_ route: String) -> some View {
        // Room for three digits whatever the time is now, so it doesn't jump about as the time changes.
        ZStack(alignment: .leading) {
            if let ms {
                Text("\(route) · \(max(ms, 888)) ms").hidden()
                Text("\(route) · \(ms) ms")
            } else {
                Text(route)
            }
        }
        .lineLimit(1)
    }
}

/// A computer's ⋯, on its card and by its name in 窗口 and 终端, and what holding its card opens: the
/// same whether it is connected or not.
struct ComputerMenu: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.menuPick) private var pick
    let id: String
    let name: String
    /// nil: dialed by address, and not in the list yet.
    let computer: Computer?
    /// Connected, or on the way.
    let live: Bool
    @Binding var editing: EditedComputer?
    @Binding var confirmingPower: PowerAction?
    var delete: () -> Void = {}
    /// The page it is on, for what comes first there.
    var page: AppModel.Tab?

    var body: some View {
        extras
        let connected = live && model.connection.phase == .connected
        let sections = ComputerMenuItem.sections(
            live: live || model.retainedHost(id), failed: computer.map { model.failure($0) != nil } ?? false, gui: computer?.nearby?.hasGUI != false,
            power: connected && !model.connection.host.power.isEmpty, wakes: computer.map(model.canWake) ?? false,
            saved: computer.map { $0.saved != nil || $0.onAccount } ?? false)
        ForEach(Array(sections.enumerated()), id: \.offset) { i, items in
            if i > 0 { Divider() }
            // Its pages, and what goes between it and the phone, each side by side in one row: as a list
            // the menu is too long to fit below ⋯ on most cards.
            let rows = Self.rows.map { row in items.filter(row.contains) }.filter { $0.count > 1 }
            ForEach(rows, id: \.self) { row in CardMenuTiles { ForEach(row, id: \.self) { item($0) } } }
            ForEach(items.filter { i in !rows.contains { $0.contains(i) } }, id: \.self) { item($0) }
        }
    }

    /// 新建终端 on 终端; on 窗口 each of several displays, and the windows made the phone's size.
    @ViewBuilder private var extras: some View {
        if page == .workspace {
            Button { pick { open(.newTerminal) } } label: { Label("新建终端", systemImage: "plus.rectangle") }
            if live, model.connection.phase == .connected, let snap = model.snapshot, snap.host.hostID == id {
                let several = snap.displays.count > 1, resized = snap.host.resizedWindows
                if several {
                    ForEach(snap.displays) { d in
                        Button { pick { model.streaming = .desktop(d) } } label: { Label(model.displayLabel(d, in: snap.displays), systemImage: "desktopcomputer") }
                    }
                }
                if resized > 0 {
                    Button { pick { model.restore(nil) } } label: { Label("还原 \(resized) 个调整过的窗口", systemImage: "arrow.uturn.backward") }
                }
            }
            Divider()
        }
    }

    private static let rows: [[ComputerMenuItem]] = [[.desktop, .windows, .terminals], [.chat, .browse, .forwards]]

    private func open(_ place: ComputerPlace) {
        if let computer { model.open(place, on: computer) } else if model.connection.phase == .connected { model.go(to: place) }
    }

    @ViewBuilder
    private func item(_ item: ComputerMenuItem) -> some View {
        switch item {
        case .reconnect: Button { pick { if let computer { model.switchTo(computer) } } } label: { Label("重新连接", systemImage: "arrow.clockwise") }
        case .desktop: Button { pick { open(.desktop) } } label: { Label("桌面", systemImage: "display") }
        case .windows: Button { pick { open(.windows) } } label: { Label("窗口", systemImage: "macwindow.on.rectangle") }
        case .terminals: Button { pick { open(.terminals) } } label: { Label("终端", systemImage: "apple.terminal") }
        case .chat:
            Button { pick { open(.chat) } } label: {
                Label(live && model.chat.unread ? "会话（有新内容）" : "会话", systemImage: "bubble.left.and.bubble.right")
            }
        case .browse: Button { pick { open(.browse) } } label: { Label("电脑文件", systemImage: "folder") }
        case .forwards: Button { pick { open(.forwards) } } label: { Label("端口转发", systemImage: "arrow.left.arrow.right") }
        case .power: PowerMenu(host: model.connection.host, confirming: $confirmingPower)
        case .wake: Button { pick { if let computer { model.wake(computer) } } } label: { Label("唤醒", systemImage: "power") }
        case .edit:
            if !id.isEmpty { Button { pick { editing = EditedComputer(id: id, name: name) } } label: { Label("编辑", systemImage: "pencil") } }
        case .group:
            if !id.isEmpty { GroupMenu(ids: [id]) }
        case .disconnect: Button(role: .destructive) { pick {
            if live { model.disconnect() } else { model.core?.disconnectRetained(id) }
        } } label: { Label("断开", systemImage: "xmark.circle") }
        case .delete: Button(role: .destructive) { pick(delete) } label: { Label("删除", systemImage: "trash") }
        }
    }
}

/// ⋯ by a computer's name on 窗口 and 终端.
struct ComputerDots: View {
    @EnvironmentObject private var model: AppModel
    let id: String
    let name: String
    let page: AppModel.Tab
    @State private var editing: EditedComputer?
    @State private var confirmingPower: PowerAction?
    @State private var deleting = false

    var body: some View {
        let computer = (model.computers.mine + model.computers.nearbyOnly).first { $0.id == id }
        HeaderDots(name: name) {
            ComputerMenu(id: id, name: name, computer: computer, live: model.live(id), editing: $editing,
                         confirmingPower: $confirmingPower, delete: { deleting = true }, page: page)
        }
        .sheet(item: $editing) { ComputerEditView(id: $0.id, name: $0.name) }
        .powerConfirmation($confirmingPower, host: name, model: model)
        .modifier(DeleteComputer(computer: computer, asking: $deleting))
    }
}

/// ⋯ in a list, with what it opens drawn as on a computer's card.
struct HeaderDots<Items: View>: View {
    let name: String
    @ViewBuilder var items: Items
    @State private var shown = false

    var body: some View {
        Button { shown = true } label: {
            Image(systemName: "ellipsis")
                .font(.body.weight(.semibold))
                .foregroundStyle(Color.secondary)
                .frame(width: 30, height: 30)
                .modifier(CardPopover(shown: $shown) { items.font(.body).textCase(nil) })
                .frame(width: 44, height: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.bouncyIcon)
        .padding(.vertical, -6)
        .padding(.trailing, -10)
        .accessibilityLabel("\(name) 的更多操作")
    }
}

/// Asked before a computer is taken off the phone. As every question here, an alert, in the middle of the
/// screen: a confirmationDialog comes up at whatever row it is attached to.
private struct DeleteComputer: ViewModifier {
    @EnvironmentObject private var model: AppModel
    let computer: Computer?
    @Binding var asking: Bool

    func body(content: Content) -> some View {
        content.alert("删除「\(computer?.name ?? "")」？", isPresented: $asking, presenting: computer) { c in
            Button("删除", role: .destructive) { model.removeLinkedDevice(c.id) }
            Button("取消", role: .cancel) {}
        } message: { c in
            Text(DeletePlan.note(for: c, password: model.unlockSaved.contains(c.id)))
        }
    }
}

extension AppModel {
    /// Connected to it, or on the way.
    func live(_ id: String) -> Bool {
        connection.phase != .idle && connection.phase != .failed && !id.isEmpty
            && id == (connection.host.hostID.isEmpty ? dialing.id : connection.host.hostID)
    }

    /// How a computer is, by its name on 窗口 and 终端; "" while connecting (ComputerHeader spins).
    func headerState(_ c: Computer) -> String {
        waking[c.id] != nil ? "正在唤醒…" : live(c.id) && connection.isConnecting ? "" : c.reach.text
    }
}

private struct ComputerRow: View {
    @EnvironmentObject private var model: AppModel
    let computer: Computer
    var showID = false

    private var isCurrent: Bool {
        model.connection.phase != .idle && model.connection.phase != .failed && model.connection.host.hostID == computer.id
    }

    var body: some View {
        Button {
            // A swipe that ends on the card, or a hold that opened its menu, isn't a tap.
            if CardSwipe.justSwiped || HoldGate.justHeld { return }
            // One that just failed says why first, with 重新连接 there.
            if let f = model.failure(computer) { failure = f } else { model.switchTo(computer) }
        } label: {
            HStack(spacing: 14) {
                ScreenThumb(image: model.cardPicture(computer.id),
                            badge: badge, dim: computer.reach == .offline && !model.retainedHost(computer.id),
                            server: computer.nearby.map { !$0.hasGUI } == true)
                row
            }
            .padding(.trailing, cardMenuWidth)
            .deviceCard()
        }
        .buttonStyle(.bouncyCard)
        .cardMenu(name: computer.name) { menu }
        .onAppear { model.loadScreenStill(computer.id) }
        .cardSwipe(
            (model.canWake(computer) ? [CardAction("唤醒", "power", .orange) { model.wake(computer) }] : [])
                + CardAction.manage(
                    edit: { editing = EditedComputer(id: computer.id, name: computer.name) },
                    delete: (computer.saved != nil || computer.onAccount) ? { deletingComputer = computer } : nil)
        )
        .accessibilityHint(model.failure(computer) == nil ? "" : "查看连接失败的原因")
        .sheet(item: $failure) { f in FailureSheet(name: computer.name, failure: f) { model.switchTo(computer) } }
    }
    @State private var failure: ConnectFailure?
    @Binding var editing: EditedComputer?
    @Binding var deletingComputer: Computer?

    private var menu: some View {
        ComputerMenu(id: computer.id, name: computer.name, computer: computer, live: false,
                     editing: $editing, confirmingPower: .constant(nil)) { deletingComputer = computer }
    }

    private var row: some View {
            HStack(spacing: 14) {
                VStack(alignment: .leading, spacing: 4) {
                    HStack(spacing: 6) {
                        Text(computer.name).font(.body.weight(.semibold))
                            .foregroundStyle(computer.reach == .offline ? Color.secondary : Color.primary).lineLimit(1)
                        if showID { ShortID(id: computer.id) }
                    }
                    if !computer.found, model.waking[computer.id] != nil {
                        HStack(spacing: 4) {
                            ProgressView().controlSize(.mini)
                            Text("正在唤醒…").lineLimit(1)
                        }
                        .font(.footnote)
                        .foregroundStyle(Color.secondary)
                    } else if shownFailure == nil {
                        Text(subtitle).font(.subheadline).foregroundStyle(Color.secondary).lineLimit(1)
                    }
                }
                Spacer(minLength: 0)
            }
    }

    /// The failure the card shows. One found offline stays so when nothing answered there.
    private var shownFailure: ConnectFailure? {
        guard let f = model.failure(computer), f.answered || computer.reach != .offline else { return nil }
        return f
    }

    private var badge: ScreenThumb.Badge {
        if model.retainedHost(computer.id) { return .init(text: say("已连接", "Connected"), color: .green) }
        if let f = shownFailure { return .init(text: f.label, color: .orange) }
        return .computer(computer.reach)
    }

    private var subtitle: String {
        // The first computer this phone finds: what to do with it. Where it is, its picture says.
        if !model.retainedHost(computer.id), model.saved.isEmpty, !computer.onAccount, computer.found { return say("点一下连接", "Tap to connect") }
        var parts: [String] = []
        if model.retainedHost(computer.id) {
            parts.append(say("已连接", "Connected"))
        } else {
            switch computer.reach {
            case .lan: parts.append("局域网")
            case .relay: parts.append(say("跨网中继", "Relay"))
            case .tailscale: parts.append("Tailscale")
            case .looking: parts.append("正在查找…")
            case .offline:
                if let s = computer.saved {
                    parts.append("上次连接 " + s.lastConnected.formatted(.relative(presentation: .named)))
                } else {
                    parts.append("离线")
                }
            }
        }
        if let n = computer.nearby, !n.hasGUI { parts.append("仅终端") }
        return parts.joined(separator: " · ")
    }
}


/// A computer's screen as last seen, small, with where it is in a corner: the list's picture of it.
struct ScreenThumb: View {
    struct Badge {
        var text: String
        var color: Color

        private static let looking = Self(text: say("查找中", "Searching"), color: .orange)
        private static let offline = Self(text: say("离线", "Offline"), color: .gray)

        private static func online(_ route: ServerRoute) -> Self {
            .init(text: route == .lan ? route.label : say("在线", "Online"), color: .green)
        }

        static func computer(_ reach: Computer.Reach) -> Self {
            switch reach {
            case .lan: return .online(.lan)
            case .relay: return .online(.remote)
            case .tailscale: return .online(.tailscale)
            case .looking: return .looking
            case .offline: return .offline
            }
        }

        static func server(_ reach: ServerReach, route: ServerRoute) -> Self {
            switch reach {
            case .looking: return .looking
            case .offline: return .offline
            case .online: return .online(route)
            case .unknown: return .init(text: route.label, color: route == .tailscale ? .blue : .secondary)
            }
        }
    }

    var image: UIImage?
    var badge: Badge
    var dim = false
    var server = false
    @Environment(\.arrangingCards) private var arranging
    /// In 编辑 the picture gives the tick its room, so the name and all after it stay where they are.
    private var width: CGFloat { arranging ? 150 - tickWidth : 150 }

    var body: some View {
        ZStack(alignment: .topLeading) {
            Group {
                if let image {
                    Image(uiImage: image).resizable().aspectRatio(contentMode: .fill)
                } else {
                    LinearGradient(colors: [Color(red: 0.25, green: 0.45, blue: 0.85), Color(red: 0.45, green: 0.3, blue: 0.8)],
                                   startPoint: .topLeading, endPoint: .bottomTrailing)
                        .overlay(
                            Image(systemName: server ? "server.rack" : "laptopcomputer")
                                .font(.system(size: 22, weight: .medium))
                                .foregroundStyle(.white.opacity(0.85))
                        )
                }
            }
            .frame(width: width, height: 86)
            .background(Color(uiColor: .tertiarySystemFill))
            .clipped()
            .saturation(dim ? 0 : 1)
            .opacity(dim ? 0.55 : 1)
            .overlay(
                Rectangle()
                    .strokeBorder(Color.primary.opacity(0.08), lineWidth: 0.5)
            )
            HStack(spacing: 4) {
                Circle().fill(badge.color).frame(width: 6, height: 6)
                Text(badge.text).font(.system(size: 10, weight: .semibold)).foregroundStyle(.white)
            }
            .padding(.horizontal, 6).padding(.vertical, 2)
            .background(.black.opacity(0.55), in: Capsule())
            .padding(5)
        }
        .frame(width: width, height: 86)
    }
}

extension View {
    /// A list row that is its own card: no inset, separator or cell background of the list's.
    func cardRow() -> some View {
        listRowInsets(EdgeInsets(top: 0, leading: 16, bottom: 0, trailing: 16))
            .listRowBackground(Color.clear)
            .listRowSeparator(.hidden)
    }

    /// A computer's card: its screen flush on the left, the rest on a rounded tile.
    func deviceCard() -> some View {
        background(Color(uiColor: .secondarySystemGroupedBackground))
            .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
            .contentShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
            .contentShape(.contextMenuPreview, RoundedRectangle(cornerRadius: 10, style: .continuous))
    }
}


/// ⋯ at a card's right end: what holding the card opens, in plain sight. Over the card, not in it: a
/// button inside a button's label can't be tapped.
struct CardMenu<Items: View>: ViewModifier {
    @Environment(\.arrangingCards) private var arranging
    let name: String
    @ViewBuilder var items: Items
    @State private var shown = false

    func body(content: Content) -> some View {
        content
            // Holding the card opens the same menu, but only when let go without dragging: a pull
            // that starts on a card must be the list's to refresh.
            .holdMenu { items }
            .overlay(alignment: .trailing) {
            Button { shown = true } label: {
                Image(systemName: "ellipsis")
                    .font(.body.weight(.semibold))
                    .foregroundStyle(Color.secondary)
                    .frame(width: 30, height: 30)
                    .modifier(CardPopover(shown: $shown) { items })
                    .frame(width: cardMenuWidth)
                    .frame(maxHeight: .infinity)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.bouncyIcon)
            .opacity(arranging ? 0 : 1) // the handle is in its place
            .accessibilityLabel("\(name) 的更多操作")
        }
    }
}

/// The room ⋯ takes at a card's end.
let cardMenuWidth: CGFloat = 52

extension View {
    func cardMenu(name: String, @ViewBuilder _ items: () -> some View) -> some View { modifier(CardMenu(name: name, items: items)) }
}

/// A section's title that folds it: the count, and a chevron that turns.
struct FoldHeader<Items: View>: View {
    let title: String
    @Binding var open: Bool
    var busy = false
    @ViewBuilder var menu: Items

    var body: some View {
        // A button and a hold, not a Menu: a Menu also opens on a long press, and would take a pull
        // that starts on a title away from the list.
        Button {
            if HoldGate.justHeld { return }
            withAnimation(.snappy) { open.toggle() }
        } label: {
            HStack {
                Text(title).font(.subheadline.weight(.semibold)).foregroundStyle(Color.secondary)
                if busy { ProgressView().controlSize(.mini) }
                Spacer()
                Image(systemName: "chevron.down")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color.secondary)
                    .rotationEffect(.degrees(open ? 0 : -90))
            }
            .padding(.horizontal, 4)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .holdMenu { menu }
    }
}

/// One of a group title's menu items: does its work after the menu has gone (a question can't come
/// up while it is still there).
struct FoldMenuButton: View {
    @Environment(\.menuPick) private var pick
    let title: String
    let symbol: String
    var destructive = false
    let run: () -> Void

    var body: some View {
        Button(role: destructive ? .destructive : nil) { pick(run) } label: { Label(title, systemImage: symbol) }
    }
}

/// The computer whose 编辑 page is open, with its name as it was then.
struct EditedComputer: Identifiable {
    let id: String
    let name: String
}

/// 编辑: a computer's name on this phone, and how it is watched and unlocked from here.
struct ComputerEditView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let id: String
    private let shown: String
    @State private var name: String
    @State private var edit = Edit()
    /// What the page opened with: only what was changed becomes the computer's own.
    @State private var before: Edit?
    @State private var unlock: AppModel.UnlockEntry?
    @State private var copiedIP = ""

    private var computerIPs: [String] {
        var ips: [String] = []
        if let c = model.computers.mine.first(where: { $0.id == id }) {
            let raw = c.nearby?.endpoint ?? c.saved?.endpoints ?? ""
            ips.append(contentsOf: raw.split(separator: ",").map { FoundService.address(String($0)) }
                .filter { !$0.isEmpty && $0 != "127.0.0.1" })
        }
        if let peer = model.tailnet.onlinePeers.first(where: { $0.id == id }) {
            ips.append(contentsOf: peer.ips.filter { !$0.isEmpty && $0 != "127.0.0.1" })
        }
        var seen = Set<String>()
        return ips.filter { seen.insert($0).inserted }
    }

    private func copyIP(_ ip: String) {
        UIPasteboard.general.string = ip
        copiedIP = ip
        Task {
            try? await Task.sleep(for: .seconds(1.5))
            if copiedIP == ip { copiedIP = "" }
        }
    }

    /// What the page changes of a computer's settings. Optional fields follow global defaults when nil.
    struct Edit: Equatable {
        var way = ConnectWay.auto
        var mode = PortraitMode.reflow
        /// 显示方向: sideways.
        var turned = false
        var controlMode: ControlMode?
        var joystickAction: JoystickAction?
        var leftStickKeys: LeftStickKeys?
        var joystickSpeed: JoystickSpeed?
        var quality: StreamQuality?
        var sound: Bool?
        var privacy: Bool?
        var clipboard: Bool?

        var overrideCount: Int {
            [controlMode != nil, joystickAction != nil, leftStickKeys != nil, joystickSpeed != nil,
             quality != nil, sound != nil, privacy != nil, clipboard != nil].filter { $0 }.count
        }

        mutating func clearOverrides() {
            controlMode = nil
            joystickAction = nil
            leftStickKeys = nil
            joystickSpeed = nil
            quality = nil
            sound = nil
            privacy = nil
            clipboard = nil
        }
    }

    init(id: String, name: String) {
        self.id = id
        shown = name
        _name = State(initialValue: name)
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    VStack(spacing: 6) {
                        Image(systemName: "laptopcomputer").font(.system(size: 44)).foregroundStyle(Color.accentColor)
                        Text(name.isEmpty ? shown : name).font(.title3.weight(.semibold))
                        Text(status).font(.subheadline).foregroundStyle(Color.secondary)
                    }
                    .frame(maxWidth: .infinity)
                    .listRowBackground(Color.clear)
                    .accessibilityElement(children: .combine)
                }
                Section {
                    LabeledContent {
                        TextField(shown, text: $name).multilineTextAlignment(.trailing).accessibilityLabel("名称")
                    } label: {
                        Label("名称", systemImage: "pencil")
                    }
                } footer: {
                    Text("留空则使用电脑主机名")
                }
                if !computerIPs.isEmpty {
                    Section {
                        ForEach(computerIPs, id: \.self) { ip in
                            Button { copyIP(ip) } label: {
                                LabeledContent(ServerRoute.of(ip) == .tailscale ? "Tailscale" : "局域网") {
                                    HStack(spacing: 6) {
                                        Text(ip).font(.callout.monospaced()).foregroundStyle(.secondary)
                                        if copiedIP == ip {
                                            Image(systemName: "checkmark").font(.caption.weight(.semibold)).foregroundStyle(.green)
                                        }
                                    }
                                }
                            }
                            .buttonStyle(.plain)
                            .contextMenu {
                                Button { copyIP(ip) } label: {
                                    Label("复制 \(ip)", systemImage: "doc.on.doc")
                                }
                            }
                        }
                    } header: {
                        Text("IP 地址")
                    } footer: {
                        Text("轻点或长按任意 IP 地址即可复制。")
                    }
                }
                Section {
                    Picker(selection: $edit.way) {
                        ForEach(ConnectWay.allCases) { Text($0.title).tag($0) }
                    } label: {
                        Label("连接方式", systemImage: "point.3.connected.trianglepath.dotted")
                    }
                    NavigationLink {
                        DisplayModeView(mode: $edit.mode, turned: $edit.turned, name: name.isEmpty ? shown : name)
                    } label: {
                        LabeledContent { Text(edit.mode.title) } label: { Label("显示方式", systemImage: "rectangle.portrait") }
                    }
                } footer: {
                    Text("名称、连接方式与显示方式仅属于这台电脑，不跟随全局设置。")
                }
                Section {
                    let d = UserDefaults.standard
                    let gControl = ControlMode.loadDesktop(from: d)
                    let gAction = JoystickAction(rawValue: d.string(forKey: JoystickAction.key) ?? "") ?? .dual
                    let gLeftKeys = LeftStickKeys(rawValue: d.string(forKey: JoystickAction.leftKeysKey) ?? "") ?? .wasd
                    let gSpeed = JoystickSpeed(rawValue: d.string(forKey: JoystickSpeed.key) ?? "") ?? .normal
                    let gQuality = StreamQuality(rawValue: d.string(forKey: "streamQuality") ?? "") ?? .auto
                    let gSound = d.object(forKey: "remoteSound") as? Bool ?? true
                    let gPrivacy = d.object(forKey: "desktopPrivacy") as? Bool ?? true
                    let gClipboard = d.object(forKey: "clipboardSync") as? Bool ?? true
                    let effControl = edit.controlMode ?? gControl
                    let effAction = edit.joystickAction ?? gAction

                    ComputerOverrideRow(
                        label: say("操作方式", "Control mode"),
                        isCustom: edit.controlMode != nil,
                        globalSummary: gControl.title,
                        onModeChange: { edit.controlMode = $0 ? gControl : nil }
                    ) {
                        Picker(say("操作方式", "Control mode"), selection: Binding(
                            get: { edit.controlMode ?? gControl },
                            set: { edit.controlMode = $0 }
                        )) {
                            ForEach(ControlMode.allCases) { Text($0.title).tag($0) }
                        }
                        .pickerStyle(.segmented)
                    }

                    if effControl == .joystick {
                        ComputerOverrideRow(
                            label: say("摇杆布局", "Joystick layout"),
                            isCustom: edit.joystickAction != nil,
                            globalSummary: gAction.title,
                            onModeChange: { edit.joystickAction = $0 ? gAction : nil }
                        ) {
                            Picker(say("摇杆布局", "Joystick layout"), selection: Binding(
                                get: { edit.joystickAction ?? gAction },
                                set: { edit.joystickAction = $0 }
                            )) {
                                ForEach(JoystickAction.allCases) { Text($0.title).tag($0) }
                            }
                            .pickerStyle(.segmented)
                        }

                        if effAction == .dual {
                            ComputerOverrideRow(
                                label: say("左摇杆按键", "Left stick keys"),
                                isCustom: edit.leftStickKeys != nil,
                                globalSummary: gLeftKeys.title,
                                onModeChange: { edit.leftStickKeys = $0 ? gLeftKeys : nil }
                            ) {
                                Picker(say("左摇杆按键", "Left stick keys"), selection: Binding(
                                    get: { edit.leftStickKeys ?? gLeftKeys },
                                    set: { edit.leftStickKeys = $0 }
                                )) {
                                    ForEach(LeftStickKeys.allCases) { Text($0.title).tag($0) }
                                }
                                .pickerStyle(.segmented)
                            }
                        }

                        if effAction.hasRightStick {
                            ComputerOverrideRow(
                                label: say("指针速度", "Pointer speed"),
                                isCustom: edit.joystickSpeed != nil,
                                globalSummary: gSpeed.title,
                                onModeChange: { edit.joystickSpeed = $0 ? gSpeed : nil }
                            ) {
                                Picker(say("指针速度", "Pointer speed"), selection: Binding(
                                    get: { edit.joystickSpeed ?? gSpeed },
                                    set: { edit.joystickSpeed = $0 }
                                )) {
                                    ForEach(JoystickSpeed.allCases) { Text($0.title).tag($0) }
                                }
                                .pickerStyle(.segmented)
                            }
                        }
                    }

                    ComputerOverrideRow(
                        label: say("画质", "Quality"),
                        isCustom: edit.quality != nil,
                        globalSummary: gQuality.title,
                        onModeChange: { edit.quality = $0 ? gQuality : nil }
                    ) {
                        Picker(say("画质", "Quality"), selection: Binding(
                            get: { edit.quality ?? gQuality },
                            set: { edit.quality = $0 }
                        )) {
                            ForEach(StreamQuality.allCases) { Text($0.title).tag($0) }
                        }
                        .pickerStyle(.segmented)
                    }

                    ComputerOverrideRow(
                        label: say("播放电脑音频", "Play computer audio"),
                        isCustom: edit.sound != nil,
                        globalSummary: gSound ? say("开启", "On") : say("关闭", "Off"),
                        onModeChange: { edit.sound = $0 ? gSound : nil }
                    ) {
                        Toggle(say("播放电脑音频", "Play computer audio"), isOn: Binding(
                            get: { edit.sound ?? gSound },
                            set: { edit.sound = $0 }
                        ))
                        .labelsHidden()
                    }

                    ComputerOverrideRow(
                        label: say("隐私屏保", "Privacy screen"),
                        detail: say("控制期间将远端显示器设为黑屏", "Blank remote displays while controlling"),
                        isCustom: edit.privacy != nil,
                        globalSummary: gPrivacy ? say("开启", "On") : say("关闭", "Off"),
                        onModeChange: { edit.privacy = $0 ? gPrivacy : nil }
                    ) {
                        Toggle(say("隐私屏保", "Privacy screen"), isOn: Binding(
                            get: { edit.privacy ?? gPrivacy },
                            set: { edit.privacy = $0 }
                        ))
                        .labelsHidden()
                    }

                    ComputerOverrideRow(
                        label: say("剪贴板同步", "Clipboard sync"),
                        isCustom: edit.clipboard != nil,
                        globalSummary: gClipboard ? say("开启", "On") : say("关闭", "Off"),
                        onModeChange: { edit.clipboard = $0 ? gClipboard : nil }
                    ) {
                        Toggle(say("剪贴板同步", "Clipboard sync"), isOn: Binding(
                            get: { edit.clipboard ?? gClipboard },
                            set: { edit.clipboard = $0 }
                        ))
                        .labelsHidden()
                    }

                    if edit.overrideCount > 0 {
                        Button(role: .destructive) {
                            edit.clearOverrides()
                        } label: {
                            Text(say("全部恢复跟随全局", "Reset all to follow global"))
                        }
                    }
                } header: {
                    Text(edit.overrideCount > 0
                         ? say("操作与画面（已自定义 \(edit.overrideCount) 项）", "Controls & display (\(edit.overrideCount) custom)")
                         : say("操作与画面（全部跟随全局）", "Controls & display (following global)"))
                }
                if let unlock {
                    Section("锁屏时") {
                        NavigationLink {
                            UnlockPasswordDetail(entry: unlock)
                        } label: {
                            LabeledContent { Text(unlock.saved ? "已保存" : "未保存") } label: { Label("开机密码", systemImage: "lock") }
                        }
                    }
                }
            }
            .listRowSpacing(0) // not that of the computers' cards, which this page opens from
            .navigationTitle("编辑电脑")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) { Button("保存") { save(); dismiss() } }
            }
        }
        .onAppear(perform: load)
        .onAppear(perform: loadUnlock)
        .onChange(of: model.unlockSettings) { _, _ in loadUnlock() }
        .onChange(of: model.unlockRevision) { _, _ in loadUnlock() }
    }

    private var status: String {
        if model.connection.phase == .connected, model.connection.host.hostID == id { return "已连接" }
        let lists = model.computers
        return (lists.mine + lists.nearbyOnly).first { $0.id == id }?.reach.text ?? "离线"
    }

    private func loadUnlock() {
        unlock = model.unlockEntries().first { $0.id == id }
            ?? AppModel.UnlockEntry(id: id, name: name.isEmpty ? shown : name, saved: false, auto: false)
    }

    private func load() {
        guard before == nil else { return }
        let p = model.prefs(id)
        edit.way = model.pickedWay(id)
        edit.mode = PortraitMode.desktop(p)
        edit.turned = PortraitMode.turned(p, desktop: true)
        edit.controlMode = p.controlMode.flatMap(ControlMode.init(rawValue:))
        edit.joystickAction = p.joystickAction.flatMap(JoystickAction.init(rawValue:))
        edit.leftStickKeys = p.leftStickKeys.flatMap(LeftStickKeys.init(rawValue:))
        edit.joystickSpeed = p.joystickSpeed.flatMap(JoystickSpeed.init(rawValue:))
        edit.quality = p.quality.flatMap(StreamQuality.init(rawValue:))
        edit.sound = p.sound
        edit.privacy = p.privacy
        edit.clipboard = p.clipboard
        before = edit
    }

    private func save() {
        if name != shown { model.rename(id: id, to: name) } // unchanged: keeps following the computer's own
        guard let before else { return }
        model.setPrefs(id, edit.applied(to: model.prefs(id), from: before))
    }
}

private struct ComputerOverrideRow<Control: View>: View {
    let label: String
    var detail: String? = nil
    let isCustom: Bool
    let globalSummary: String
    let onModeChange: (Bool) -> Void
    @ViewBuilder let control: () -> Control

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .center, spacing: 8) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(label)
                    if let detail {
                        Text(detail).font(.footnote).foregroundStyle(.secondary)
                    }
                }
                Spacer(minLength: 8)
                Picker("", selection: Binding(get: { isCustom }, set: onModeChange)) {
                    Text(say("跟随", "Follow")).tag(false)
                    Text(say("自定义", "Custom")).tag(true)
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .frame(width: 116)
            }
            if isCustom {
                control()
            } else {
                Text(say("全局：\(globalSummary)", "Global: \(globalSummary)"))
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
        .padding(.vertical, 2)
    }
}

extension ComputerEditView.Edit {
    /// The computer's settings with what changed on the page, since it opened as `from`.
    func applied(to prefs: ComputerPrefs, from: Self) -> ComputerPrefs {
        var p = prefs
        if way != from.way { p.way = way == .auto ? nil : way.rawValue }
        if mode != from.mode { // picked for the computer: its desktop and its windows
            p.mode = mode.rawValue
            p.windowMode = mode.rawValue
        }
        if turned != from.turned { p.turned = turned }
        if controlMode != from.controlMode { p.controlMode = controlMode?.rawValue }
        if joystickAction != from.joystickAction { p.joystickAction = joystickAction?.rawValue }
        if leftStickKeys != from.leftStickKeys { p.leftStickKeys = leftStickKeys?.rawValue }
        if joystickSpeed != from.joystickSpeed { p.joystickSpeed = joystickSpeed?.rawValue }
        if quality != from.quality { p.quality = quality?.rawValue }
        if sound != from.sound { p.sound = sound }
        if privacy != from.privacy { p.privacy = privacy }
        if clipboard != from.clipboard { p.clipboard = clipboard }
        return p
    }
}

/// 编辑 › 显示方式: how the computer fits the phone, each way with what it does; and 显示方向.
private struct DisplayModeView: View {
    @Binding var mode: PortraitMode
    @Binding var turned: Bool
    let name: String

    var body: some View {
        Form {
            Section {
                ForEach(PortraitMode.general) { m in
                    Button { mode = m } label: {
                        HStack(spacing: 14) {
                            ModePicture(mode: m)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(m.title).foregroundStyle(Color.primary)
                                Text(m.detail).font(.footnote).foregroundStyle(Color.secondary)
                            }
                            Spacer(minLength: 0)
                            if mode == m { Image(systemName: "checkmark").fontWeight(.semibold).foregroundStyle(Color.accentColor) }
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(mode == m ? .isSelected : [])
                }
            } footer: {
                Text("只对「\(name)」有效。")
            }
            Section {
                Picker("显示方向", selection: $turned) {
                    Text("竖").tag(false)
                    Text("横").tag(true)
                }
            }
        }
        .navigationTitle("显示方式")
        .navigationBarTitleDisplayMode(.inline)
    }
}

/// A way for the picture to lie, drawn: a small phone, and what of the computer is on it.
private struct ModePicture: View {
    let mode: PortraitMode

    var body: some View {
        let shown = RoundedRectangle(cornerRadius: 3, style: .continuous).fill(Color.accentColor)
        ZStack {
            switch mode {
            case .reflow: shown
            case .fitWidth, .custom: shown.frame(height: 17)
            }
        }
        .frame(width: 26, height: 54)
        .padding(5)
        .overlay { RoundedRectangle(cornerRadius: 7, style: .continuous).stroke(Color.secondary, lineWidth: 2) }
        .accessibilityHidden(true)
    }
}

/// A button a card shows when swiped left.
struct CardAction: Identifiable {
    let id: String
    let title: String
    let symbol: String
    let color: Color
    let run: () -> Void

    init(_ title: String, _ symbol: String, _ color: Color, run: @escaping () -> Void) {
        id = title
        self.title = title
        self.symbol = symbol
        self.color = color
        self.run = run
    }

    /// Device cards share the same actions. Each row presents its own deletion confirmation.
    static func manage(edit: @escaping () -> Void, delete: (() -> Void)?) -> [Self] {
        var actions = [Self("编辑", "pencil", .gray, run: edit)]
        if let delete { actions.append(Self("删除", "trash", .red, run: delete)) }
        return actions
    }
}

/// Which card is swiped open: one at a time, in every list.
@MainActor @Observable final class CardSwipes {
    static let shared = CardSwipes()
    fileprivate(set) var open: UUID?
    /// The card being dragged sideways: its list holds still. By its name, so that a card that goes
    /// away in the middle of it is known to be the one: left on, the page didn't scroll any more.
    fileprivate(set) var dragged: UUID?
    var dragging: Bool { dragged != nil }

    /// A card's drag goes sideways, or ends.
    func drag(_ card: UUID, sideways: Bool) {
        if sideways { dragged = card } else if dragged == card { dragged = nil }
    }
}

/// Swiped left, a card shows its actions as rounded tiles as tall as itself, not the system's round
/// buttons; tapping the card, swiping back or touching another card puts it back.
struct CardSwipe: ViewModifier {
    /// When a card was last swiped: a swipe let go on the card must not count as tapping it.
    @MainActor static var lastSwipe = Date.distantPast
    @MainActor static var justSwiped: Bool { Date().timeIntervalSince(lastSwipe) < 0.5 }
    static let width: CGFloat = 68
    static let gap: CGFloat = 8

    /// Whether a drag's first move is sideways. Decided once: an up or down drag scrolls the list, and
    /// doesn't start moving a card when the finger later strays.
    /// A thumb's way sideways is a bow: well over half of it down or up is still sideways.
    static func sideways(_ t: CGSize) -> Bool { abs(t.width) > abs(t.height) * 1.2 }

    /// Whether a pan gesture should begin for this card. Vertical pulls return false before UIKit
    /// claims the touch, so List scrolling and pull-to-refresh work anywhere over the computer cards.
    static func shouldBegin(velocity v: CGPoint, translation t: CGPoint, isOpen: Bool) -> Bool {
        let delta = (v.x != 0 || v.y != 0) ? CGSize(width: v.x, height: v.y) : CGSize(width: t.x, height: t.y)
        guard sideways(delta) else { return false }
        return isOpen || delta.width < 0
    }

    /// How far a finger goes before that is decided. The list starts scrolling at 10, and what it has
    /// begun it doesn't give back.
    static let slack: CGFloat = 8

    /// Where the card is: `rest` is where it was before the drag, `open` how far its buttons need. Past
    /// that it follows less and less.
    static func shift(rest: CGFloat, drag: CGFloat, open: CGFloat) -> CGFloat {
        let x = min(0, rest + drag)
        return x >= -open ? x : -open + Bounce.rubber(x + open, room: room)
    }
    static let room: CGFloat = 90

    /// Let go: whether it stays open. A flick decides by its direction, a slow drag by where it is.
    static func staysOpen(shift: CGFloat, flick: CGFloat, open: CGFloat) -> Bool {
        if flick < -60 { return true }
        if flick > 60 { return false }
        return shift < -open / 2
    }

    let actions: [CardAction]
    @State private var id = UUID()
    @State private var dragX: CGFloat = 0
    private var width: CGFloat { Self.width }
    private var gap: CGFloat { Self.gap }
    private var open: CGFloat { CGFloat(actions.count) * (width + gap) }
    private var isOpen: Bool { CardSwipes.shared.open == id }
    private var shift: CGFloat { Self.shift(rest: isOpen ? -open : 0, drag: dragX, open: open) }

    func body(content: Content) -> some View {
        content
            .overlay {
                if isOpen {
                    Color.clear.contentShape(Rectangle()).onTapGesture { close() }
                }
            }
            .offset(x: shift)
            .background(alignment: .trailing) {
                HStack(spacing: gap) {
                    ForEach(actions) { a in
                        Button {
                            close()
                            a.run()
                        } label: {
                            VStack(spacing: 5) {
                                Image(systemName: a.symbol).font(.system(size: 17, weight: .semibold))
                                Text(a.title).font(.caption.weight(.medium))
                            }
                            .foregroundStyle(.white)
                            .frame(width: width)
                            .frame(maxHeight: .infinity)
                            .background(a.color, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                        }
                        .buttonStyle(.bouncy)
                    }
                }
                .opacity(shift < 0 ? 1 : 0)
                .accessibilityHidden(!isOpen)
            }
            // The card became another (connected, let go): its buttons are others, so it closes.
            .onChange(of: actions.map(\.id)) {
                if isOpen { CardSwipes.shared.open = nil }
                dragX = 0
            }
            .onDisappear {
                if isOpen { CardSwipes.shared.open = nil }
                CardSwipes.shared.drag(id, sideways: false)
            }
            .gesture(
                CardSwipePanGesture(
                    enabled: !actions.isEmpty,
                    isOpen: isOpen,
                    onBegan: {
                        if !isOpen { withAnimation(Bounce.card) { CardSwipes.shared.open = nil } }
                        CardSwipes.shared.drag(id, sideways: true)
                        CardSwipe.lastSwipe = Date()
                    },
                    onChanged: { tx in
                        CardSwipe.lastSwipe = Date()
                        dragX = tx
                    },
                    onEnded: { tx, vx in
                        CardSwipe.lastSwipe = Date()
                        let at = Self.shift(rest: isOpen ? -open : 0, drag: tx, open: open)
                        let stay = Self.staysOpen(shift: at, flick: vx * 0.2, open: open)
                        CardSwipes.shared.drag(id, sideways: false)
                        withAnimation(Bounce.card) {
                            dragX = 0
                            if stay { CardSwipes.shared.open = id } else if isOpen { CardSwipes.shared.open = nil }
                        }
                    },
                    onCancelled: {
                        CardSwipes.shared.drag(id, sideways: false)
                        withAnimation(Bounce.card) { dragX = 0 }
                    }
                )
            )
    }

    private func close() { withAnimation(Bounce.card) { CardSwipes.shared.open = nil } }
}

/// UIKit pan gesture that rejects vertical drags in `gestureRecognizerShouldBegin` so the hosting
/// `List` keeps unobstructed scrolling and pull-to-refresh anywhere over computer cards.
private struct CardSwipePanGesture: UIGestureRecognizerRepresentable {
    let enabled: Bool
    let isOpen: Bool
    let onBegan: () -> Void
    let onChanged: (CGFloat) -> Void
    let onEnded: (CGFloat, CGFloat) -> Void
    let onCancelled: () -> Void

    final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        var enabled = true
        var isOpen = false

        func gestureRecognizerShouldBegin(_ gestureRecognizer: UIGestureRecognizer) -> Bool {
            guard enabled, let pan = gestureRecognizer as? UIPanGestureRecognizer else { return false }
            let ref = pan.view?.superview ?? pan.view
            return CardSwipe.shouldBegin(velocity: pan.velocity(in: ref), translation: pan.translation(in: ref), isOpen: isOpen)
        }

        func gestureRecognizer(_ gestureRecognizer: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith otherGestureRecognizer: UIGestureRecognizer) -> Bool {
            false
        }
    }

    func makeCoordinator(converter: CoordinateSpaceConverter) -> Coordinator {
        let c = Coordinator()
        c.enabled = enabled
        c.isOpen = isOpen
        return c
    }

    func makeUIGestureRecognizer(context: Context) -> UIPanGestureRecognizer {
        let pan = UIPanGestureRecognizer()
        pan.delegate = context.coordinator
        return pan
    }

    func updateUIGestureRecognizer(_ recognizer: UIPanGestureRecognizer, context: Context) {
        context.coordinator.enabled = enabled
        context.coordinator.isOpen = isOpen
        recognizer.isEnabled = enabled
    }

    func handleUIGestureRecognizerAction(_ recognizer: UIPanGestureRecognizer, context: Context) {
        let ref = recognizer.view?.superview ?? recognizer.view
        let tx = recognizer.translation(in: ref).x
        switch recognizer.state {
        case .began:
            onBegan()
            onChanged(tx)
        case .changed:
            onChanged(tx)
        case .ended:
            onEnded(tx, recognizer.velocity(in: ref).x)
        case .cancelled, .failed:
            onCancelled()
        default:
            break
        }
    }
}

extension View {
    func cardSwipe(_ actions: [CardAction]) -> some View { modifier(CardSwipe(actions: actions)) }
}

/// Tells apart computers of the same name.
private struct ShortID: View {
    let id: String
    var body: some View {
        Text(String(id.prefix(4)).uppercased())
            .font(.caption2.monospaced().weight(.semibold))
            .foregroundStyle(Color.secondary)
            .padding(.horizontal, 5).padding(.vertical, 1)
            .background(Color.secondary.opacity(0.15), in: Capsule())
    }
}

/// 移到分组: the user's groups, 不分组, and 新建分组… that puts the computers in the new one.
private struct GroupMenu: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.menuPick) private var pick
    let ids: [String]
    var moved: () -> Void = {}

    var body: some View {
        CardSubmenu(title: "移到分组", symbol: "folder") {
            ForEach(model.computerGroups, id: \.self) { g in
                Button { pick { model.move(ids, toGroup: g); moved() } } label: {
                    CardMenuChoice(title: g, on: ids.allSatisfy { model.groupOf[$0] == g })
                }
            }
            if ids.contains(where: { model.groupOf[$0] != nil }) {
                Button { pick { model.move(ids, toGroup: nil); moved() } } label: { CardMenuChoice(title: "不分组") }
            }
            Button { pick { model.groupPrompt = GroupPrompt(computers: ids) } } label: { Label("新建分组…", systemImage: "folder.badge.plus") }
        }
    }
}

/// Asking for a group's name: a new group (with the computers to put in it), or one renamed.
struct GroupPrompt: Identifiable {
    let id = UUID()
    var renaming: String?
    var computers: [String] = []
}

private struct GroupNamePrompt: ViewModifier {
    @EnvironmentObject private var model: AppModel
    let tab: AppModel.Tab
    @State private var name = ""

    /// One page only asks: the one in front.
    private var here: Bool { model.showComputers ? tab == .computers : model.tab == tab }

    func body(content: Content) -> some View {
        content
            .alert(model.groupPrompt?.renaming == nil ? "新建分组" : "重命名分组",
                   isPresented: Binding(get: { here && model.groupPrompt != nil }, set: { if !$0, here { model.groupPrompt = nil } }),
                   presenting: model.groupPrompt) { p in
                TextField("比如 家里、公司", text: $name)
                Button("取消", role: .cancel) { model.groupPrompt = nil }
                Button("好") {
                    if let old = p.renaming { model.renameGroup(old, to: name) } else { model.addGroup(name, moving: p.computers) }
                    model.groupPrompt = nil
                }
            }
            .onChange(of: model.groupPrompt?.id) { name = model.groupPrompt?.renaming ?? "" }
    }
}

extension View {
    func groupNamePrompt(on tab: AppModel.Tab) -> some View { modifier(GroupNamePrompt(tab: tab)) }
}

/// Under 编辑's list: what is done to the computers ticked, together.
private struct ArrangeBar: View {
    @EnvironmentObject private var model: AppModel
    let picked: [Computer]
    let pickedServers: [SSHHost]
    let current: String
    let clear: () -> Void
    @State private var deleting = false

    private var empty: Bool { picked.isEmpty && pickedServers.isEmpty }

    var body: some View {
        let plan = DeletePlan(picked: picked, current: current, passwords: deleting ? model.unlockSaved : [])
        let canDelete = !plan.computers.isEmpty || !pickedServers.isEmpty
        let deleteTitle: String = {
            if !pickedServers.isEmpty && picked.isEmpty {
                return pickedServers.count == 1 ? "删除「\(pickedServers[0].displayTitle)」？" : "删除这 \(pickedServers.count) 台电脑？"
            }
            if !pickedServers.isEmpty {
                return "删除这 \(plan.computers.count + pickedServers.count) 台电脑？"
            }
            return plan.title
        }()
        let deleteNote: String = {
            if !pickedServers.isEmpty && picked.isEmpty {
                return "只从列表移除，不影响电脑本身。"
            }
            return plan.note
        }()
        ArrangeActions(empty: empty, delete: { deleting = true }) {
            GroupMenu(ids: picked.map(\.id) + pickedServers.map(\.id), moved: clear)
        }
        .alert(deleteTitle, isPresented: $deleting) {
            if canDelete {
                Button("删除", role: .destructive) {
                    plan.computers.forEach { model.removeLinkedDevice($0.id) }
                    pickedServers.forEach(model.removeSSHHost)
                    clear()
                }
            }
            Button(canDelete ? "取消" : "好", role: .cancel) {}
        } message: {
            Text(deleteNote)
        }
    }
}

/// Shared by 电脑 and 工作台 while multiple rows can be selected.
struct ArrangeActions<GroupPicker: View>: View {
    let empty: Bool
    let delete: () -> Void
    @ViewBuilder var groupPicker: GroupPicker

    var body: some View {
        HStack(spacing: 12) {
            groupPicker
                .frame(maxWidth: .infinity, minHeight: 50)
                .background(Color(uiColor: .secondarySystemGroupedBackground), in: Capsule())
            Button(role: .destructive, action: delete) {
                Label("删除", systemImage: "trash").frame(maxWidth: .infinity, minHeight: 50).contentShape(Capsule())
            }
            .foregroundStyle(empty ? Color.secondary : Color.red)
            .background(Color(uiColor: .secondarySystemGroupedBackground), in: Capsule())
        }
        .disabled(empty)
        .buttonStyle(.bouncy)
        .font(.body.weight(.medium))
        .padding(.horizontal, 16).padding(.vertical, 8)
    }
}

/// What 编辑 has nothing to do with: still there, but not to be opened by a stray tap.
private struct NotArranged: ViewModifier {
    let on: Bool
    func body(content: Content) -> some View { content.disabled(on).opacity(on ? 0.4 : 1) }
}

/// A card dragged by its handle in 编辑, and how far.
struct CardDrag {
    let id: String
    let by: CGFloat

    /// Every computer in its place once `id` is let go in `group`, under `after` (nil: first there).
    static func placed(_ rows: [(group: String?, ids: [String])], moving id: String, to group: String?, after: String?) -> [(id: String, group: String?)] {
        rows.flatMap { g, ids -> [(id: String, group: String?)] in
            var ids = ids.filter { $0 != id }
            if g == group { ids.insert(id, at: after.flatMap { ids.firstIndex(of: $0) }.map { $0 + 1 } ?? 0) }
            return ids.map { ($0, g) }
        }
    }
}

/// Where the titles and the cards are on the screen. Not observed: it changes with every scroll, and is only
/// read while a card is dragged.
@MainActor final class CardFrames {
    private var at: [String: (owner: UUID, frame: CGRect)] = [:]

    subscript(key: String) -> CGRect? { at[key]?.frame }
    func set(_ key: String, _ frame: CGRect, by owner: UUID) { at[key] = (owner, frame) }
    /// A card moved to another group is a new row, there before the old one goes: only its own is taken away.
    func remove(_ key: String, by owner: UUID) { if at[key]?.owner == owner { at[key] = nil } }
}

private struct PlaceInList: ViewModifier {
    let key: String
    let frames: CardFrames
    @State private var owner = UUID()
    @State private var last = Last()
    private final class Last { var frame: CGRect? }

    func body(content: Content) -> some View {
        content
            .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: {
                last.frame = $0
                frames.set(key, $0, by: owner)
            }
            // Back on screen where it was: its place hasn't changed, so it isn't told again.
            .onAppear { if let f = last.frame { frames.set(key, f, by: owner) } }
            .onDisappear { frames.remove(key, by: owner) }
    }
}

extension EnvironmentValues {
    /// 编辑 is on: the cards leave their end to the handle.
    @Entry var arrangingCards = false
}

/// The room beside a card for its tick in 编辑.
let tickWidth: CGFloat = 40

/// Both lists use a stationary selection target. Workspace uses the List's own reorder handle.
struct ArrangeCard: ViewModifier {
    let on: Bool
    let name: String
    let picked: Bool
    var lifted = false
    var draggable = true
    var toggle: () -> Void = {}
    var moved: (DragGesture.Value) -> Void = { _ in }
    var dropped: () -> Void = {}
    var cancelled: () -> Void = {}
    @GestureState private var held = false

    func body(content: Content) -> some View {
        content
            .allowsHitTesting(!on)
            .accessibilityHidden(on)
            .padding(.leading, on ? tickWidth : 0)
            .overlay {
                if on {
                    Button(action: toggle) {
                        Image(systemName: picked ? "checkmark.circle.fill" : "circle")
                            .font(.title2)
                            .foregroundStyle(picked ? Color.accentColor : Color(uiColor: .tertiaryLabel))
                            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(name)
                    .accessibilityAddTraits(picked ? .isSelected : [])
                }
            }
            .overlay(alignment: .trailing) {
                if on, draggable {
                    Image(systemName: "line.3.horizontal")
                        .font(.body.weight(.semibold))
                        .foregroundStyle(Color.secondary)
                        .frame(width: cardMenuWidth)
                        .frame(maxHeight: .infinity)
                        .contentShape(Rectangle())
                        // At once, no hold first: the list stops scrolling as soon as the handle is touched.
                        .highPriorityGesture(
                            DragGesture(minimumDistance: 0, coordinateSpace: .global)
                                .updating($held) { _, h, _ in h = true }
                                .onChanged(moved)
                                .onEnded { _ in dropped() }
                        )
                        .accessibilityLabel("拖动 \(name)")
                }
            }
            .opacity(lifted ? 0.3 : 1)
            // Taken away (a call, a system gesture) rather than let go: back where it was.
            .onChange(of: held) { if !held { Task { cancelled() } } }
            .onDisappear { if lifted { cancelled() } } // the computer is gone, and its handle with it
    }
}

/// Compact card in 自动发现 for a newly discovered SnowRemote computer before its first successful connection.
/// Once connected (or paired), AppModel saves it to `mine` and it graduates into 我的设备 with a screen thumbnail.
private struct AutoDiscoveredComputerCard: View {
    @EnvironmentObject private var model: AppModel
    let computer: Computer
    let isConnecting: Bool
    let onIgnore: () -> Void
    @State private var failure: ConnectFailure?

    var body: some View {
        let fail = model.failure(computer)
        let isServer = computer.nearby?.hasGUI == false
        Button {
            if CardSwipe.justSwiped || HoldGate.justHeld || isConnecting { return }
            if let fail { failure = fail } else { model.switchTo(computer) }
        } label: {
            HStack(spacing: 14) {
                Image(systemName: isServer ? "terminal" : "laptopcomputer")
                    .font(.title3)
                    .foregroundStyle(Color.accentColor)
                    .frame(width: 36, height: 28)
                VStack(alignment: .leading, spacing: 3) {
                    Text(computer.name.isEmpty ? "电脑" : computer.name)
                        .font(.body.weight(.medium))
                        .foregroundStyle(Color.primary)
                        .lineLimit(1)
                    HStack(spacing: 5) {
                        if isConnecting {
                            Text("正在连接…")
                        } else if let fail {
                            Circle().fill(Color.orange).frame(width: 6, height: 6)
                            Text(fail.label)
                        } else {
                            Circle().fill(Color.green).frame(width: 6, height: 6)
                            Text(isServer ? "仅终端 · \(computer.reach.text)" : computer.reach.text)
                        }
                    }
                    .font(.subheadline)
                    .foregroundStyle(Color.secondary)
                }
                Spacer(minLength: 0)
                if isConnecting {
                    ProgressView()
                } else {
                    Text("连接")
                        .font(.subheadline.weight(.medium))
                        .foregroundStyle(Color.accentColor)
                        .padding(.horizontal, 13)
                        .padding(.vertical, 7)
                        .background(Color(uiColor: .tertiarySystemFill), in: Capsule())
                }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 12)
            .contentShape(Rectangle())
            .deviceCard()
        }
        .buttonStyle(.bouncyCard)
        .holdMenu {
            FoldMenuButton(title: "连接", symbol: "play.fill") {
                if let fail { failure = fail } else { model.switchTo(computer) }
            }
            FoldMenuButton(title: "忽略", symbol: "eye.slash") {
                onIgnore()
            }
        }
        .cardSwipe([CardAction("忽略", "eye.slash", .gray) { onIgnore() }])
        .sheet(item: $failure) { f in
            FailureSheet(name: computer.name, failure: f) { model.switchTo(computer) }
        }
    }
}

/// Compact card in 自动发现 for a discovered VNC screen-sharing or SSH host on the local network.
private struct AutoDiscoveredServerCard: View {
    @EnvironmentObject private var model: AppModel
    let service: FoundService
    let onIgnore: () -> Void

    var body: some View {
        let isVNC = service.way == .vnc
        Button {
            if CardSwipe.justSwiped || HoldGate.justHeld { return }
            model.add(service)
        } label: {
            HStack(spacing: 14) {
                Image(systemName: isVNC ? "display" : "terminal")
                    .font(.title3)
                    .foregroundStyle(Color.accentColor)
                    .frame(width: 36, height: 28)
                VStack(alignment: .leading, spacing: 3) {
                    Text(service.name)
                        .font(.body.weight(.medium))
                        .foregroundStyle(Color.primary)
                        .lineLimit(1)
                    Text(isVNC ? "屏幕共享" : "SSH")
                        .font(.subheadline)
                        .foregroundStyle(Color.secondary)
                }
                Spacer(minLength: 0)
                Text("添加")
                    .font(.subheadline.weight(.medium))
                    .foregroundStyle(Color.accentColor)
                    .padding(.horizontal, 13)
                    .padding(.vertical, 7)
                    .background(Color(uiColor: .tertiarySystemFill), in: Capsule())
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 12)
            .contentShape(Rectangle())
            .deviceCard()
        }
        .buttonStyle(.bouncyCard)
        .holdMenu {
            FoldMenuButton(title: "添加", symbol: "plus") {
                model.add(service)
            }
            FoldMenuButton(title: "忽略", symbol: "eye.slash") {
                onIgnore()
            }
        }
        .cardSwipe([CardAction("忽略", "eye.slash", .gray) { onIgnore() }])
    }
}

/// Active LAN / Bonjour / Tailscale auto-discovery sheet opened from `+` → `自动发现`:
/// triggers an immediate scan, shows nearby unadded computers & servers, and lets ignored devices be restored.
private struct AutoDiscoverySheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    let ignoredMap: [String: String]
    let onRestore: (String) -> Void
    let onRestoreAll: () -> Void
    let onSelectComputer: (Computer) -> Void
    let onSelectService: (FoundService) -> Void
    let onIgnore: (String, String) -> Void

    var body: some View {
        let nearbyAll = model.computers.nearbyOnly.filter(\.found)
        let computers = nearbyAll.filter { ignoredMap[$0.id] == nil }
        let services = model.foundServers.filter { ignoredMap["srv:\($0.way.rawValue):\($0.name)"] == nil }
        let ignoredItems = ignoredMap.sorted { $0.value.localizedCaseInsensitiveCompare($1.value) == .orderedAscending }

        NavigationStack {
            List {
                if model.localNetworkOff {
                    Section {
                        Button {
                            if let settings = URL(string: UIApplication.openSettingsURLString) { openURL(settings) }
                        } label: {
                            HStack(spacing: 12) {
                                Image(systemName: "wifi.exclamationmark")
                                    .foregroundStyle(.orange)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text("未开启本地网络权限")
                                        .font(.body.weight(.medium))
                                        .foregroundStyle(.primary)
                                    Text("点此前往系统设置开启，以自动发现同一 Wi-Fi 的电脑")
                                        .font(.footnote)
                                        .foregroundStyle(.secondary)
                                }
                            }
                        }
                    }
                }

                Section {
                    ForEach(computers) { c in
                        Button { onSelectComputer(c) } label: {
                            HStack(spacing: 12) {
                                Image(systemName: c.nearby?.hasGUI == false ? "apple.terminal" : "laptopcomputer")
                                    .font(.system(size: 18, weight: .medium))
                                    .foregroundStyle(Color.accentColor)
                                    .frame(width: 28)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(c.name)
                                        .font(.body.weight(.medium))
                                        .foregroundStyle(.primary)
                                    Text(c.nearby?.hasGUI == false ? "SnowRemote · 仅终端" : (c.reach == .tailscale ? "SnowRemote · Tailscale" : "SnowRemote · 局域网"))
                                        .font(.footnote)
                                        .foregroundStyle(.secondary)
                                }
                                Spacer(minLength: 0)
                                Text("连接")
                                    .font(.subheadline.weight(.medium))
                                    .foregroundStyle(Color.accentColor)
                                    .padding(.horizontal, 12)
                                    .padding(.vertical, 6)
                                    .background(Color(uiColor: .tertiarySystemFill), in: Capsule())
                            }
                        }
                        .swipeActions(edge: .trailing, allowsFullSwipe: true) {
                            Button {
                                onIgnore(c.id, c.name)
                            } label: {
                                Label("忽略", systemImage: "eye.slash")
                            }
                            .tint(.gray)
                        }
                    }
                    ForEach(services) { s in
                        let isVNC = s.way == .vnc
                        Button { onSelectService(s) } label: {
                            HStack(spacing: 12) {
                                Image(systemName: isVNC ? "display" : "apple.terminal")
                                    .font(.system(size: 18, weight: .medium))
                                    .foregroundStyle(Color.accentColor)
                                    .frame(width: 28)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(s.name)
                                        .font(.body.weight(.medium))
                                        .foregroundStyle(.primary)
                                    Text((isVNC ? "屏幕共享 · VNC" : "SSH") + (s.host.isEmpty ? "" : " · \(s.host)"))
                                        .font(.footnote)
                                        .foregroundStyle(.secondary)
                                        .lineLimit(1)
                                }
                                Spacer(minLength: 0)
                                Text("添加")
                                    .font(.subheadline.weight(.medium))
                                    .foregroundStyle(Color.accentColor)
                                    .padding(.horizontal, 12)
                                    .padding(.vertical, 6)
                                    .background(Color(uiColor: .tertiarySystemFill), in: Capsule())
                            }
                        }
                        .swipeActions(edge: .trailing, allowsFullSwipe: true) {
                            Button {
                                onIgnore("srv:\(s.way.rawValue):\(s.name)", s.name)
                            } label: {
                                Label("忽略", systemImage: "eye.slash")
                            }
                            .tint(.gray)
                        }
                    }
                    HStack(spacing: 10) {
                        ProgressView()
                            .controlSize(.small)
                        Text(computers.isEmpty && services.isEmpty ? "正在发现同一网络下的新设备…" : "正在继续扫描附近新设备…")
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                    }
                    .padding(.vertical, 2)
                } header: {
                    if !computers.isEmpty || !services.isEmpty {
                        Text("附近设备")
                    }
                } footer: {
                    if computers.isEmpty && services.isEmpty {
                        Text("确保电脑已在 snowremote.com 下载并打开 SnowRemote，且处于同一 Wi-Fi。")
                    }
                }

                if !ignoredItems.isEmpty {
                    Section {
                        ForEach(ignoredItems, id: \.key) { key, name in
                            let liveComp = nearbyAll.first { $0.id == key }
                            HStack(spacing: 12) {
                                Image(systemName: "eye.slash")
                                    .font(.system(size: 16))
                                    .foregroundStyle(.secondary)
                                    .frame(width: 28)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(liveComp?.name ?? name)
                                        .font(.body)
                                    Text(liveComp != nil ? "已忽略 · 当前在线" : "已忽略")
                                        .font(.footnote)
                                        .foregroundStyle(.secondary)
                                }
                                Spacer(minLength: 0)
                                Button("恢复") {
                                    onRestore(key)
                                }
                                .font(.subheadline.weight(.medium))
                                .buttonStyle(.borderless)
                            }
                        }
                    } header: {
                        HStack {
                            Text("已忽略")
                            Spacer()
                            if ignoredItems.count > 1 {
                                Button("全部恢复") {
                                    onRestoreAll()
                                }
                                .font(.footnote.weight(.medium))
                                .textCase(nil)
                            }
                        }
                    }
                }
            }
            .navigationTitle(say("发现新设备", "Discover new devices"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("完成") { dismiss() }
                }
            }
            .task {
                await model.refreshPulled()
            }
        }
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
    }
}

private struct NearbyDiscoveryBanner: View {
    let count: Int
    let previewNames: [String]
    let action: () -> Void

    private var summary: String {
        let head = previewNames.prefix(2).joined(separator: " · ")
        if previewNames.count > 2 { return "\(head) 等" }
        return head.isEmpty ? "点此一键连接或添加" : head
    }

    var body: some View {
        Button(action: action) {
            HStack(spacing: 10) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("发现 \(count) 台新设备")
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(.primary)
                    Text(summary)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
                Spacer(minLength: 4)
                HStack(spacing: 3) {
                    Text("查看")
                        .font(.subheadline.weight(.medium))
                    Image(systemName: "chevron.right")
                        .font(.caption.weight(.semibold))
                }
                .foregroundStyle(Color.accentColor)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .deviceCard()
    }
}
