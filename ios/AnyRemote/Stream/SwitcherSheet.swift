import SwiftUI

/// 应用, over a remote screen, by icons: the apps with open windows (minimized ones and those on another
/// desktop too; with several, a menu asks which), and the installed apps to open. While the whole
/// desktop is watched, a pick comes to the front there; on a window, the picture goes to it. The
/// desktop itself is in 屏幕.
struct SwitcherSheet: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let current: StreamTarget
    @State private var query = ""

    private var q: String { query.trimmingCharacters(in: .whitespaces) }
    private func match(_ s: String...) -> Bool { q.isEmpty || s.contains { $0.localizedCaseInsensitiveContains(q) } }

    var body: some View {
        let snap = model.snapshot
        let running: [(app: AppEntry, windows: [WindowInfo])] = (snap?.apps ?? []).compactMap { app in
            let found = app.windows.filter { match(app.name, $0.title) }
            return found.isEmpty ? nil : (app, found)
        }
        let open = Set((snap?.apps ?? []).filter { !$0.windows.isEmpty }.map(\.id))
        let closed = model.installedApps.filter { !open.contains($0.id) && match($0.name) }
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 8) {
                    LazyVGrid(columns: columns, spacing: 8) {
                        ForEach(running, id: \.app.id) { app, windows in openApp(app, windows) }
                    }
                    if !closed.isEmpty {
                        Text("打开应用").font(.subheadline.weight(.semibold)).foregroundStyle(.secondary)
                            .padding(.top, 12)
                            .accessibilityAddTraits(.isHeader)
                        LazyVGrid(columns: columns, spacing: 8) {
                            ForEach(closed) { a in
                                Button { launch(a) } label: {
                                    tile(a.name, on: false) { AppIconView(app: AppEntry(id: a.id, name: a.name), size: 52) }
                                }
                                .buttonStyle(.bouncy)
                                .onAppear { model.needIcon(a.id) }
                            }
                        }
                    }
                    if running.isEmpty, closed.isEmpty, !q.isEmpty { ContentUnavailableView.search(text: q) }
                }
                .padding(.horizontal, 16)
                .padding(.bottom, 24)
            }
            .buttonStyle(.plain)
            .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "搜索应用或窗口")
            .navigationTitle("应用")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("完成") { dismiss() } } }
        }
        .presentationDetents([.fraction(0.8), .large])
        .onAppear {
            model.refreshState()
            model.requestInstalledApps()
        }
    }

    private let columns = Array(repeating: GridItem(.flexible(), spacing: 8), count: 4)

    /// An app with open windows. With several, which one is asked.
    @ViewBuilder
    private func openApp(_ app: AppEntry, _ windows: [WindowInfo]) -> some View {
        let on = !current.isDesktop && app.id == current.app.id
        // Found by its window's title: that is what to show.
        let name = windows.count == 1 && !match(app.name) ? windows[0].title : app.name
        if windows.count == 1 {
            Button { pick(app, windows[0]) } label: { tile(name, on: on) { AppIconView(app: app, size: 52) } }
                .buttonStyle(.bouncy)
                .onAppear { model.needIcon(app.id) }
                .accessibilityAddTraits(on ? .isSelected : [])
        } else {
            Menu {
                ForEach(windows, id: \.windowID) { w in
                    Button { pick(app, w) } label: {
                        if !current.isDesktop, w.windowID == current.window.windowID {
                            Label(label(app, w), systemImage: "checkmark")
                        } else {
                            Text(label(app, w))
                        }
                    }
                }
            } label: {
                tile(name, on: on, count: windows.count) { AppIconView(app: app, size: 52) }
            }
            .onAppear { model.needIcon(app.id) }
            .accessibilityLabel("\(app.name)，\(windows.count) 个窗口")
            .accessibilityAddTraits(on ? .isSelected : [])
        }
    }

    private func label(_ app: AppEntry, _ w: WindowInfo) -> String {
        var parts = [w.title.isEmpty ? app.name : w.title]
        if w.minimized { parts.append("已最小化") }
        if w.otherSpace { parts.append("在别的桌面") }
        return parts.joined(separator: " · ")
    }

    private func tile(_ name: String, on: Bool, count: Int = 1, @ViewBuilder icon: () -> some View) -> some View {
        VStack(spacing: 6) {
            icon().overlay(alignment: .topTrailing) {
                if count > 1 {
                    Text("\(count)")
                        .font(.caption2.weight(.semibold).monospacedDigit())
                        .foregroundStyle(.white)
                        .padding(.horizontal, 5)
                        .frame(minWidth: 18, minHeight: 18)
                        .background(Color(white: 0.35), in: Capsule())
                        .offset(x: 6, y: -6)
                }
            }
            Text(name).font(.caption).foregroundStyle(Color.primary).lineLimit(1)
        }
        .padding(.horizontal, 4)
        .frame(maxWidth: .infinity)
        .frame(height: 92)
        .background(on ? Color.accentColor.opacity(0.28) : .clear, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .contentShape(Rectangle())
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
