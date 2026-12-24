import PhotosUI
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

/// The computers to pick from: in the 电脑 panel, and on 窗口 while no computer is picked. While
/// this phone is on neither the AnyRemote account nor Tailscale, a line under them to sign in.
struct ComputerList: View {
    @EnvironmentObject private var model: AppModel
    @EnvironmentObject private var announcements: AnnouncementsModel
    /// 编辑: computers are dragged by their handles to another place or group, and ticked to be moved
    /// or deleted together.
    @State private var arranging = false
    /// The ones ticked, by host ID.
    @State private var picked: Set<String> = []
    /// The card being dragged by its handle, and how far.
    @State private var drag: CardDrag?
    /// Where the titles ("g:…") and the cards ("c:…") are in the list, to tell where a dragged card goes.
    @State private var frames = CardFrames()
    @State private var adding: Adding?
    @State private var signingIn = false
    @State private var failure: ConnectFailure?
    /// 编辑 is shown by the list, not by the row: rows are made anew as computers come and go, which
    /// threw away what was changed on the page.
    @State private var editing: EditedComputer?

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

    private var addingSSH: Binding<Bool> {
        Binding(get: { adding == .ssh }, set: { adding = $0 ? .ssh : nil })
    }

    /// Looks for computers afresh; the spinner turns for a moment so the pull is seen.
    private func refresh() async {
        model.refreshComputers()
        try? await Task.sleep(for: .seconds(1.2))
    }
    /// Shown in a tab's page rather than the panel: no close button, the tab's title.
    var embedded: Bool
    /// The tab's title when embedded.
    var title = "窗口"

    var body: some View {
        Group {
            let lists = model.computers
            let active = model.connection.phase == .connected || model.connection.isConnecting
            let current = active ? (model.connection.host.hostID.isEmpty ? model.dialing.id : model.connection.host.hostID) : ""
            // Each group in its own section, then the ones in none. In each, the ones online first, then
            // the offline ones, each in the place the user dragged it to.
            let placed = model.inOrder(lists.mine + lists.nearbyOnly)
            let up = { (c: Computer) in model.onTop.contains(c.id) || c.id == current }
            let all = placed.filter(up) + placed.filter { !up($0) }
            // Dialed by address, or gone from the list: the current one still gets a row, at its group's end.
            let unlisted = active && !all.contains { $0.id == current }
            // Names shown more than once get a short ID, to tell the computers apart.
            let names = Dictionary(grouping: all, by: \.name).filter { $0.value.count > 1 }.keys
            let sections: [String?] = model.computerGroups.map { Optional($0) } + [nil]
            // The same list in 编辑: a tick and a handle come onto the cards, and nothing moves.
            List {
                if embedded, let a = announcements.shown {
                    Section { AnnouncementCard(announcement: a).cardRow() }
                }
                ForEach(sections, id: \.self) { group in
                    let rows = all.filter { model.groupOf[$0.id] == group }
                    let extra = unlisted && model.groupOf[current] == group
                    let count = rows.count + (extra ? 1 : 0)
                    // The ungrouped section is left out when every computer is in a group.
                    // In 编辑 it is there to drag to, last, so no card moves for it.
                    if arranging || !(group == nil && count == 0 && !model.computerGroups.isEmpty) {
                        Section {
                            if model.groupOpen(group) {
                                ForEach(rows) { c in
                                    Group {
                                        if c.id == current {
                                            CurrentConnectionRow(editing: $editing)
                                        } else {
                                            ComputerRow(computer: c, showID: names.contains(c.name), editing: $editing)
                                        }
                                    }
                                    .modifier(ArrangeCard(
                                        on: arranging, name: c.name, picked: picked.contains(c.id), lifted: drag?.id == c.id,
                                        toggle: { if picked.remove(c.id) == nil { picked.insert(c.id) } },
                                        moved: { drag = CardDrag(id: c.id, by: $0.translation.height) },
                                        dropped: { drop(all, sections) },
                                        cancelled: { drag = nil }))
                                    .modifier(PlaceInList(key: "c:" + c.id, frames: frames))
                                    .cardRow()
                                }
                                if extra {
                                    CurrentConnectionRow(editing: $editing).cardRow()
                                }
                            }
                        } header: {
                            // Still looking: a small spinner by the title, not a row of its own.
                            FoldHeader(title: "\(group ?? "我的设备") \(count)",
                                       open: Binding(get: { model.groupOpen(group) }, set: { model.setGroupOpen(group, $0) }),
                                       busy: group == nil && !active && !all.contains(where: \.found)
                                           && (all.isEmpty || all.contains { $0.reach == .looking }))
                                .contextMenu {
                                    if let group {
                                        Button { model.groupPrompt = GroupPrompt(renaming: group) } label: { Label("重命名", systemImage: "pencil") }
                                        Button(role: .destructive) { model.deleteGroup(group) } label: { Label("删除分组", systemImage: "trash") }
                                    } else {
                                        Button { model.groupPrompt = GroupPrompt() } label: { Label("新建分组", systemImage: "folder.badge.plus") }
                                    }
                                }
                                .modifier(PlaceInList(key: "g:" + (group ?? ""), frames: frames))
                        }
                    }
                }

                if model.signedOut {
                    Section {
                        if all.isEmpty && !unlisted {
                            Text("手机和电脑连同一个 Wi-Fi，电脑上开着 AnyRemote，就会出现在这里。")
                                .font(.footnote).foregroundStyle(Color.secondary)
                                .multilineTextAlignment(.center)
                                .frame(maxWidth: .infinity)
                                .padding(.horizontal, 4)
                                .listRowBackground(Color.clear)
                                .listRowSeparator(.hidden)
                        }
                        Button { signingIn = true } label: {
                            Text("登录，在外面也能连").font(.footnote).foregroundStyle(Color.accentColor)
                                .frame(maxWidth: .infinity)
                        }
                        .padding(.horizontal, 4)
                        .listRowBackground(Color.clear)
                        .listRowSeparator(.hidden)
                    }
                    .modifier(NotArranged(on: arranging))
                }

                SSHServersSection(adding: addingSSH).modifier(NotArranged(on: arranging))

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
            .environment(\.arrangingCards, arranging)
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
                        Group {
                            if c.id == current { CurrentConnectionRow(editing: $editing) }
                            else { ComputerRow(computer: c, showID: names.contains(c.name), editing: $editing) }
                        }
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
            .sensoryFeedback(.selection, trigger: drag?.id)
            // Moved into a new group: done with those ticked.
            .onChange(of: model.computerGroups) { picked = [] }
            // Plain: a grouped or sidebar list rounds each row its own (large) way over the cards.
            .listStyle(.plain)
            .refreshable { await refresh() }
            .sheet(item: $editing) { ComputerEditView(id: $0.id, name: $0.name) }
            .groupNamePrompt()
            .listRowSpacing(10)
            .scrollDisabled(CardSwipes.shared.dragging || drag != nil)
            .scrollContentBackground(.hidden)
            .background(Color(uiColor: .systemGroupedBackground))
            // Its bar takes the tabs' place, as in 文件 and 照片.
            .toolbar(arranging && embedded ? .hidden : .automatic, for: .tabBar)
            .safeAreaInset(edge: .bottom) {
                if arranging { ArrangeBar(picked: all.filter { picked.contains($0.id) }, current: current) { picked = [] } }
            }
            .navigationTitle(arranging ? (picked.isEmpty ? "选择电脑" : "已选 \(picked.count) 台") : embedded ? title : "电脑")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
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
                        let every = !all.isEmpty && all.allSatisfy { picked.contains($0.id) }
                        Button(every ? "全不选" : "全选") { picked = every ? [] : Set(all.map(\.id)) }
                    }
                    ToolbarItem(placement: .confirmationAction) {
                        Button("完成") { withAnimation { arranging = false; picked = [] } }.fontWeight(.semibold)
                    }
                } else {
                    ToolbarItemGroup(placement: .topBarTrailing) {
                        // Of the whole list, so here and not in a card's ⋯.
                        if !all.isEmpty || !model.computerGroups.isEmpty {
                            Button { withAnimation { CardSwipes.shared.open = nil; arranging = true } } label: { Image(systemName: "checklist") }
                                .accessibilityLabel("编辑")
                        }
                        Button { adding = .computer } label: { Image(systemName: "plus") }
                            .accessibilityLabel("添加电脑")
                    }
                }
            }
            .signInSheet($signingIn)
            .sheet(item: $failure) { f in FailureSheet(name: model.dialing.name, failure: f) { model.retryUnlisted() } }
            .sheet(item: $adding) { what in
                switch what {
                case .computer: NavigationStack { AddComputerView(ssh: { adding = .ssh }, close: { adding = nil }) }
                case .ssh: SSHHostEditor(host: SSHHost())
                }
            }
        }
    }
}

/// What + adds.
private enum Adding: String, Identifiable {
    case computer, ssh
    var id: Self { self }
}

/// The connected computer, marked, with its screen: tap to go into its whole desktop.
/// While connecting, just a spinner; 断开 is in its long-press menu.
private struct CurrentConnectionRow: View {
    @EnvironmentObject private var model: AppModel
    @State private var photos: [PhotosPickerItem] = []
    @State private var pickingPhotos = false
    @State private var confirmingPower: PowerAction?
    @State private var pickingFiles = false
    @Binding var editing: EditedComputer?

    private func shownName(_ s: ConnectionState) -> String {
        if let n = model.computerNames[s.host.hostID] { return n }
        return !s.host.hostname.isEmpty ? s.host.hostname : (model.dialing.name.isEmpty ? "电脑" : model.dialing.name)
    }

    var body: some View {
        let s = model.connection
        Group {
            // Green only once its desktop is up: until then it is still on its way.
            if s.isConnecting || model.enteringDesktop {
                HStack(spacing: 14) {
                    ScreenThumb(image: model.cardPicture(s.host.hostID.isEmpty ? model.dialing.id : s.host.hostID),
                                badge: .init(text: "连接中", color: .orange))
                    row(s)
                }
                .padding(.trailing, cardMenuWidth)
                .deviceCard()
            } else {
                Button { if !CardSwipe.justSwiped { open(s) } } label: { content(s) }
                    .buttonStyle(.plain)
                    .cardMenu(name: shownName(s)) { menu(s) }
            }
        }
        .onAppear {
            model.loadScreenStill(s.host.hostID)
            model.requestScreenStill()
            model.measureLatency()
        }
        .cardSwipe([CardAction("断开", "xmark", .red) { model.disconnect() }])
        // Long press: straight to what the computer is used for, without going through its desktop.
        .contextMenu { menu(s) }
        .powerConfirmation($confirmingPower, host: s.host.hostname, model: model)
        .photosPicker(isPresented: $pickingPhotos, selection: $photos, maxSelectionCount: 10, matching: .any(of: [.images, .videos]))
        .fileImporter(isPresented: $pickingFiles, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
            if case .success(let urls) = result { model.send(files: urls, pasteInto: nil) }
        }
        .onChange(of: photos) { _, items in
            guard !items.isEmpty else { return }
            photos = []
            Task {
                var urls: [URL] = []
                for item in items {
                    if let f = try? await item.loadTransferable(type: PickedFile.self) { urls.append(f.url) }
                }
                model.send(files: urls, pasteInto: nil)
            }
        }
    }

    /// What the card's ⋯ has, and holding it.
    @ViewBuilder
    private func menu(_ s: ConnectionState) -> some View {
        if s.phase == .connected {
            Button { open(s) } label: { Label("桌面", systemImage: "display") }
            Button { model.tab = .windows } label: { Label("窗口", systemImage: "macwindow.on.rectangle") }
            Button { model.tab = .terminals } label: { Label("终端", systemImage: "apple.terminal") }
            Menu {
                Button { pickingPhotos = true } label: { Label("照片或视频", systemImage: "photo.on.rectangle") }
                Button { pickingFiles = true } label: { Label("文件", systemImage: "doc") }
            } label: {
                Label("传文件", systemImage: "doc.on.doc")
            }
            ChatButton(model: model)
            Button { model.filesSheet = true } label: { Label("电脑文件", systemImage: "folder") }
            PowerMenu(host: s.host, confirming: $confirmingPower)
            Divider()
        }
        if !s.host.hostID.isEmpty {
            Button { editing = EditedComputer(id: s.host.hostID, name: shownName(s)) } label: { Label("编辑", systemImage: "pencil") }
            GroupMenu(ids: [s.host.hostID])
        }
        Button { model.refreshState() } label: { Label("刷新", systemImage: "arrow.clockwise") }
        Button(role: .destructive) { model.disconnect() } label: { Label("断开", systemImage: "xmark.circle") }
    }

    private func open(_ s: ConnectionState) {
            if s.phase == .connected, let c = model.computers.mine.first(where: { $0.id == s.host.hostID })
                ?? model.computers.nearbyOnly.first(where: { $0.id == s.host.hostID }) {
                model.switchTo(c)
            } else if s.phase == .connected, let snap = model.snapshot,
                      let d = model.preferredDisplay(snap.displays) {
                model.streaming = .desktop(d)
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
                    Text("请在电脑上点允许").font(.footnote).foregroundStyle(Color.secondary).lineLimit(1)
                    Text(s.approvalCode).font(.title3.monospacedDigit().weight(.semibold)).foregroundStyle(Color.primary)
                } else if s.isConnecting || model.enteringDesktop {
                    HStack(spacing: 6) {
                        ProgressView().controlSize(.mini)
                        Text(s.phase == .connected ? "正在打开…" : "正在连接…").font(.subheadline).foregroundStyle(Color.secondary).lineLimit(1)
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

private struct ComputerRow: View {
    @EnvironmentObject private var model: AppModel
    let computer: Computer
    var showID = false

    private var isCurrent: Bool {
        model.connection.phase != .idle && model.connection.phase != .failed && model.connection.host.hostID == computer.id
    }

    var body: some View {
        Button {
            // A swipe that ends on the card isn't a tap.
            if CardSwipe.justSwiped { return }
            // One that just failed says why first, with 重新连接 there.
            if let f = model.failure(computer) { failure = f } else { model.switchTo(computer) }
        } label: {
            HStack(spacing: 14) {
                ScreenThumb(image: model.cardPicture(computer.id),
                            badge: badge, dim: computer.reach == .offline,
                            server: computer.nearby.map { !$0.hasGUI } == true)
                row
            }
            .padding(.trailing, cardMenuWidth)
            .deviceCard()
        }
        .buttonStyle(.plain)
        .cardMenu(name: computer.name) { menu }
        .onAppear { model.loadScreenStill(computer.id) }
        // 左滑: 删除 (asked again first), and 唤醒 when it sleeps. 编辑 is in ⋯.
        .cardSwipe(
            (model.canWake(computer) ? [CardAction("唤醒", "power", .orange) { model.wake(computer) }] : [])
                + (computer.saved != nil ? [CardAction("删除", "trash", .red) { deleting = true }] : [])
        )
        .accessibilityHint(model.failure(computer) == nil ? "" : "查看连不上的原因")
        .contextMenu { menu }
        .confirmationDialog("删除「\(computer.name)」？", isPresented: $deleting, titleVisibility: .visible) {
            Button("删除", role: .destructive) { model.forget(computer) }
            Button("取消", role: .cancel) {}
        } message: {
            Text(computer.onAccount ? "手机不再记住它。它还在你的账号里，所以仍会显示在列表中。" : "手机不再记住它，下次要重新连接。")
        }
        .sheet(item: $failure) { f in FailureSheet(name: computer.name, failure: f) { model.switchTo(computer) } }
    }
    @State private var failure: ConnectFailure?
    @State private var deleting = false
    @Binding var editing: EditedComputer?

    /// What the card's ⋯ has, and holding it: getting to the computer first, then arranging it, then
    /// 删除. The Android app's is in the same order.
    @ViewBuilder
    private var menu: some View {
        let failed = model.failure(computer), wakes = model.canWake(computer)
        if failed != nil {
            Button { model.switchTo(computer) } label: { Label("重新连接", systemImage: "arrow.clockwise") }
        }
        if wakes {
            Button { model.wake(computer) } label: { Label("唤醒", systemImage: "power") }
        }
        if let failed {
            Button { failure = failed } label: { Label("连不上的原因", systemImage: "exclamationmark.circle") }
        }
        if failed != nil || wakes { Divider() }
        Button { editing = EditedComputer(id: computer.id, name: computer.name) } label: { Label("编辑", systemImage: "pencil") }
        GroupMenu(ids: [computer.id])
        if computer.saved != nil {
            Divider()
            Button(role: .destructive) { deleting = true } label: { Label("删除", systemImage: "trash") }
        }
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

    private var badge: ScreenThumb.Badge? {
        if let f = shownFailure { return .init(text: f.label, color: .orange) }
        switch computer.reach {
        case .lan: return .init(text: "局域网", color: .green)
        case .tailscale: return .init(text: "在线", color: .green)
        case .looking, .offline: return nil
        }
    }

    private var dotColor: Color {
        switch computer.reach {
        case .lan: return .green
        case .tailscale: return .teal
        case .looking, .offline: return Color(uiColor: .systemGray3)
        }
    }

    private var subtitle: String {
        var parts: [String] = []
        switch computer.reach {
        case .lan: parts.append("局域网")
        case .tailscale: parts.append("Tailscale")
        case .looking: parts.append("正在查找…")
        case .offline:
            if let s = computer.saved {
                parts.append("上次连接 " + s.lastConnected.formatted(.relative(presentation: .named)))
            } else {
                parts.append("离线")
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
    }

    var image: UIImage?
    var badge: Badge?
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
            .clipped()
            .saturation(dim ? 0 : 1)
            .opacity(dim ? 0.55 : 1)
            if let badge {
                HStack(spacing: 4) {
                    Circle().fill(badge.color).frame(width: 6, height: 6)
                    Text(badge.text).font(.system(size: 10, weight: .semibold)).foregroundStyle(.white)
                }
                .padding(.horizontal, 6).padding(.vertical, 2)
                .background(.black.opacity(0.55), in: Capsule())
                .padding(5)
            }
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

    func body(content: Content) -> some View {
        content.overlay(alignment: .trailing) {
            Menu { items } label: {
                Image(systemName: "ellipsis")
                    .font(.body.weight(.semibold))
                    .foregroundStyle(Color.secondary)
                    .frame(width: cardMenuWidth)
                    .frame(maxHeight: .infinity)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .menuOrder(.fixed) // the same way round when it opens upwards
            .opacity(arranging ? 0 : 1) // the handle is in its place
            .accessibilityLabel("\(name) 的更多操作")
        }
    }
}

/// The room ⋯ takes at a card's end.
private let cardMenuWidth: CGFloat = 52

extension View {
    func cardMenu(name: String, @ViewBuilder _ items: () -> some View) -> some View { modifier(CardMenu(name: name, items: items)) }
}

/// Why a computer couldn't be connected to, what to do about it, and 重新连接.
private struct FailureSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let name: String
    let failure: ConnectFailure
    let retry: () -> Void
    @State private var signingIn = false
    @State private var height: CGFloat = 320

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 6) {
                    Circle().fill(Color.orange).frame(width: 8, height: 8)
                    Text(failure.label).font(.subheadline.weight(.semibold)).foregroundStyle(.secondary)
                }
                if !name.isEmpty { Text(name).font(.title2.weight(.bold)).padding(.top, 4) }
                Text(failure.reason).padding(.top, 14)
                if !failure.tip.isEmpty {
                    Text(failure.tip).font(.subheadline).foregroundStyle(.secondary).padding(.top, 8)
                }
                Button { dismiss(); retry() } label: {
                    Text("重新连接").font(.headline).frame(maxWidth: .infinity, minHeight: 40)
                }
                .buttonStyle(.borderedProminent)
                .padding(.top, 24)
                if failure.offerTailscale, !model.tailnet.running {
                    Button {
                        dismiss()
                        Task { _ = await model.signIn(with: .tailscale) }
                    } label: {
                        Text("用 Tailscale 登录").font(.headline).frame(maxWidth: .infinity, minHeight: 40)
                    }
                    .buttonStyle(.bordered)
                    .padding(.top, 10)
                }
                if failure.offerSignIn, model.signedOut {
                    Button { signingIn = true } label: {
                        Text("登录").font(.headline).frame(maxWidth: .infinity, minHeight: 40)
                    }
                    .buttonStyle(.bordered)
                    .padding(.top, 10)
                }
            }
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, 24)
            .padding(.top, 32)
            .padding(.bottom, 16)
            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
        }
        .scrollBounceBehavior(.basedOnSize)
        .presentationDetents([.height(height)])
        .presentationDragIndicator(.visible)
        .signInSheet($signingIn)
    }
}

/// A section's title that folds it: the count, and a chevron that turns.
private struct FoldHeader: View {
    let title: String
    @Binding var open: Bool
    var busy = false

    var body: some View {
        Button {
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

    /// What the page changes of a computer's settings.
    struct Edit: Equatable {
        var mode = PortraitMode.reflow
        /// Its desktop's resolution while watched, "1440x900"; "" its own.
        var size = ""
        var quality = StreamQuality.auto
        var sound = true
        var privacy = true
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
                    TextField("名字", text: $name)
                } footer: {
                    Text("只改这台手机上显示的名字，留空就用电脑自己的名字。")
                }
                Section {
                    NavigationLink {
                        DisplayModeView(mode: $edit.mode, size: $edit.size, name: name.isEmpty ? shown : name)
                    } label: {
                        LabeledContent("显示方式", value: edit.mode.title)
                    }
                    Picker("画质", selection: $edit.quality) {
                        ForEach(StreamQuality.allCases) { Text($0.title).tag($0) }
                    }
                    Toggle("播放它的声音", isOn: $edit.sound)
                    Toggle(isOn: $edit.privacy) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text("隐私屏保")
                            Text("看整个桌面时，它自己的屏幕保持黑屏").font(.footnote).foregroundStyle(Color.secondary)
                        }
                    }
                } header: {
                    Text("看它的画面时")
                } footer: {
                    Text("在画面底部的「显示」里换了，也会记在这台电脑上。")
                }
                if let unlock {
                    Section("锁屏时") {
                        NavigationLink {
                            UnlockPasswordDetail(entry: unlock)
                        } label: {
                            LabeledContent("开机密码", value: unlock.saved ? "已保存" : "未保存")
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
    }

    private func loadUnlock() { unlock = model.unlockEntries().first { $0.id == id } }

    private func load() {
        guard before == nil else { return }
        let d = UserDefaults.standard, p = model.prefs(id)
        edit.mode = PortraitMode.desktop(p)
        edit.size = p.screen ?? ""
        edit.quality = StreamQuality(rawValue: p.quality ?? d.string(forKey: "streamQuality") ?? "") ?? .auto
        edit.sound = model.sound(of: id)
        edit.privacy = p.privacy ?? d.object(forKey: "desktopPrivacy") as? Bool ?? true
        before = edit
    }

    private func save() {
        if name != shown { model.rename(id: id, to: name) } // unchanged: keeps following the computer's own
        guard let before else { return }
        model.setPrefs(id, edit.applied(to: model.prefs(id), from: before))
    }
}

extension ComputerEditView.Edit {
    /// The computer's settings with what changed on the page, since it opened as `from`.
    func applied(to prefs: ComputerPrefs, from: Self) -> ComputerPrefs {
        var p = prefs
        if mode != from.mode { // picked for the computer: its desktop and its windows
            p.mode = mode.rawValue
            p.windowMode = mode.rawValue
        }
        if mode == .reflow { p.screen = nil } else if size != from.size { p.screen = size.isEmpty ? nil : size }
        if quality != from.quality { p.quality = quality.rawValue }
        if sound != from.sound { p.sound = sound }
        if privacy != from.privacy { p.privacy = privacy }
        return p
    }
}

/// 编辑 › 显示方式: how the computer fits the phone, each way with what it does; and, for the ways that
/// don't reshape it, its desktop's resolution.
private struct DisplayModeView: View {
    @Binding var mode: PortraitMode
    @Binding var size: String
    let name: String
    @State private var custom = false
    @State private var width = "1440"
    @State private var height = "900"

    /// What a side of a picked resolution can be: the Mac's virtual screen goes no further (platform.exactScreenMax).
    private static let sides = 640...1920
    private static let sizes = ["1280x720", "1280x800", "1440x900", "1600x1000", "1920x1080"]

    var body: some View {
        Form {
            Section {
                ForEach(PortraitMode.allCases) { m in
                    Button { mode = m } label: {
                        HStack(spacing: 14) {
                            Image(systemName: m.symbol).foregroundStyle(Color.accentColor).frame(width: 26)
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
            if mode != .reflow {
                Section {
                    Picker("桌面分辨率", selection: Binding(get: { custom ? "custom" : size }, set: pick)) {
                        Text("电脑原来的").tag("")
                        ForEach(Self.sizes, id: \.self) { Text($0.replacingOccurrences(of: "x", with: " × ")).tag($0) }
                        Text("自定义").tag("custom")
                    }
                    if custom {
                        HStack {
                            TextField("宽", text: $width).accessibilityLabel("宽")
                            Text("×").foregroundStyle(.secondary)
                            TextField("高", text: $height).accessibilityLabel("高")
                        }
                        .keyboardType(.numberPad)
                        .multilineTextAlignment(.center)
                        .onChange(of: width) { typed() }
                        .onChange(of: height) { typed() }
                        if typedSize == nil {
                            Text("宽和高都要在 \(String(Self.sides.lowerBound)) 到 \(String(Self.sides.upperBound)) 之间").font(.footnote).foregroundStyle(.red)
                        }
                    }
                } footer: {
                    Text("“电脑原来的”打开最快；其他的要等几秒，电脑屏幕会黑一下，退出后自动还原。目前只支持 Mac，电脑上的 AnyRemote 也要是新版。")
                }
            }
        }
        .navigationTitle("显示方式")
        .navigationBarTitleDisplayMode(.inline)
        .onAppear {
            guard !size.isEmpty, !Self.sizes.contains(size) else { return }
            let p = size.split(separator: "x")
            if p.count == 2 { (width, height, custom) = (String(p[0]), String(p[1]), true) }
        }
    }

    private func pick(_ s: String) {
        custom = s == "custom"
        if custom { typed() } else { size = s }
    }

    /// The resolution typed in, "1500x1000", nil when it can't be had. Even sides, as the computer makes them.
    private var typedSize: String? {
        guard let w = Int(width), let h = Int(height), Self.sides.contains(w), Self.sides.contains(h) else { return nil }
        return "\(w & ~1)x\(h & ~1)"
    }

    private func typed() { if custom, let s = typedSize { size = s } }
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
}

/// Which card is swiped open: one at a time, in every list.
@MainActor @Observable final class CardSwipes {
    static let shared = CardSwipes()
    fileprivate(set) var open: UUID?
    /// A card is being dragged sideways: its list holds still.
    fileprivate(set) var dragging = false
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
    static func sideways(_ t: CGSize) -> Bool { abs(t.width) > abs(t.height) * 1.5 }

    /// Where the card is: `rest` is where it was before the drag, `open` how far its buttons need.
    static func shift(rest: CGFloat, drag: CGFloat, open: CGFloat) -> CGFloat {
        min(0, max(-open - 30, rest + drag))
    }

    /// Let go: whether it stays open. A flick decides by its direction, a slow drag by where it is.
    static func staysOpen(shift: CGFloat, flick: CGFloat, open: CGFloat) -> Bool {
        if flick < -60 { return true }
        if flick > 60 { return false }
        return shift < -open / 2
    }

    private struct Drag: Equatable {
        var sideways: Bool?
        var start: CGFloat = 0 // the finger's way before the drag counted
        var x: CGFloat = 0

        mutating func move(_ t: CGSize) {
            if sideways == nil {
                sideways = CardSwipe.sideways(t)
                start = t.width
            }
            if sideways == true { x = t.width - start }
        }
    }

    let actions: [CardAction]
    @State private var id = UUID()
    /// Goes back to nothing by itself when the drag ends, also when the list takes it over: then
    /// onEnded never comes, and a card kept in @State stayed half open.
    @GestureState(resetTransaction: Transaction(animation: .snappy)) private var drag = Drag()
    /// The same drag for onEnded, where `drag` is already back to nothing; `from` tells drags apart.
    @State private var last = Drag()
    @State private var from: CGPoint?
    private var width: CGFloat { Self.width }
    private var gap: CGFloat { Self.gap }
    private var open: CGFloat { CGFloat(actions.count) * (width + gap) }
    private var isOpen: Bool { CardSwipes.shared.open == id }
    private var shift: CGFloat { Self.shift(rest: isOpen ? -open : 0, drag: drag.x, open: open) }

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
                        .buttonStyle(.plain)
                    }
                }
                .opacity(shift < 0 ? 1 : 0)
                .accessibilityHidden(!isOpen)
            }
            // The card became another (connected, let go): its buttons are others, so it closes.
            .onChange(of: actions.map(\.id)) { if isOpen { CardSwipes.shared.open = nil } }
            .onChange(of: drag.sideways) { _, now in
                if now != nil, !isOpen { withAnimation(.snappy) { CardSwipes.shared.open = nil } }
                CardSwipes.shared.dragging = now == true
            }
            .onDisappear {
                if isOpen { CardSwipes.shared.open = nil }
                if drag.sideways == true { CardSwipes.shared.dragging = false }
            }
            .simultaneousGesture(
                DragGesture(minimumDistance: 16)
                    .updating($drag) { v, d, _ in d.move(v.translation) }
                    .onChanged { v in
                        if from != v.startLocation {
                            from = v.startLocation
                            last = Drag()
                        }
                        last.move(v.translation)
                        if last.sideways == true { CardSwipe.lastSwipe = Date() }
                    }
                    .onEnded { v in
                        guard from == v.startLocation, last.sideways == true else { return }
                        CardSwipe.lastSwipe = Date()
                        let at = Self.shift(rest: isOpen ? -open : 0, drag: last.x, open: open)
                        let stay = Self.staysOpen(shift: at, flick: v.predictedEndTranslation.width - v.translation.width, open: open)
                        withAnimation(.snappy) {
                            if stay { CardSwipes.shared.open = id } else if isOpen { CardSwipes.shared.open = nil }
                        }
                    },
                including: actions.isEmpty ? .subviews : .all // nothing to show: the card stays put
            )
    }

    private func close() { withAnimation(.snappy) { CardSwipes.shared.open = nil } }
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
    let ids: [String]
    var moved: () -> Void = {}

    var body: some View {
        Menu {
            ForEach(model.computerGroups, id: \.self) { g in
                Button { model.move(ids, toGroup: g); moved() } label: {
                    if ids.allSatisfy({ model.groupOf[$0] == g }) { Label(g, systemImage: "checkmark") } else { Text(g) }
                }
            }
            if ids.contains(where: { model.groupOf[$0] != nil }) {
                Button { model.move(ids, toGroup: nil); moved() } label: { Text("不分组") }
            }
            Button { model.groupPrompt = GroupPrompt(computers: ids) } label: { Label("新建分组…", systemImage: "folder.badge.plus") }
        } label: {
            Label("移到分组", systemImage: "folder")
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
    @State private var name = ""

    func body(content: Content) -> some View {
        content
            .alert(model.groupPrompt?.renaming == nil ? "新建分组" : "重命名分组",
                   isPresented: Binding(get: { model.groupPrompt != nil }, set: { if !$0 { model.groupPrompt = nil } }),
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
    func groupNamePrompt() -> some View { modifier(GroupNamePrompt()) }
}

/// Under 编辑's list: what is done to the computers ticked, together.
private struct ArrangeBar: View {
    @EnvironmentObject private var model: AppModel
    let picked: [Computer]
    let current: String
    let clear: () -> Void
    @State private var deleting = false
    @State private var deletingGroup: String?

    var body: some View {
        let plan = DeletePlan(picked: picked, current: current)
        HStack(spacing: 12) {
            GroupMenu(ids: picked.map(\.id), moved: clear)
                .frame(maxWidth: .infinity, minHeight: 50)
                .background(Color(uiColor: .secondarySystemGroupedBackground), in: Capsule())
                .disabled(picked.isEmpty)
            Menu {
                ForEach(model.computerGroups, id: \.self) { g in
                    Button(g, role: .destructive) { deletingGroup = g }
                }
            } label: {
                Label("删除分组", systemImage: "folder.badge.minus")
                    .frame(maxWidth: .infinity, minHeight: 50).contentShape(Capsule())
            }
            .foregroundStyle(model.computerGroups.isEmpty ? Color.secondary : Color.red)
            .background(Color(uiColor: .secondarySystemGroupedBackground), in: Capsule())
            .disabled(model.computerGroups.isEmpty)
            .confirmationDialog("删除分组「\(deletingGroup ?? "")」？", isPresented: Binding(
                get: { deletingGroup != nil },
                set: { if !$0 { deletingGroup = nil } }
            ), titleVisibility: .visible) {
                Button("删除", role: .destructive) { if let g = deletingGroup { model.deleteGroup(g) } }
                Button("取消", role: .cancel) { deletingGroup = nil }
            } message: {
                Text("分组里的电脑不会被删除，会回到「我的设备」。")
            }
            Button(role: .destructive) { deleting = true } label: {
                Label("删除", systemImage: "trash").frame(maxWidth: .infinity, minHeight: 50).contentShape(Capsule())
            }
            .foregroundStyle(picked.isEmpty ? Color.secondary : Color.red)
            .background(Color(uiColor: .secondarySystemGroupedBackground), in: Capsule())
            .disabled(picked.isEmpty)
            .confirmationDialog(plan.title, isPresented: $deleting, titleVisibility: .visible) {
                if !plan.computers.isEmpty {
                    Button("删除", role: .destructive) { plan.computers.forEach(model.forget); clear() }
                }
                Button(plan.computers.isEmpty ? "好" : "取消", role: .cancel) {}
            } message: {
                Text(plan.note)
            }
        }
        .buttonStyle(.plain)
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
private let tickWidth: CGFloat = 40

/// A computer's card in 编辑: a circle to tick beside it, not over its picture (the whole card ticks it), and
/// a handle to drag it by where ⋯ was. The rest of the card stays where it is.
private struct ArrangeCard: ViewModifier {
    let on: Bool
    let name: String
    let picked: Bool
    var lifted = false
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
                if on {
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
    }
}
