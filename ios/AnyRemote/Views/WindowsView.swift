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
    @State private var adding = false
    @AppStorage(PinnedApps.key) private var pinnedRaw = "[]"

    var body: some View {
        NavigationStack {
            Group {
                if let snap = model.snapshot, model.connection.phase == .connected, !model.enteringDesktop {
                    WindowList(snapshot: snap, query: query, adding: $adding)
                        .searchable(text: $query, isPresented: $searching, placement: .navigationBarDrawer(displayMode: .always), prompt: "搜索应用或窗口标题")
                        .refreshable {
                            model.refreshState()
                            model.requestThumbnails(force: true)
                            try? await Task.sleep(for: .milliseconds(500))
                        }
                        .task {
                            // Fresh stills while the page is in view (not under a remote window).
                            while !Task.isCancelled {
                                if model.streaming == nil { model.requestThumbnails() }
                                try? await Task.sleep(for: model.thumbnailInterval)
                            }
                        }
                        .onChange(of: searching) { _, on in if !on { query = "" } }
                } else {
                    // No computer picked: windows added from any computer (a tap connects), else
                    // the computers, one tap from their windows.
                    let links = PinnedApps.decode(pinnedRaw)
                    let shown = model.computers.mine.filter { c in
                        c.reach != .offline || model.canWake(c) || links.contains(where: { $0.hostID == c.id })
                    }
                    if shown.isEmpty {
                        ComputerList(embedded: true)
                    } else {
                        List { OtherComputersPinned(except: nil) }
                            .listStyle(.insetGrouped)
                    }
                }
            }
            .navigationTitle("窗口")
            .navigationBarTitleDisplayMode(.inline)
        }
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

    /// Keeps which apps were open on a computer, to show while it isn't connected and none are added.
    static func saw(_ s: StateSnapshot) {
        let open = s.apps.filter { $0.category != "terminal" && !$0.windows.isEmpty }.prefix(5).map {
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
        var all = decode(raw)
        if let i = all.firstIndex(where: { $0.hostID == host.hostID && $0.appID == app.id }) {
            all.remove(at: i)
        } else {
            all.append(RemoteAppLink(hostID: host.hostID, hostName: host.hostname.isEmpty ? "电脑" : host.hostname,
                                     appID: app.id, appName: app.name))
        }
        raw = (try? String(data: JSONEncoder().encode(all), encoding: .utf8)) ?? raw
    }

    /// The apps added on a computer, in their order.
    static func order(_ raw: String, host: String) -> [String] {
        decode(raw).filter { $0.hostID == host }.map(\.appID)
    }

    /// Moves apps of one computer as a list showing ids did; the other computers' keep their places.
    static func move(_ raw: inout String, host: String, ids: [String], from: IndexSet, to: Int) {
        var shown = ids
        shown.move(fromOffsets: from, toOffset: to)
        var all = decode(raw)
        let mine = all.filter { $0.hostID == host }
        let rank = Dictionary(uniqueKeysWithValues: shown.enumerated().map { ($1, $0) })
        let sorted = mine.sorted { (rank[$0.appID] ?? .max) < (rank[$1.appID] ?? .max) }
        var k = 0
        for i in all.indices where all[i].hostID == host {
            all[i] = sorted[k]; k += 1
        }
        raw = (try? String(data: JSONEncoder().encode(all), encoding: .utf8)) ?? raw
    }

    static func remove(_ raw: inout String, _ link: RemoteAppLink) {
        let all = decode(raw).filter { $0.id != link.id }
        raw = (try? String(data: JSONEncoder().encode(all), encoding: .utf8)) ?? raw
    }
}

/// Every other computer (or every computer, while none is connected) as a section with the apps
/// added on it; a tap connects to that computer and opens the app, 添加应用 connects to it.
private struct OtherComputersPinned: View {
    @EnvironmentObject private var model: AppModel
    @AppStorage(PinnedApps.key) private var pinnedRaw = "[]"
    @AppStorage(PinnedApps.recentKey) private var recentRaw = "[]"
    let except: String?

    var body: some View {
        let links = PinnedApps.decode(pinnedRaw)
        let candidates = model.computers.mine.filter { c in
            c.id != except && (c.reach != .offline || model.canWake(c) || links.contains(where: { $0.hostID == c.id }))
        }
        let dupNames = Set(Dictionary(grouping: candidates, by: \.name).filter { $0.value.count > 1 }.keys)
        ForEach(candidates) { c in
            let added = links.filter { $0.hostID == c.id }
            // None added: the ones last seen open there.
            let mine = added.isEmpty ? PinnedApps.decode(recentRaw).filter { $0.hostID == c.id } : added
            let headerName = dupNames.contains(c.name) ? "\(c.name) · \(c.id.prefix(4))" : c.name
            Section {
                ForEach(mine) { link in
                    Button { model.open(app: link) } label: {
                        HStack(spacing: 12) {
                            SavedAppIcon(link: link)
                                .frame(width: 34, height: 34)
                            .opacity(c.reach == .offline ? 0.55 : 1)
                            Text(link.appName)
                                .font(.body.weight(.semibold))
                                .foregroundStyle(c.reach == .offline ? .secondary : .primary)
                            Spacer()
                        }
                    }
                    .disabled(c.reach == .offline && !model.canWake(c))
                    .contextMenu {
                        if !added.isEmpty {
                            Button(role: .destructive) { PinnedApps.remove(&pinnedRaw, link) } label: {
                                Label("从窗口页移除", systemImage: "minus.circle")
                            }
                        }
                    }
                    .accessibilityLabel("在 \(c.name) 上打开 \(link.appName)")
                }
                if c.reach != .offline {
                    Button { model.connect(c) } label: {
                        Label(added.isEmpty ? "连接后添加应用" : "连接", systemImage: "plus.circle")
                    }
                } else if model.canWake(c) {
                    Button { model.wake(c) } label: {
                        Label("唤醒电脑", systemImage: "power")
                    }
                }
            } header: {
                ComputerHeader(name: headerName, state: c.reach.text, on: c.found)
            }
        }
    }
}

/// The icon of an app on a computer that may not be connected, as saved when it was.
private struct SavedAppIcon: View {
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

/// A computer's section header on 窗口: a dot, its name, and whether it is reachable.
struct ComputerHeader: View {
    let name: String
    let state: String
    let on: Bool

    var body: some View {
        HStack(spacing: 6) {
            Circle().fill(on ? Color.green : Color(.tertiaryLabel)).frame(width: 7, height: 7)
            Image(systemName: "laptopcomputer")
                .font(.caption)
                .foregroundStyle(.secondary)
            Text(name).font(.subheadline.weight(.semibold)).foregroundStyle(.primary)
            Spacer()
            Text(state)
                .font(.caption.weight(.medium))
                .foregroundStyle(on ? Color.green : .secondary)
        }
        .textCase(nil)
    }
}

/// 窗口 › +: every app with a window open on the computer, a tick on the ones on the page.
private struct AddWindowsSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @AppStorage(PinnedApps.key) private var pinnedRaw = "[]"
    let snapshot: StateSnapshot

    var body: some View {
        let host = snapshot.host.hostID
        let pinned = PinnedApps.ids(pinnedRaw, host: host)
        let apps = snapshot.apps.filter { $0.category != "terminal" && !$0.windows.isEmpty }
            .sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
        NavigationStack {
            List {
                Section {
                    ForEach(apps) { app in
                        Button {
                            UIImpactFeedbackGenerator(style: .light).impactOccurred()
                            PinnedApps.toggle(&pinnedRaw, host: snapshot.host, app: app)
                        } label: {
                            HStack(spacing: 12) {
                                AppIconView(app: app, size: 30)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(app.name).foregroundStyle(.primary)
                                    Text(app.windows.count == 1 ? (app.windows[0].title.isEmpty ? "1 个窗口" : app.windows[0].title) : "\(app.windows.count) 个窗口")
                                        .font(.subheadline).foregroundStyle(.secondary).lineLimit(1)
                                }
                                Spacer()
                                Image(systemName: pinned.contains(app.id) ? "checkmark.circle.fill" : "plus.circle")
                                    .font(.title3)
                                    .foregroundStyle(pinned.contains(app.id) ? Color.accentColor : Color.secondary)
                            }
                            .contentShape(Rectangle()) // in the label: the gap in the middle takes taps too
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(pinned.contains(app.id) ? "从窗口页移除 \(app.name)" : "添加 \(app.name)")
                    }
                } footer: {
                    Text("选了应用后，窗口页只显示它们；一个都不选，就显示所有打开的窗口。应用关掉后再打开也还在。")
                }
            }
            .navigationTitle("添加窗口")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("完成") { dismiss() } }
            }
        }
    }
}

private enum WindowSort: String, CaseIterable {
    case manual = "手动排序", recent = "按最近", name = "按应用名"
}

/// One app's open windows, as shown in the list (terminal and need-you windows left out).
private struct AppGroup: Identifiable {
    let app: AppEntry
    let windows: [WindowInfo]
    var id: String { app.id }
}

private struct WindowList: View {
    @EnvironmentObject private var model: AppModel
    let snapshot: StateSnapshot
    let query: String
    @AppStorage("windowOrder") private var sort: WindowSort = .manual
    @AppStorage(PinnedApps.key) private var pinnedRaw = "[]"
    @Binding var adding: Bool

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
        switch sort {
        case .name:
            groups.sort { $0.app.name.localizedStandardCompare($1.app.name) == .orderedAscending }
        case .manual:
            // In the order they were added, or dragged into; ones found by a search but not added last.
            let order = PinnedApps.order(pinnedRaw, host: snapshot.host.hostID)
            groups.sort { (order.firstIndex(of: $0.app.id) ?? .max) < (order.firstIndex(of: $1.app.id) ?? .max) }
        case .recent: break
        }
        // AI apps on the computer that aren't open, for the empty state.
        let idle = snapshot.apps.filter { $0.isAICoding && $0.windows.isEmpty && ($0.installedGUI || $0.installedCLI) }
        let nothingOpen = snapshot.apps.allSatisfy { $0.windows.isEmpty || $0.category == "terminal" } 

        return List {
            let lock = snapshot.host.screenLocked || model.lockOpening
            if lock || PermissionBanner.needed(snapshot.host) {
                Section {
                    if lock { WindowsLockBanner(host: snapshot.host) }
                    if PermissionBanner.needed(snapshot.host) {
                        PermissionBanner(host: snapshot.host, compact: true)
                    }
                }
                .listRowInsets(EdgeInsets(top: 4, leading: 0, bottom: 4, trailing: 0))
                .listRowBackground(Color.clear)
            }

            if !urgentWins.isEmpty {
                Section("等你处理") {
                    ForEach(urgentWins, id: \.1.windowID) { app, w in
                        AppRow(app: app, window: w, showStatus: true)
                    }
                }
            }

            if q.isEmpty || !groups.isEmpty {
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
                    // 手动排序: long press and drag an app to its place.
                    .onMove(perform: sort == .manual && q.isEmpty && !everything ? { from, to in
                        PinnedApps.move(&pinnedRaw, host: snapshot.host.hostID, ids: groups.map(\.app.id), from: from, to: to)
                    } : nil)
                    Button { adding = true } label: {
                        Label(pinned.isEmpty ? "只显示常用的应用…" : "添加应用", systemImage: pinned.isEmpty ? "line.3.horizontal.decrease.circle" : "plus.circle")
                    }
                } header: {
                    HStack {
                        ComputerHeader(name: snapshot.host.hostname.isEmpty ? "这台电脑" : snapshot.host.hostname, state: "已连接", on: true)
                        Spacer()
                        ConnectedComputerMenu(snapshot: snapshot, sort: $sort)
                    }
                } footer: {
                    if everything, !pinned.isEmpty, !groups.isEmpty, q.isEmpty {
                        Text("你添加的应用都没打开，先显示所有窗口。")
                    }
                }
            }

            if q.isEmpty { OtherComputersPinned(except: snapshot.host.hostID) }

            if nothingOpen && q.isEmpty {
                Section {
                    ContentUnavailableView {
                        Label("电脑上没有打开的窗口", systemImage: "macwindow")
                    } description: {
                        Text("可以直接看整个桌面，或者打开一个应用")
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
            } else if !q.isEmpty && groups.isEmpty && urgentWins.isEmpty {
                ContentUnavailableView.search(text: q)
                    .listRowBackground(Color.clear)
            }
        }
        .listStyle(.insetGrouped)
        .sheet(isPresented: $adding) { AddWindowsSheet(snapshot: snapshot) }
    }
}

/// An app's row: icon, name, the window's title (or what its AI is doing), and a small still.
/// Tapping opens that window; a long press has the window's actions.
private struct AppRow: View {
    @EnvironmentObject private var model: AppModel
    let app: AppEntry
    let window: WindowInfo
    var showStatus = false

    var body: some View {
        let w = window
        let status = model.status(of: w)
        Button {
            model.show(app, w)
        } label: {
            HStack(spacing: 12) {
                AppIconView(app: app, size: 34)
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Text(app.name).font(.body.weight(.semibold)).lineLimit(1)
                        if showStatus, let status { AIStatusBadge(status: status) }
                    }
                    Text(w.minimized ? "已最小化" : w.otherSpace ? "\(subtitle) · 在别的桌面" : subtitle)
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
        .buttonStyle(.plain)
        .contextMenu { WindowActions(app: app, window: w) }
        .onAppear { model.thumbnailRow(w.windowID, app: app.id, visible: true) }
        .onDisappear { model.thumbnailRow(w.windowID, app: app.id, visible: false) }
        .accessibilityLabel([app.name, subtitle, w.minimized ? "已最小化" : "", status?.text ?? ""].filter { !$0.isEmpty }.joined(separator: "，"))
    }

    private var subtitle: String {
        let t = window.title == app.name ? "" : window.title
        return t.isEmpty ? "窗口" : t
    }
}

/// An extra window of an app already shown above: its title and a chevron.
private struct SubWindowRow: View {
    @EnvironmentObject private var model: AppModel
    let app: AppEntry
    let window: WindowInfo
    let index: Int

    var body: some View {
        let w = window
        Button {
            model.show(app, w)
        } label: {
            HStack(spacing: 8) {
                Text(title).font(.subheadline).lineLimit(1)
                if w.minimized { Text("已最小化").font(.caption).foregroundStyle(.secondary) }
                if let st = model.status(of: w) { AIStatusBadge(status: st) }
                Spacer()
                Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(.tertiary)
            }
            .padding(.leading, 46)
            .opacity(w.minimized ? 0.55 : 1)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .contextMenu { WindowActions(app: app, window: w) }
    }

    private var title: String {
        let t = window.title == app.name ? "" : window.title
        return t.isEmpty ? "窗口 \(index + 1)" : t
    }
}

/// A window's long-press actions.
private struct WindowActions: View {
    @EnvironmentObject private var model: AppModel
    let app: AppEntry
    let window: WindowInfo
    @AppStorage(PinnedApps.key) private var pinnedRaw = "[]"

    var body: some View {
        let w = window
        let hostInfo = model.snapshot?.host
        let host = hostInfo?.hostID ?? ""
        Button { model.show(app, w) } label: { Label("打开", systemImage: "arrow.up.forward.app") }
        if PinnedApps.ids(pinnedRaw, host: host).contains(app.id) {
            Button(role: .destructive) { if let h = hostInfo { PinnedApps.toggle(&pinnedRaw, host: h, app: app) } } label: {
                Label("从窗口页移除", systemImage: "minus.circle")
            }
        } else {
            Button { if let h = hostInfo { PinnedApps.toggle(&pinnedRaw, host: h, app: app) } } label: {
                // With none added yet the page has every window: adding the first leaves only it.
                Label(PinnedApps.ids(pinnedRaw, host: host).isEmpty ? "窗口页只显示它" : "添加到窗口页", systemImage: "plus.circle")
            }
        }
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
        if app.category != "terminal" {
            let on = model.stillApps.contains(app.id)
            Button { model.setStills(!on, for: app.id) } label: {
                Label(on ? "不显示缩略图" : "显示缩略图", systemImage: on ? "photo.badge.minus" : "photo")
            }
        }
        if app.installedCLI && app.category != "terminal" {
            Button { model.createTerminal(preset: app.id, title: app.name) } label: {
                Label("在终端里打开 \(app.name)", systemImage: "apple.terminal")
            }
        }
        Divider()
        Button {
            UIPasteboard.general.string = "\(app.name) — \(w.title) (\(Int(w.bounds.width))×\(Int(w.bounds.height)))"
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
            model.tab = .terminals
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
        .buttonStyle(.plain)
    }

    private var subtitle: String {
        let t = session.title.isEmpty ? "终端" : session.title
        return session.clients > 1 ? "\(t) · \(session.clients) 台设备在用" : t
    }
}

/// An AI app on the computer that isn't open: one tap starts it, on the computer or in a terminal.
private struct IdleAIRow: View {
    @EnvironmentObject private var model: AppModel
    let app: AppEntry

    var body: some View {
        Button {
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
        .buttonStyle(.plain)
        .contextMenu {
            if app.installedGUI && app.installedCLI {
                Button { model.createTerminal(preset: app.id, title: app.name) } label: {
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
private struct WindowsLockBanner: View {
    @EnvironmentObject private var model: AppModel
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
                Menu {
                    Button { model.unlockNow() } label: {
                        Label(model.unlockSettings.saved ? "解锁" : "输入密码解锁", systemImage: "lock.open")
                    }
                    if model.unlockSettings.saved {
                        Button { model.unlockSheet = true } label: { Label("换个密码", systemImage: "key") }
                    }
                } label: {
                    Text("解锁").font(.subheadline.weight(.semibold))
                } primaryAction: {
                    model.unlockNow()
                }
                .buttonStyle(.borderedProminent)
                .tint(.orange)
                .disabled(phase != .locked)
                .opacity(phase == .opened ? 0 : 1)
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

    var body: some View {
        ContentUnavailableView {
            Label(model.connection.isConnecting ? "正在连接…" : "还没连接电脑", systemImage: "laptopcomputer")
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
/// The connected computer's ⋯ on 窗口, in place of the toolbar's capsule and buttons: the whole
/// desktop, the order, what it can do (files, ports, power), windows to restore, and 断开连接.
private struct ConnectedComputerMenu: View {
    @EnvironmentObject private var model: AppModel
    let snapshot: StateSnapshot
    @Binding var sort: WindowSort
    @State private var confirming: PowerAction?

    var body: some View {
        let host = snapshot.host
        Menu {
            ForEach(snapshot.displays) { d in
                Button { model.streaming = .desktop(d) } label: {
                    Label(snapshot.displays.count > 1 ? model.displayLabel(d, in: snapshot.displays) : "整个桌面",
                          systemImage: "desktopcomputer")
                }
            }
            Picker(selection: $sort) {
                ForEach(WindowSort.allCases, id: \.self) { Text($0.rawValue).tag($0) }
            } label: { Label("排序：\(sort.rawValue)", systemImage: "arrow.up.arrow.down") }
            .pickerStyle(.menu)
            if host.resizedWindows > 0 {
                Button { model.restore(nil) } label: {
                    Label("还原 \(host.resizedWindows) 个调成手机尺寸的窗口", systemImage: "arrow.uturn.backward")
                }
            }
            Divider()
            ChatButton(model: model)
            Button { model.filesSheet = true } label: { Label("电脑文件", systemImage: "folder") }
            Button { model.portForwardSheet = true } label: { Label("端口转发", systemImage: "arrow.left.arrow.right") }
            PowerMenu(host: host, confirming: $confirming)
            Button(role: .destructive) { model.disconnect() } label: { Label("断开连接", systemImage: "xmark.circle") }
        } label: {
            Image(systemName: host.resizedWindows > 0 ? "ellipsis.circle.fill" : "ellipsis.circle")
                .foregroundStyle(host.resizedWindows > 0 ? Color.orange : Color.accentColor)
                .imageScale(.large)
        }
        .textCase(nil)
        .accessibilityLabel("\(host.hostname.isEmpty ? "这台电脑" : host.hostname) 的更多操作")
        .powerConfirmation($confirming, host: host.hostname, model: model)
    }
}

