import SwiftUI

/// 终端, like 窗口: what waits for you on top, then each computer with its terminals and 新建终端
/// (the connected one live, the others one tap from connecting), then the SSH servers.
struct TerminalsView: View {
    @EnvironmentObject private var model: AppModel
    @State private var query = ""
    @State private var searching = false
    @State private var sorting = false
    @State private var addingSSH = false
    @AppStorage(SavedTerminals.key) private var savedRaw = ""
    @AppStorage("terminalOrder") private var sort: ListSort = .manual
    @AppStorage(ManualOrder.key) private var orderRaw = ""
    @AppStorage(FoldedLists.key) private var foldedRaw = "[]"

    /// No computer and no server yet: the 电脑 page's guide, not an empty one.
    private var nothing: Bool {
        connected == nil && model.sshHosts.isEmpty && model.computers.mine.isEmpty && model.terminalPath.isEmpty
    }

    var body: some View {
        if nothing {
            NavigationStack { ComputerList(embedded: true, title: say("终端", "Terminal")) }
        } else {
            page
        }
    }

    private var page: some View {
        NavigationStack(path: $model.terminalPath) {
            Group {
                if sorting { SortPage(sort: $sort, orderRaw: $orderRaw, groups: groups) } else { list }
            }
                .navigationTitle("终端")
                .toolbarTitleDisplayMode(.inlineLarge)
                .toolbar {
                    if sorting {
                        ToolbarItem(placement: .confirmationAction) {
                            Button("完成") { withAnimation { sorting = false } }.fontWeight(.semibold)
                        }
                    } else {
                        ToolbarItemGroup(placement: .topBarTrailing) {
                            SearchButton(label: "搜索终端或服务器", searching: $searching)
                            SortButton(sorting: $sorting)
                            Button { addingSSH = true } label: { Image(systemName: "plus") }
                                .accessibilityLabel("添加 SSH 服务器")
                        }
                    }
                }
                .pageSearch($query, $searching, prompt: "搜索终端或服务器")
                .navigationDestination(for: TermSession.self) { s in
                    TerminalScreen(session: s)
                }
                .sheet(isPresented: Binding(get: { model.newTerminalSheet && model.streaming == nil }, set: { model.newTerminalSheet = $0 })) { NewTerminalSheet() }
                .groupNamePrompt(on: .terminals)
                .sheet(isPresented: $addingSSH) { SSHHostEditor(host: SSHHost()) }
                .presentsServers()
        }
    }

    private var connected: StateSnapshot? {
        model.connection.phase == .connected ? model.snapshot : nil
    }

    /// A computer's terminals in the order picked. They come oldest first: 按最近 turns them round.
    private func ordered<T>(_ items: [T], _ list: String, id: (T) -> String, name: (T) -> String) -> [T] {
        switch sort {
        case .manual: ManualOrder.apply(items, ManualOrder.decode(orderRaw)[list] ?? [], id: id)
        case .recent: items.reversed()
        case .name: items.sorted { name($0).localizedStandardCompare(name($1)) == .orderedAscending }
        }
    }

    private static func title(_ s: TermSession) -> String { s.title.isEmpty ? "终端" : s.title }

    /// What 排序 lists: each computer's terminals, then the servers.
    private var groups: [SortPage.Group] {
        func icon(_ name: String) -> AnyView { AnyView(Image(systemName: name).font(.title3).foregroundStyle(Color.accentColor)) }
        var out: [SortPage.Group] = []
        let here = connected?.host.hostID ?? ""
        if let snap = connected {
            let list = ManualOrder.terminals(here)
            let mine = ordered(snap.sessions.filter(\.running), list, id: \.sessionID, name: Self.title)
            if !mine.isEmpty {
                out.append(.init(id: list, header: AnyView(ComputerHeader(name: name(of: snap), state: "已连接", on: true)),
                                 items: mine.map { .init(id: $0.sessionID, name: Self.title($0), icon: icon("apple.terminal")) }))
            }
        }
        let last = SavedTerminals.decode(savedRaw)
        for c in model.computers.mine where c.id != here && (c.reach != .offline || model.canWake(c)) {
            guard let mine = last[c.id], !mine.isEmpty else { continue }
            let list = ManualOrder.terminals(c.id)
            out.append(.init(id: list, header: AnyView(ComputerHeader(name: c.name, state: c.reach.text, on: c.found)),
                             items: ordered(mine, list, id: \.id, name: \.name).map { .init(id: $0.id, name: $0.name, icon: icon("apple.terminal")) }))
        }
        if !model.sshHosts.isEmpty {
            out.append(.init(id: ManualOrder.servers, header: AnyView(Text("服务器")),
                             items: ordered(model.sshHosts, ManualOrder.servers, id: \.id, name: \.displayTitle)
                                 .map { .init(id: $0.id, name: $0.displayTitle, icon: icon($0.isDesktop ? "display" : "terminal")) }))
        }
        return out
    }

    private func name(of snap: StateSnapshot) -> String {
        model.computerNames[snap.host.hostID] ?? (snap.host.hostname.isEmpty ? "这台电脑" : snap.host.hostname)
    }

    private func match(_ s: String) -> Bool {
        let q = query.trimmingCharacters(in: .whitespaces)
        return q.isEmpty || s.localizedCaseInsensitiveContains(q)
    }

    private var list: some View {
        let snap = connected
        let q = query.trimmingCharacters(in: .whitespaces)
        let hereID = snap?.host.hostID ?? ""
        let sessions = ordered((snap?.sessions ?? []).filter { $0.running && match(Self.title($0)) },
                               ManualOrder.terminals(hereID), id: \.sessionID, name: Self.title)
        let urgent = sessions.filter { model.status(of: $0)?.needsYou == true }
        let calm = sessions.filter { model.status(of: $0)?.needsYou != true }
        let here = hereID
        let last = SavedTerminals.decode(savedRaw)
        let others = model.computers.mine.filter { c in
            c.id != here && (match(c.name) || last[c.id]?.contains { match($0.name) } == true)
        }
        let actionable = others.filter { $0.reach != .offline || model.canWake($0) }
        let sleeping = others.filter { $0.reach == .offline && !model.canWake($0) }
        let dupNames = Set(Dictionary(grouping: others, by: \.name).filter { $0.value.count > 1 }.keys)
        func displayName(_ c: Computer) -> String {
            dupNames.contains(c.name) ? "\(c.name) · \(c.id.prefix(4))" : c.name
        }
        return List {
            if !urgent.isEmpty {
                Section("等你处理") {
                    ForEach(urgent) { SessionRow(session: $0) }
                }
            }
            if let snap, q.isEmpty || !calm.isEmpty {
                let open = FoldedLists.open($foldedRaw, ManualOrder.terminals(here))
                Section {
                    if open.wrappedValue || !q.isEmpty { ForEach(calm) { SessionRow(session: $0) } }
                } header: {
                    ComputerHeader(name: name(of: snap), state: "已连接", on: true, open: q.isEmpty && !calm.isEmpty ? open : nil) {
                        if q.isEmpty {
                            HStack(spacing: 0) {
                                ComputerDots(id: here, name: name(of: snap), page: .terminals).padding(.trailing, 6)
                                HeaderPlus(label: "在 \(name(of: snap)) 上新建终端") { model.go(to: .newTerminal) }
                            }
                        }
                    }
                }
            }
            ForEach(actionable) { c in
                let open = FoldedLists.open($foldedRaw, ManualOrder.terminals(c.id))
                Section {
                    if open.wrappedValue || !q.isEmpty {
                        ForEach(ordered((last[c.id] ?? []).filter { match($0.name) || match(c.name) },
                                        ManualOrder.terminals(c.id), id: \.id, name: \.name)) { SavedTerminalRow(terminal: $0, computer: c) }
                    }
                } header: {
                    ComputerHeader(name: displayName(c), state: model.headerState(c), on: c.found,
                                   open: q.isEmpty && last[c.id]?.isEmpty == false ? open : nil) {
                        if q.isEmpty {
                            HStack(spacing: 0) {
                                ComputerDots(id: c.id, name: displayName(c), page: .terminals).padding(.trailing, 6)
                                HeaderPlus(label: "在 \(displayName(c)) 上新建终端") { model.open(.newTerminal, on: c) }
                            }
                        }
                    }
                }
            }
            // As 窗口 has it with nothing open.
            if snap != nil, q.isEmpty, sessions.isEmpty, model.sshHosts.isEmpty, actionable.allSatisfy({ (last[$0.id] ?? []).isEmpty }) {
                Section {
                    ContentUnavailableView {
                        Label("电脑上没有打开的终端", systemImage: "apple.terminal")
                    } description: {
                        Text("终端在电脑上一直运行，手机断开后再连上还能接着用")
                    } actions: {
                        Button("新建终端") { model.go(to: .newTerminal) }
                            .glassProminentButtonStyle()
                    }
                    .listRowBackground(Color.clear)
                }
            }
            SSHServersSection(adding: $addingSSH, query: q, sort: sort)
            if !sleeping.isEmpty {
                Section("离线电脑") {
                    ForEach(sleeping) { c in
                        HStack(spacing: 12) {
                            Image(systemName: "laptopcomputer")
                                .foregroundStyle(.secondary)
                                .frame(width: 24)
                            Text(displayName(c))
                                .foregroundStyle(.secondary)
                            Spacer()
                            Image(systemName: "moon.zzz")
                                .font(.footnote)
                                .foregroundStyle(.tertiary)
                        }
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .overlay {
            if !q.isEmpty, sessions.isEmpty, others.isEmpty, !model.sshHosts.contains(where: { $0.matches(q) }) {
                ContentUnavailableView.search(text: q)
            }
        }
        .refreshable {
            model.refreshState()
            try? await Task.sleep(for: .milliseconds(400))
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

    var body: some View {
        let s = session
        let host = model.snapshot?.host.hostID ?? ""
        let kept = SavedTerminals.decode(savedRaw)[host]?.contains { $0.id == s.sessionID } == true
        NavigationLink(value: s) {
            HStack(spacing: 12) {
                Image(systemName: "apple.terminal")
                    .font(.title3)
                    .foregroundStyle(Color.accentColor)
                    .frame(width: 32)
                VStack(alignment: .leading, spacing: 2) {
                    Text(s.title.isEmpty ? "终端" : s.title).foregroundStyle(Color.primary)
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
