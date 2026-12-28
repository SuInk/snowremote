import SwiftUI

/// The connected computer's windows, one row per app: its icon, name, latest window's title and a
/// small still; apps with several windows get a sub-row per extra window. AI windows and terminal
/// agents that need you sit in a group on top. The top bar holds the computer (it opens the 电脑
/// panel), search, the whole desktop and, for resized windows, a small status button; a locked
/// screen or missing permissions show as banners atop the list.
struct WindowsView: View {
    @EnvironmentObject private var model: AppModel
    @State private var query = ""
    @State private var searching = false
    @State private var sorting = false
    @State private var adding: AppPicking?
    @AppStorage("windowOrder") private var sort: ListSort = .manual
    @AppStorage(ManualOrder.key) private var orderRaw = ""
    @AppStorage(PinnedApps.key) private var pinnedRaw = "[]"
    @AppStorage(PinnedApps.recentKey) private var recentRaw = "[]"

    private var connected: StateSnapshot? {
        model.connection.phase == .connected && !model.enteringDesktop ? model.snapshot : nil
    }

    var body: some View {
        NavigationStack {
            // No computer to list windows of: the computers, with their own bar.
            if connected == nil, PinnedApps.computers(model, pinnedRaw, except: nil).isEmpty {
                ComputerList(embedded: true)
            } else {
                page
                    .groupNamePrompt(on: .workspace)
                    .navigationTitle("窗口")
                    .toolbarTitleDisplayMode(.inlineLarge)
                    .toolbar {
                        if sorting {
                            ToolbarItem(placement: .confirmationAction) {
                                Button("完成") { withAnimation { sorting = false } }.fontWeight(.semibold)
                            }
                        } else {
                            ToolbarItemGroup(placement: .topBarTrailing) {
                                SearchButton(label: "搜索应用或窗口", searching: $searching)
                                SortButton(sorting: $sorting)
                                Button { adding = connected.map { AppPicking(id: $0.host.hostID, name: $0.host.hostname) } } label: { Image(systemName: "plus") }
                                    .accessibilityLabel("选要显示的应用")
                                    .disabled(connected == nil)
                            }
                        }
                    }
                    .pageSearch($query, $searching, prompt: "搜索应用或窗口")
                    .sheet(item: $adding) { AddWindowsSheet(host: $0) }
            }
        }
    }

    @ViewBuilder private var page: some View {
        if sorting {
            SortPage(sort: $sort, orderRaw: $orderRaw, groups: groups)
        } else if let snap = connected {
            WindowList(snapshot: snap, query: query, adding: $adding)
                .easyRefresh { await model.refreshPulled() }
                .task {
                    // Fresh stills while the page is in view (not under a remote window).
                    while !Task.isCancelled {
                        if model.streaming == nil { model.requestThumbnails() }
                        try? await Task.sleep(for: model.thumbnailInterval)
                    }
                }
        } else {
            // No computer picked: each computer's apps, a tap connects and opens one.
            let q = query.trimmingCharacters(in: .whitespaces)
            List { OtherComputersPinned(except: nil, query: q, adding: $adding) }
                .listStyle(.insetGrouped)
                .easyRefresh { await model.refreshPulled() }
                .overlay {
                    if !q.isEmpty, !PinnedApps.computers(model, pinnedRaw, except: nil)
                        .contains(where: { !PinnedApps.listed(pinnedRaw, recentRaw, $0, query: q).isEmpty }) {
                        ContentUnavailableView.search(text: q)
                    }
                }
        }
    }

    /// What 排序 lists: each computer's apps, as the page has them.
    private var groups: [SortPage.Group] {
        var out: [SortPage.Group] = []
        if let snap = connected {
            let host = snap.host.hostID
            let apps = WindowList.onPage(snap, pinnedRaw)
            out.append(.init(
                id: ManualOrder.windows(host),
                header: AnyView(ComputerHeader(name: model.computerNames[host] ?? (snap.host.hostname.isEmpty ? "这台电脑" : snap.host.hostname), state: "已连接", on: true)),
                items: PinnedApps.sorted(apps, sort, orderRaw, pinnedRaw, host: host, id: \.id, name: \.name)
                    .map { .init(id: $0.id, name: $0.name, icon: AnyView(AppIconView(app: $0, size: 34))) }))
        }
        for c in PinnedApps.computers(model, pinnedRaw, except: connected?.host.hostID) {
            let links = PinnedApps.listed(pinnedRaw, recentRaw, c)
            if links.isEmpty { continue }
            out.append(.init(
                id: ManualOrder.windows(c.id),
                header: AnyView(ComputerHeader(name: c.name, state: c.reach.text, on: c.found)),
                items: PinnedApps.sorted(links, sort, orderRaw, pinnedRaw, host: c.id, id: \.appID, name: \.appName)
                    .map { .init(id: $0.appID, name: $0.appName, icon: AnyView(SavedAppIcon(link: $0))) }))
        }
        return out
    }
}

/// The apps put on 窗口, from every computer: [RemoteAppLink] as JSON, so @AppStorage redraws
/// every view that reads it. The connected computer's show live; the others' open by connecting.
enum PinnedApps {
    static let key = "windowsPinned"

    static func decode(_ raw: String) -> [RemoteAppLink] {
        (try? JSONDecoder().decode([RemoteAppLink].self, from: Data(raw.utf8))) ?? []
    }

    static let recentKey = "windowsRecent"

    /// Keeps which apps were open on a computer, for + and a search to find while it isn't connected.
    static func saw(_ s: StateSnapshot) {
        sawTitles(s)
        let open = s.apps.filter { $0.category != "terminal" && !$0.windows.isEmpty }.prefix(30).map {
            RemoteAppLink(hostID: s.host.hostID, hostName: s.host.hostname, appID: $0.id, appName: $0.name)
        }
        guard !open.isEmpty, !s.host.hostID.isEmpty else { return }
        let raw = UserDefaults.standard.string(forKey: recentKey) ?? "[]"
        let all = decode(raw)
        let mine = all.filter { $0.hostID == s.host.hostID }
        if Set(mine.map(\.appID)) == Set(open.map(\.appID)) { return } // only another one in front
        let next = all.filter { $0.hostID != s.host.hostID } + open
        guard let data = try? JSONEncoder().encode(next) else { return }
        UserDefaults.standard.set(String(data: data, encoding: .utf8), forKey: recentKey)
    }

    static func ids(_ raw: String, host: String) -> Set<String> {
        Set(decode(raw).filter { $0.hostID == host }.map(\.appID))
    }

    /// Which of the open apps 窗口 shows: the ones added; every one while none of those is open (or
    /// none was ever added), so that the page is never empty with windows there.
    static func shown(open: [String], added: Set<String>) -> Set<String> {
        let mine = added.intersection(open)
        return mine.isEmpty ? Set(open) : mine
    }

    static func toggle(_ raw: inout String, host: HostInfo, app: AppEntry) {
        toggle(&raw, RemoteAppLink(hostID: host.hostID, hostName: host.hostname.isEmpty ? "电脑" : host.hostname,
                                   appID: app.id, appName: app.name))
    }

    static func toggle(_ raw: inout String, _ link: RemoteAppLink) {
        var all = decode(raw)
        if let i = all.firstIndex(where: { $0.id == link.id }) { all.remove(at: i) } else { all.append(link) }
        raw = (try? String(data: JSONEncoder().encode(all), encoding: .utf8)) ?? raw
    }

    /// The apps added on a computer, in their order.
    static func order(_ raw: String, host: String) -> [String] {
        decode(raw).filter { $0.hostID == host }.map(\.appID)
    }

    /// Those apps in the order picked: 手动 as dragged, before that as they were added.
    static func sorted<T>(_ items: [T], _ sort: ListSort, _ orderRaw: String, _ pinnedRaw: String, host: String,
                          id: (T) -> String, name: (T) -> String) -> [T] {
        switch sort {
        case .recent: return items
        case .name: return items.sorted { name($0).localizedStandardCompare(name($1)) == .orderedAscending }
        case .manual:
            let dragged = ManualOrder.decode(orderRaw)[ManualOrder.windows(host)] ?? []
            return ManualOrder.apply(items, dragged + order(pinnedRaw, host: host).filter { !dragged.contains($0) }, id: id)
        }
    }

    /// The computers with a section of their own, besides the connected one.
    @MainActor static func computers(_ model: AppModel, _ raw: String, except: String?) -> [Computer] {
        let links = decode(raw)
        return model.computers.mine.filter { c in
            c.id != except && (c.reach != .offline || model.canWake(c) || links.contains(where: { $0.hostID == c.id }))
        }
    }

    /// The apps of a computer that isn't connected: the ones added. A search looks through the ones last
    /// seen open there too, and through the titles their windows had.
    static func listed(_ raw: String, _ recentRaw: String, _ c: Computer, query q: String = "") -> [RemoteAppLink] {
        let added = decode(raw).filter { $0.hostID == c.id }
        let recent = decode(recentRaw).filter { $0.hostID == c.id }
        if q.isEmpty { return added }
        let titles = titles()
        return (added + recent.filter { r in !added.contains { $0.appID == r.appID } }).filter { l in
            [c.name, l.appName, titles[l.id] ?? ""].contains { $0.localizedCaseInsensitiveContains(q) }
        }
    }

    /// What + offers for a computer that isn't connected: the ones last open there and the ones added, by name.
    static func pickable(_ raw: String, _ recentRaw: String, host: String) -> [RemoteAppLink] {
        let added = decode(raw).filter { $0.hostID == host }
        return (added + decode(recentRaw).filter { r in r.hostID == host && !added.contains { $0.appID == r.appID } })
            .sorted { $0.appName.localizedStandardCompare($1.appName) == .orderedAscending }
    }

    /// The second line of an app that isn't connected. 上次开着 comes first: a long title would push it
    /// off the row, which then reads as if the window were open now.
    static func lastOpen(_ title: String) -> String { title.isEmpty ? "上次开着" : "上次开着 · " + title }

    static let titlesKey = "windowsTitles"

    /// The title of the window each app last had in front, by RemoteAppLink.id. Kept on this phone only.
    static func titles() -> [String: String] {
        UserDefaults.standard.dictionary(forKey: titlesKey) as? [String: String] ?? [:]
    }

    private static func sawTitles(_ s: StateSnapshot) {
        guard !s.host.hostID.isEmpty else { return }
        let was = titles()
        var now = was.filter { !$0.key.hasPrefix(s.host.hostID + "/") }
        for a in s.apps where a.category != "terminal" {
            if let t = a.windows.first?.title, !t.isEmpty, t != a.name { now[s.host.hostID + "/" + a.id] = t }
        }
        if now != was { UserDefaults.standard.set(now, forKey: titlesKey) }
    }

    static func forget(_ hostID: String) {
        UserDefaults.standard.set(titles().filter { !$0.key.hasPrefix(hostID + "/") }, forKey: titlesKey)
    }

    static func remove(_ raw: inout String, _ link: RemoteAppLink) {
        let all = decode(raw).filter { $0.id != link.id }
        raw = (try? String(data: JSONEncoder().encode(all), encoding: .utf8)) ?? raw
    }
}

/// Every other computer (or every computer, while none is connected) as a section with its apps; a tap
/// connects to that computer and opens the app.
private struct OtherComputersPinned: View {
    @EnvironmentObject private var model: AppModel
    @AppStorage("windowOrder") private var sort: ListSort = .manual
    @AppStorage(ManualOrder.key) private var orderRaw = ""
    @AppStorage(PinnedApps.key) private var pinnedRaw = "[]"
    @AppStorage(PinnedApps.recentKey) private var recentRaw = "[]"
    @AppStorage(FoldedLists.key) private var foldedRaw = "[]"
    let except: String?
    var query = ""
    @Binding var adding: AppPicking?

    var body: some View {
        let candidates = PinnedApps.computers(model, pinnedRaw, except: except)
        let dupNames = Set(Dictionary(grouping: candidates, by: \.name).filter { $0.value.count > 1 }.keys)
        let pinned = Set(PinnedApps.decode(pinnedRaw).map(\.id))
        let titles = PinnedApps.titles()
        ForEach(candidates) { c in
            let mine = PinnedApps.sorted(PinnedApps.listed(pinnedRaw, recentRaw, c, query: query), sort, orderRaw, pinnedRaw,
                                         host: c.id, id: \.appID, name: \.appName)
            let open = FoldedLists.open($foldedRaw, ManualOrder.windows(c.id))
            if query.isEmpty || !mine.isEmpty {
                Section {
                    if open.wrappedValue || !query.isEmpty {
                        ForEach(mine) { link in
                            row(link, c, title: titles[link.id] ?? "", added: pinned.contains(link.id))
                        }
                        if mine.isEmpty { noneAdded(c) }
                    }
                } header: {
                    ComputerHeader(name: dupNames.contains(c.name) ? "\(c.name) · \(c.id.prefix(4))" : c.name, state: model.headerState(c), on: c.found,
                                   open: query.isEmpty ? open : nil) {
                        if query.isEmpty {
                            HStack(spacing: 0) {
                                ComputerDots(id: c.id, name: c.name, page: .workspace).padding(.trailing, 6)
                                HeaderPlus(label: "给 \(c.name) 添加窗口") { adding = AppPicking(id: c.id, name: c.name) }
                            }
                        }
                    }
                }
            }
        }
    }

    /// Under a computer none of whose apps were added: says so, and a tap does what its + does.
    private func noneAdded(_ c: Computer) -> some View {
        Button { adding = AppPicking(id: c.id, name: c.name) } label: {
            Text("还没有添加窗口，点＋添加")
                .font(.subheadline).foregroundStyle(Color.secondary)
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("\(c.name) 还没有添加窗口，添加")
    }

    private func row(_ link: RemoteAppLink, _ c: Computer, title: String, added: Bool) -> some View {
        let off = c.reach == .offline
        return Button { if !HoldGate.justHeld { model.open(app: link) } } label: {
            HStack(spacing: 12) {
                SavedAppIcon(link: link)
                    .frame(width: 34, height: 34)
                    .opacity(off ? 0.55 : 1)
                VStack(alignment: .leading, spacing: 2) {
                    Text(found(query, in: link.appName))
                        .font(.body.weight(.semibold))
                        .foregroundStyle(off ? Color.secondary : Color.primary)
                    Text(found(query, in: PinnedApps.lastOpen(title)))
                        .font(.subheadline).foregroundStyle(Color.secondary)
                }
                .lineLimit(1)
                Spacer(minLength: 8)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.bouncyCard)
        .disabled(off && !model.canWake(c))
        .swipeActions(allowsFullSwipe: false) {
            if added { Button("移除", role: .destructive) { PinnedApps.remove(&pinnedRaw, link) } }
        }
        // Holding it opens what it can do, only when let go without dragging: a pull that starts on a
        // row is the list's to refresh.
        .holdMenu(enabled: added) {
            if added {
                Button(role: .destructive) { PinnedApps.remove(&pinnedRaw, link) } label: {
                    Label("从窗口页移除", systemImage: "minus.circle")
                }
            }
        }
        .accessibilityLabel("在 \(c.name) 上打开 \(link.appName)")
    }
}

/// The icon of an app on a computer that may not be connected, as saved when it was.
struct SavedAppIcon: View {
    @EnvironmentObject private var model: AppModel
    let link: RemoteAppLink
    @State private var saved: UIImage?

    var body: some View {
        Group {
            if let img = saved {
                Image(uiImage: img).resizable().interpolation(.high)
            } else {
                AppMonogram(name: link.appName)
            }
        }
        .task(id: link.id) { saved = await model.savedIcon(host: link.hostID, app: link.appID) }
    }
}

extension Computer.Reach {
    /// In a computer's section header.
    var text: String {
        switch self {
        case .lan, .tailscale: return "在线"
        case .looking: return "正在查找…"
        case .offline: return "离线"
        }
    }
}

/// The computers folded shut on 窗口 and on 终端, by ManualOrder's names of their lists, as JSON.
enum FoldedLists {
    static let key = "foldedLists"

    static func decode(_ raw: String) -> Set<String> {
        (try? JSONDecoder().decode(Set<String>.self, from: Data(raw.utf8))) ?? []
    }

    static func setOpen(_ raw: inout String, _ list: String, _ open: Bool) {
        var all = decode(raw)
        if open { all.remove(list) } else { all.insert(list) }
        raw = (try? String(data: JSONEncoder().encode(all.sorted()), encoding: .utf8)) ?? raw
    }

    static func open(_ raw: Binding<String>, _ list: String) -> Binding<Bool> {
        Binding(get: { !decode(raw.wrappedValue).contains(list) }, set: { setOpen(&raw.wrappedValue, list, $0) })
    }
}

/// A computer's section header on 窗口 and 终端: a dot, its name, whether it is reachable, and what can
/// be done with it at the right. With open, a tap on the name folds what is under it.
struct ComputerHeader<Trailing: View>: View {
    let name: String
    let state: String
    let on: Bool
    var open: Binding<Bool>?
    @ViewBuilder var trailing: Trailing

    var body: some View {
        HStack(spacing: 7) {
            if let open {
                Button { withAnimation(.snappy) { open.wrappedValue.toggle() } } label: {
                    HStack(spacing: 7) {
                        title
                        Image(systemName: "chevron.down")
                            .font(.caption.weight(.semibold))
                            .foregroundStyle(Color.secondary)
                            .rotationEffect(.degrees(open.wrappedValue ? 0 : -90))
                        Spacer(minLength: 8)
                    }
                    .frame(minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .padding(.vertical, -6)
                .accessibilityLabel("\(name)，\(state.isEmpty ? "正在连接" : state)")
                .accessibilityValue(open.wrappedValue ? "已展开" : "已收起")
                .accessibilityHint(open.wrappedValue ? "收起" : "展开")
            } else {
                title
                Spacer(minLength: 8)
            }
            trailing
        }
        .frame(minHeight: 32)
        .textCase(nil)
    }

    @ViewBuilder private var title: some View {
        Circle().fill(on ? Color.green : Color(.tertiaryLabel)).frame(width: 7, height: 7)
        Text(name).font(.subheadline.weight(.semibold)).foregroundStyle(Color.primary).lineLimit(1)
        if state.isEmpty {
            ProgressView().controlSize(.mini).accessibilityLabel("正在连接")
        } else {
            Text(state).font(.footnote).foregroundStyle(Color.secondary).layoutPriority(1)
        }
    }
}

extension ComputerHeader where Trailing == EmptyView {
    init(name: String, state: String, on: Bool) {
        self.init(name: name, state: state, on: on) { EmptyView() }
    }
}

/// Whose apps 窗口's + picks from.
struct AppPicking: Identifiable {
    let id: String // host ID
    let name: String
}

/// 窗口 / 工作台 管理应用: lists running apps AND all installed apps on the connected computer
/// (or recently seen apps while disconnected) so any app can be pinned to the workspace.
struct AddWindowsSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @AppStorage(PinnedApps.key) private var pinnedRaw = "[]"
    let host: AppPicking
    /// As they were when it opened: one that is unticked stays, to tick again.
    @State private var before: [RemoteAppLink] = []
    @State private var query = ""

    private var live: StateSnapshot? {
        model.connection.phase == .connected && model.snapshot?.host.hostID == host.id ? model.snapshot : nil
    }

    private var q: String { query.trimmingCharacters(in: .whitespaces) }
    private func match(_ s: String) -> Bool { q.isEmpty || s.localizedCaseInsensitiveContains(q) }

    var body: some View {
        NavigationStack {
            List {
                if let live {
                    let openApps = live.apps
                        .filter { $0.category != "terminal" && !$0.windows.isEmpty && match($0.name) }
                        .sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
                    let openIDs = Set(live.apps.filter { !$0.windows.isEmpty }.map(\.id))
                    let installed = model.installedApps
                        .filter { !openIDs.contains($0.id) && match($0.name) }
                        .sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }

                    if !openApps.isEmpty {
                        Section {
                            ForEach(openApps) { app in
                                row(link(app.id, app.name), app.windows.count == 1 ? (app.windows[0].title.isEmpty ? "1 个窗口" : app.windows[0].title) : "\(app.windows.count) 个窗口") {
                                    AppIconView(app: app, size: 30)
                                }
                            }
                        } header: {
                            Text("正在运行")
                        } footer: {
                            if installed.isEmpty {
                                Text("一个都不选，就显示所有打开的窗口")
                            }
                        }
                    }
                    if !installed.isEmpty {
                        Section {
                            ForEach(installed) { app in
                                row(link(app.id, app.name), "未打开") {
                                    AppIconView(app: AppEntry(id: app.id, name: app.name), size: 30)
                                }
                                .onAppear { model.needIcon(app.id) }
                            }
                        } header: {
                            Text("已安装")
                        } footer: {
                            Text("一个都不选，就显示所有打开的窗口")
                        }
                    }
                } else {
                    Section {
                        let titles = PinnedApps.titles()
                        ForEach(before.filter { match($0.appName) }) { l in
                            row(l, titles[l.id] ?? "上次开着") { SavedAppIcon(link: l).frame(width: 30, height: 30) }
                        }
                    } footer: {
                        Text(before.isEmpty ? "连接后，这里会列出电脑上的应用" : "上次开着的应用。要选别的，先连接。")
                    }
                    if let c = model.computers.mine.first(where: { $0.id == host.id }), c.reach != .offline || model.canWake(c) {
                        Button("连接这台电脑") {
                            dismiss()
                            model.open(.windows, on: c)
                        }
                    }
                }
            }
            .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "搜索应用")
            .navigationTitle("管理工作台应用")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .principal) {
                    VStack(spacing: 0) {
                        Text("管理工作台应用").font(.headline)
                        if !host.name.isEmpty {
                            Text(host.name).font(.caption).foregroundStyle(Color.secondary).lineLimit(1)
                        }
                    }
                }
                ToolbarItem(placement: .confirmationAction) { Button("完成") { dismiss() } }
            }
        }
        .onAppear {
            before = PinnedApps.pickable(pinnedRaw, UserDefaults.standard.string(forKey: PinnedApps.recentKey) ?? "[]", host: host.id)
            if live != nil {
                model.requestInstalledApps()
            }
        }
    }

    private func link(_ id: String, _ name: String) -> RemoteAppLink {
        RemoteAppLink(hostID: host.id, hostName: host.name, appID: id, appName: name)
    }

    private func row<Icon: View>(_ link: RemoteAppLink, _ detail: String, @ViewBuilder icon: () -> Icon) -> some View {
        let on = PinnedApps.ids(pinnedRaw, host: host.id).contains(link.appID)
        return Button {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            PinnedApps.toggle(&pinnedRaw, link)
        } label: {
            HStack(spacing: 12) {
                icon()
                VStack(alignment: .leading, spacing: 2) {
                    Text(link.appName).foregroundStyle(.primary)
                    Text(detail).font(.subheadline).foregroundStyle(.secondary).lineLimit(1)
                }
                Spacer()
                Image(systemName: on ? "checkmark.circle.fill" : "plus.circle")
                    .font(.title3)
                    .foregroundStyle(on ? Color.accentColor : Color.secondary)
            }
            .contentShape(Rectangle()) // in the label: the gap in the middle takes taps too
        }
        .buttonStyle(.plain)
        .accessibilityLabel(on ? "从窗口页移除 \(link.appName)" : "添加 \(link.appName)")
    }
}

/// One app's open windows, as shown in the list (terminal and need-you windows left out).
struct AppGroup: Identifiable {
    let app: AppEntry
    let windows: [WindowInfo]
    var id: String { app.id }
}

private struct WindowList: View {
    @EnvironmentObject private var model: AppModel
    let snapshot: StateSnapshot
    let query: String
    @Binding var adding: AppPicking?
    @AppStorage("windowOrder") private var sort: ListSort = .manual
    @AppStorage(ManualOrder.key) private var orderRaw = ""
    @AppStorage(PinnedApps.key) private var pinnedRaw = "[]"
    @AppStorage(PinnedApps.recentKey) private var recentRaw = "[]"
    @AppStorage(FoldedLists.key) private var foldedRaw = "[]"

    /// The apps the page lists: the ones put on it, or all with windows while there are none.
    static func onPage(_ s: StateSnapshot, _ pinnedRaw: String) -> [AppEntry] {
        let open = s.apps.filter { $0.category != "terminal" && !$0.windows.isEmpty }
        let ids = PinnedApps.shown(open: open.map(\.id), added: PinnedApps.ids(pinnedRaw, host: s.host.hostID))
        return open.filter { ids.contains($0.id) }
    }

    var body: some View {
        let q = query.trimmingCharacters(in: .whitespaces)
        func match(_ s: String...) -> Bool { q.isEmpty || s.contains { $0.localizedCaseInsensitiveContains(q) } }

        let apps = snapshot.apps.filter { $0.category != "terminal" }
        // Need you: AI windows waiting for a yes/no or a reply.
        let urgentWins: [(AppEntry, WindowInfo)] = apps.flatMap { app in
            app.windows.filter { model.status(of: $0)?.needsYou == true }.map { (app, $0) }
        }.filter { match($0.0.name, $0.1.title) }
        // Terminals, AI ones too, are on 终端: this page is the apps' windows only.
        let urgentIDs = Set(urgentWins.map(\.1.windowID))

        // The apps put on the page, or all of them while there are none; a search looks through all.
        let pinned = PinnedApps.ids(pinnedRaw, host: snapshot.host.hostID)
        let onPage = PinnedApps.shown(open: apps.filter { !$0.windows.isEmpty }.map(\.id), added: pinned)
        let everything = pinned.isDisjoint(with: onPage)
        var groups: [AppGroup] = apps.filter { !q.isEmpty || onPage.contains($0.id) }.compactMap { app in
            let ws = app.windows.filter { !urgentIDs.contains($0.windowID) && match(app.name, $0.title) }
            return ws.isEmpty ? nil : AppGroup(app: app, windows: ws)
        }
        // Ones found by a search but not on the page come last.
        groups = PinnedApps.sorted(groups, sort, orderRaw, pinnedRaw, host: snapshot.host.hostID, id: \.app.id, name: \.app.name)
        let elsewhere = q.isEmpty ? [] : PinnedApps.computers(model, pinnedRaw, except: snapshot.host.hostID)
            .filter { !PinnedApps.listed(pinnedRaw, recentRaw, $0, query: q).isEmpty }
        // AI apps on the computer that aren't open, for the empty state.
        let idle = snapshot.apps.filter { $0.isAICoding && $0.windows.isEmpty && ($0.installedGUI || $0.installedCLI) }
        let nothingOpen = snapshot.apps.allSatisfy { $0.windows.isEmpty || $0.category == "terminal" }
        let fold = FoldedLists.open($foldedRaw, ManualOrder.windows(snapshot.host.hostID))
        let open = fold.wrappedValue || !q.isEmpty // a search looks in the folded ones too

        return List {
            let lock = snapshot.host.screenLocked || model.lockOpening
            if lock || PermissionBanner.needed(snapshot.host) {
                Section {
                    if lock { WindowsLockBanner(host: snapshot.host) }
                    if PermissionBanner.needed(snapshot.host) {
                        PermissionBanner(host: snapshot.host)
                    }
                }
                .listRowInsets(EdgeInsets(top: 4, leading: 0, bottom: 4, trailing: 0))
                .listRowBackground(Color.clear)
            }

            if !urgentWins.isEmpty {
                Section("等你处理") {
                    ForEach(urgentWins, id: \.1.windowID) { app, w in
                        AppRow(app: app, window: w, showStatus: true, query: q)
                    }
                }
            }

            if q.isEmpty || !groups.isEmpty {
                Section {
                    ForEach(open ? groups : []) { g in
                        VStack(spacing: 0) {
                            AppRow(app: g.app, window: g.windows[0], showStatus: true, query: q)
                            ForEach(g.windows.dropFirst()) { w in
                                Divider().padding(.leading, 46).padding(.top, 10)
                                SubWindowRow(app: g.app, window: w, index: g.app.windows.firstIndex(where: { $0.windowID == w.windowID }) ?? 0)
                                    .padding(.top, 10)
                            }
                        }
                        // Added to the page: it comes off, its windows stay open.
                        .swipeActions(allowsFullSwipe: false) {
                            if pinned.contains(g.app.id) {
                                Button("移除") { PinnedApps.toggle(&pinnedRaw, host: snapshot.host, app: g.app) }.tint(.red)
                            }
                        }
                    }
                } header: {
                    ComputerHeader(name: model.computerNames[snapshot.host.hostID] ?? (snapshot.host.hostname.isEmpty ? "这台电脑" : snapshot.host.hostname),
                                   state: "已连接", on: true, open: q.isEmpty ? fold : nil) {
                        if q.isEmpty {
                            let name = model.computerNames[snapshot.host.hostID] ?? snapshot.host.hostname
                            HStack(spacing: 0) {
                                ComputerDots(id: snapshot.host.hostID, name: name, page: .workspace).padding(.trailing, 6)
                                HeaderPlus(label: "给 \(name) 添加窗口") { adding = AppPicking(id: snapshot.host.hostID, name: name) }
                            }
                        }
                    }
                } footer: {
                    if open, everything, !pinned.isEmpty, !groups.isEmpty, q.isEmpty {
                        Text("添加的应用都没打开")
                    }
                }
            }

            OtherComputersPinned(except: snapshot.host.hostID, query: q, adding: $adding)

            if nothingOpen && q.isEmpty && open {
                Section {
                    ContentUnavailableView {
                        Label("电脑上没有打开的窗口", systemImage: "macwindow")
                    } actions: {
                        if let d = model.preferredDisplay(snapshot.displays) {
                            Button("看整个桌面") { model.streaming = .desktop(d) }
                                .glassProminentButtonStyle()
                        }
                    }
                    .listRowBackground(Color.clear)
                }
                if !idle.isEmpty {
                    Section {
                        ForEach(idle) { IdleAIRow(app: $0) }
                    }
                }
            } else if !q.isEmpty && groups.isEmpty && urgentWins.isEmpty && elsewhere.isEmpty {
                ContentUnavailableView.search(text: q)
                    .listRowBackground(Color.clear)
            }
        }
        .listStyle(.insetGrouped)
    }
}

/// An app's row: icon, name, the window's title (or what its AI is doing), and a small still.
/// Tapping opens that window; a long press has the window's actions.
struct AppRow: View {
    @EnvironmentObject private var model: AppModel
    let app: AppEntry
    let window: WindowInfo
    var showStatus = false
    var query = ""
    var hostName = ""

    var body: some View {
        let w = window
        let status = model.status(of: w)
        Button {
            if !HoldGate.justHeld { model.show(app, w) }
        } label: {
            HStack(spacing: 12) {
                AppIconView(app: app, size: 34)
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Text(found(query, in: app.name)).font(.body.weight(.semibold)).lineLimit(1)
                        if showStatus, let status { AIStatusBadge(status: status) }
                    }
                    let base = w.minimized ? "已最小化" : w.otherSpace ? "\(subtitle) · 在别的桌面" : subtitle
                    Text(found(query, in: [hostName, base].filter { !$0.isEmpty }.joined(separator: " · ")))
                        .font(.subheadline).foregroundStyle(.secondary).lineLimit(1)
                }
                Spacer(minLength: 8)
                if model.stillApps.contains(app.id) {
                    Still(image: model.thumbnails[w.windowID], dimmed: w.minimized) {
                        AppIconView(app: app, size: 20)
                    }
                }
            }
            .opacity(w.minimized ? 0.55 : 1)
            .contentShape(Rectangle())
        }
        .buttonStyle(.bouncyCard)
        .holdMenu { WindowActions(app: app, window: w) }
        .onAppear { model.thumbnailRow(w.windowID, app: app.id, visible: true) }
        .onDisappear { model.thumbnailRow(w.windowID, app: app.id, visible: false) }
        .accessibilityLabel([app.name, subtitle, w.minimized ? "已最小化" : "", status?.text ?? ""].filter { !$0.isEmpty }.joined(separator: "，"))
    }

    private var subtitle: String {
        let t = window.title == app.name ? "" : window.title
        return t.isEmpty ? "窗口" : t
    }
}

/// An extra window of an app already shown above: its title.
struct SubWindowRow: View {
    @EnvironmentObject private var model: AppModel
    let app: AppEntry
    let window: WindowInfo
    let index: Int

    var body: some View {
        let w = window
        Button {
            if !HoldGate.justHeld { model.show(app, w) }
        } label: {
            HStack(spacing: 8) {
                Text(title).font(.subheadline).lineLimit(1)
                if w.minimized { Text("已最小化").font(.caption).foregroundStyle(.secondary) }
                if let st = model.status(of: w) { AIStatusBadge(status: st) }
                Spacer()
            }
            .padding(.leading, 46)
            .opacity(w.minimized ? 0.55 : 1)
            .contentShape(Rectangle())
        }
        .buttonStyle(.bouncyCard)
        .holdMenu { WindowActions(app: app, window: w) }
    }

    private var title: String {
        let t = window.title == app.name ? "" : window.title
        return t.isEmpty ? "窗口 \(index + 1)" : t
    }
}

/// A window's long-press actions.
private struct WindowActions: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.menuPick) private var pick
    let app: AppEntry
    let window: WindowInfo
    @AppStorage(PinnedApps.key) private var pinnedRaw = "[]"

    var body: some View {
        let w = window
        let hostInfo = model.snapshot?.host
        let host = hostInfo?.hostID ?? ""
        Button { pick { model.show(app, w) } } label: { Label("打开", systemImage: "arrow.up.forward.app") }
        if PinnedApps.ids(pinnedRaw, host: host).contains(app.id) {
            Button(role: .destructive) { pick { if let h = hostInfo { PinnedApps.toggle(&pinnedRaw, host: h, app: app) } } } label: {
                Label("从窗口页移除", systemImage: "minus.circle")
            }
        } else {
            Button { pick { if let h = hostInfo { PinnedApps.toggle(&pinnedRaw, host: h, app: app) } } } label: {
                // With none added yet the page has every window: adding the first leaves only it.
                Label(PinnedApps.ids(pinnedRaw, host: host).isEmpty ? "窗口页只显示它" : "添加到窗口页", systemImage: "plus.circle")
            }
        }
        Button { pick { model.focus(w) } } label: { Label("在电脑上置于最前", systemImage: "macwindow.on.rectangle") }
        if w.resized {
            Button { pick { model.restore(w) } } label: { Label("还原窗口尺寸", systemImage: "arrow.uturn.backward") }
        }
        CardSubmenu(title: "调整窗口尺寸", symbol: "arrow.up.left.and.arrow.down.right") {
            ForEach([(1280.0, 800.0), (1440, 900), (1680, 1050), (1920, 1080)], id: \.0) { size in
                Button("\(Int(size.0)) × \(Int(size.1))") { pick { model.resize(w, width: size.0, height: size.1) } }
            }
        }
        if app.category != "terminal" {
            let on = model.stillApps.contains(app.id)
            Button { pick { model.setStills(!on, for: app.id) } } label: {
                Label(on ? "不显示缩略图" : "显示缩略图", systemImage: on ? "photo.badge.minus" : "photo")
            }
        }
        if app.installedCLI && app.category != "terminal" {
            Button { pick { model.createTerminal(preset: app.id, title: app.name) } } label: {
                Label("在终端里打开 \(app.name)", systemImage: "apple.terminal")
            }
        }
        Divider()
        Button {
            pick { UIPasteboard.general.string = "\(app.name) — \(w.title) (\(Int(w.bounds.width))×\(Int(w.bounds.height)))" }
        } label: {
            Label("拷贝窗口标题", systemImage: "doc.on.doc")
        }
    }
}

/// An AI agent running in one of the computer's terminals (Claude Code, Codex…) and what it's
/// doing; tapping opens the terminal.
private struct TerminalAgentRow: View {
    @EnvironmentObject private var model: AppModel
    let session: TermSession

    var body: some View {
        Button {
            model.terminalPath = [session]
            model.tab = .workspace
        } label: {
            HStack(spacing: 12) {
                Image(systemName: "apple.terminal.fill")
                    .font(.system(size: 18)).foregroundStyle(.secondary)
                    .frame(width: 34, height: 34)
                    .background(Color(uiColor: .tertiarySystemFill), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Text("终端").font(.body.weight(.semibold))
                        if let st = model.status(of: session) { AIStatusBadge(status: st) }
                    }
                    Text(subtitle).font(.subheadline).foregroundStyle(.secondary).lineLimit(1)
                }
                Spacer()
                Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(.tertiary)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.bouncyCard)
    }

    private var subtitle: String {
        let t = session.title.isEmpty ? "终端" : session.title
        return session.clients > 1 ? "\(t) · \(session.clients) 台设备在用" : t
    }
}

/// An AI app on the computer that isn't open: one tap starts it, on the computer or in a terminal.
struct IdleAIRow: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.menuPick) private var pick
    let app: AppEntry

    var body: some View {
        Button {
            guard !HoldGate.justHeld else { return }
            if app.installedGUI { model.launchApp(app) } else { model.createTerminal(preset: app.id, title: app.name) }
        } label: {
            HStack(spacing: 12) {
                AppIconView(app: app, size: 34)
                VStack(alignment: .leading, spacing: 2) {
                    Text(app.name).font(.body.weight(.semibold))
                    Text(app.installedGUI ? "在电脑上打开" : "在终端里打开").font(.subheadline).foregroundStyle(.secondary)
                }
                Spacer()
                Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(.tertiary)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.bouncyCard)
        .holdMenu(enabled: app.installedGUI && app.installedCLI) {
            if app.installedGUI && app.installedCLI {
                Button { pick { model.createTerminal(preset: app.id, title: app.name) } } label: {
                    Label("在终端里打开", systemImage: "apple.terminal")
                }
            }
        }
    }
}

/// A window's small still (16:10), until one arrives a placeholder.
private struct Still<Placeholder: View>: View {
    let image: UIImage?
    var dimmed = false
    @ViewBuilder var placeholder: Placeholder

    var body: some View {
        Color(uiColor: .tertiarySystemFill)
            .frame(width: 74, height: 46)
            .overlay {
                if let image {
                    Image(uiImage: image).resizable().scaledToFill().opacity(dimmed ? 0.45 : 1)
                } else {
                    placeholder
                }
            }
            .clipShape(RoundedRectangle(cornerRadius: 7, style: .continuous))
            .overlay {
                RoundedRectangle(cornerRadius: 7, style: .continuous)
                    .strokeBorder(Color(uiColor: .separator).opacity(0.5), lineWidth: 0.5)
            }
            .animation(.easeOut(duration: 0.2), value: image)
    }
}

/// The computer is locked: a banner atop the list, with the unlock flow behind its button.
struct WindowsLockBanner: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.menuPick) private var pick
    let host: HostInfo

    var body: some View {
        let phase = LockPhase(host: host, status: model.unlockStatus)
        HStack(spacing: 12) {
            LockGlyph(phase: phase)
            VStack(alignment: .leading, spacing: 2) {
                Text(phase.title).font(.subheadline.weight(.semibold))
                Text(phase == .opened ? "可以看到和操作窗口了" : detail).font(.footnote).foregroundStyle(.secondary)
            }
            Spacer()
            if host.canUnlock {
                Button { if !HoldGate.justHeld { model.unlockNow() } } label: {
                    Text("解锁").font(.subheadline.weight(.semibold))
                }
                .buttonStyle(.borderedProminent)
                .tint(.orange)
                .disabled(phase != .locked)
                .opacity(phase == .opened ? 0 : 1)
                // Holding it offers 换个密码, when one is saved; tapping always unlocks.
                .holdMenu(enabled: model.unlockSettings.saved) {
                    Button { pick { model.unlockNow() } } label: {
                        Label(model.unlockSettings.saved ? "解锁" : "输入密码解锁", systemImage: "lock.open")
                    }
                    if model.unlockSettings.saved {
                        Button { pick { model.unlockSheet = true } } label: { Label("换个密码", systemImage: "key") }
                    }
                }
            }
        }
        .lockShake(model.unlockFailures)
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.orange.opacity(0.12), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 16, style: .continuous).stroke(Color.orange.opacity(0.35), lineWidth: 1))
    }

    private var detail: String {
        if let s = model.unlockStatus, s.phase != .done, !s.message.isEmpty { return s.message }
        return model.unlockSettings.auto ? "已开启自动解锁" : "解锁后才能看到和操作窗口"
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

    private var onlineComputers: [Computer] {
        model.computers.mine.filter { $0.reach != .offline }
    }

    var body: some View {
        VStack(spacing: 18) {
            ZStack {
                Circle()
                    .fill(Color.accentColor.opacity(0.08))
                    .frame(width: 96, height: 96)
                RoundedRectangle(cornerRadius: 22, style: .continuous)
                    .fill(
                        LinearGradient(
                            colors: [Color.accentColor.opacity(0.20), Color.accentColor.opacity(0.08)],
                            startPoint: .topLeading,
                            endPoint: .bottomTrailing
                        )
                    )
                    .frame(width: 68, height: 68)
                    .overlay(
                        RoundedRectangle(cornerRadius: 22, style: .continuous)
                            .strokeBorder(Color.accentColor.opacity(0.28), lineWidth: 0.75)
                    )
                if model.connection.isConnecting {
                    ProgressView()
                        .controlSize(.regular)
                        .tint(Color.accentColor)
                        .accessibilityLabel("正在连接")
                } else {
                    Image(systemName: "laptopcomputer")
                        .font(.system(size: 28, weight: .medium))
                        .foregroundStyle(Color.accentColor)
                }
            }

            VStack(spacing: 6) {
                Text(model.connection.isConnecting ? "正在连接电脑…" : "还没连接电脑")
                    .font(.title3.weight(.semibold))
                    .foregroundStyle(.primary)
                Text("连接电脑后，常用的应用和终端会出现在这里")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .frame(maxWidth: 260)
            }

            Button {
                model.showComputers = true
            } label: {
                Text("选择电脑")
                    .font(.subheadline.weight(.semibold))
                    .padding(.horizontal, 18)
                    .padding(.vertical, 4)
            }
            .glassProminentButtonStyle()
            .padding(.top, 4)
        }
        .padding(.horizontal, 32)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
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
        if !host.accessibilityGranted { l.append(("辅助功能", "点击、打字、「\(PortraitMode.reflow.title)」都用不了")) }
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
            if !compact, host.os == "darwin" {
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
