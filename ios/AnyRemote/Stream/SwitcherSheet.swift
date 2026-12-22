import SwiftUI

/// 切换 in full, over a remote screen: the computer's screens and desktops, every open window
/// (minimized ones and those on another desktop too), and its installed apps to open. While the
/// whole desktop is watched, a pick comes to the front there; on a window, the picture goes to it.
struct SwitcherSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let current: StreamTarget
    @State private var query = ""

    private var q: String { query.trimmingCharacters(in: .whitespaces) }
    private func match(_ s: String...) -> Bool { q.isEmpty || s.contains { $0.localizedCaseInsensitiveContains(q) } }

    var body: some View {
        let snap = model.snapshot
        let displays = model.screens(snap?.displays ?? [])
        let rows: [(app: AppEntry, window: WindowInfo)] = (snap?.apps ?? []).flatMap { app in
            app.windows.filter { match(app.name, $0.title) }.map { (app, $0) }
        }
        let open = Set((snap?.apps ?? []).filter { !$0.windows.isEmpty }.map(\.id))
        let closed = model.installedApps.filter { !open.contains($0.id) && match($0.name) }
        NavigationStack {
            List {
                if q.isEmpty {
                    Section("桌面") {
                        ForEach(displays) { d in
                            // Its number changes on a Mac without a monitor: the only one is the one shown.
                            let on = current.isDesktop && (displays.count == 1 || current.window.windowID == d.displayID)
                            Button { if on { dismiss() } else { leave { model.streaming = .desktop(d) } } } label: {
                                row(selected: on) {
                                    Image(systemName: "display").font(.system(size: 20)).frame(width: 32, height: 32)
                                } title: { displays.count > 1 ? model.displayLabel(d, in: displays) : "整个桌面" } detail: { "" }
                            }
                        }
                        if current.isDesktop, snap?.host.spaces == true {
                            HStack(spacing: 8) {
                                space("chevron.left", "左边的桌面", -1)
                                space("rectangle.3.group", "所有窗口", 0)
                                space("chevron.right", "右边的桌面", 1)
                            }
                        }
                    }
                }
                if !rows.isEmpty {
                    Section("打开的窗口") {
                        ForEach(rows, id: \.window.windowID) { app, w in
                            let on = !current.isDesktop && current.window.windowID == w.windowID
                            Button { pick(app, w) } label: {
                                row(selected: on) { AppIconView(app: app, size: 32) } title: { app.name } detail: { detail(app, w) }
                            }
                        }
                    }
                }
                if !closed.isEmpty {
                    Section("打开应用") {
                        ForEach(closed) { a in
                            Button { launch(a) } label: {
                                row(selected: false) { AppIconView(app: AppEntry(id: a.id, name: a.name), size: 32) } title: { a.name } detail: { "" }
                            }
                            .onAppear { model.needIcon(a.id) }
                        }
                    }
                }
                if rows.isEmpty, closed.isEmpty, !q.isEmpty {
                    ContentUnavailableView.search(text: q).listRowBackground(Color.clear)
                }
            }
            .listStyle(.insetGrouped)
            .buttonStyle(.plain)
            .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "搜索应用或窗口")
            .navigationTitle("切换")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("完成") { dismiss() } } }
        }
        .presentationDetents([.fraction(0.8), .large])
        .onAppear {
            model.refreshState()
            model.requestInstalledApps()
        }
    }

    private func detail(_ app: AppEntry, _ w: WindowInfo) -> String {
        var parts: [String] = []
        if !w.title.isEmpty, w.title != app.name { parts.append(w.title) }
        if w.minimized { parts.append("已最小化") }
        if w.otherSpace { parts.append("在别的桌面") }
        return parts.joined(separator: " · ")
    }

    private func row(selected: Bool, @ViewBuilder icon: () -> some View, title: () -> String, detail: () -> String) -> some View {
        let d = detail()
        return HStack(spacing: 12) {
            icon()
            VStack(alignment: .leading, spacing: 2) {
                Text(title()).font(.body.weight(.medium)).lineLimit(1)
                if !d.isEmpty { Text(d).font(.footnote).foregroundStyle(.secondary).lineLimit(1) }
            }
            Spacer(minLength: 8)
            if selected { Image(systemName: "checkmark").foregroundStyle(Color.accentColor) }
        }
        .frame(minHeight: 40)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
    }

    private func space(_ symbol: String, _ name: String, _ way: Int) -> some View {
        Button { leave { model.switchSpace(way) } } label: {
            VStack(spacing: 4) {
                Image(systemName: symbol).font(.system(size: 17, weight: .semibold)).frame(height: 22)
                Text(name).font(.caption)
            }
            .frame(maxWidth: .infinity, minHeight: 52)
            .background(Color(uiColor: .tertiarySystemFill), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            .contentShape(Rectangle())
        }
        .accessibilityLabel(name)
    }

    /// Closes the panel, then changes the picture under it.
    private func leave(_ then: @escaping () -> Void) {
        dismiss()
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.4, execute: then)
    }

    private func pick(_ app: AppEntry, _ w: WindowInfo) {
        if current.isDesktop {
            model.focus(w)
            dismiss()
        } else if w.windowID == current.window.windowID {
            dismiss()
        } else {
            leave { model.show(app, w) }
        }
    }

    private func launch(_ a: InstalledApp) {
        if current.isDesktop {
            model.launchApp(AppEntry(id: a.id, name: a.name))
            model.refreshSoon()
            dismiss()
        } else {
            let h = model.connection.host
            leave { model.open(app: RemoteAppLink(hostID: h.hostID, hostName: h.hostname, appID: a.id, appName: a.name)) }
        }
    }
}
