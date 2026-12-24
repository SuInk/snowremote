import SwiftUI

/// 终端, like 窗口: what waits for you on top, then each computer with its terminals and 新建终端
/// (the connected one live, the others one tap from connecting), then the SSH servers.
struct TerminalsView: View {
    @EnvironmentObject private var model: AppModel
    @State private var query = ""
    @State private var newOn = false
    @State private var addingSSH = false
    @AppStorage(SavedTerminals.key) private var savedRaw = ""

    var body: some View {
        NavigationStack(path: $model.terminalPath) {
            list
                .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "搜索终端或服务器")
                .navigationTitle("终端")
                .navigationBarTitleDisplayMode(.inline)
                .navigationDestination(for: TermSession.self) { s in
                    TerminalScreen(session: s)
                }
                .sheet(isPresented: $newOn) { NewTerminalSheet() }
                .sheet(isPresented: $addingSSH) { SSHHostEditor(host: SSHHost()) }
        }
    }

    private var connected: StateSnapshot? {
        model.connection.phase == .connected ? model.snapshot : nil
    }

    private func match(_ s: String) -> Bool {
        let q = query.trimmingCharacters(in: .whitespaces)
        return q.isEmpty || s.localizedCaseInsensitiveContains(q)
    }

    private var list: some View {
        let snap = connected
        let sessions = (snap?.sessions ?? []).filter { $0.running && match($0.title.isEmpty ? "终端" : $0.title) }
        let urgent = sessions.filter { model.status(of: $0)?.needsYou == true }
        let calm = sessions.filter { model.status(of: $0)?.needsYou != true }
        let here = snap?.host.hostID ?? ""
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
            if let snap {
                Section {
                    ForEach(calm) { SessionRow(session: $0) }
                    Button { newOn = true } label: { Label("新建终端", systemImage: "plus.circle") }
                } header: {
                    ComputerHeader(name: model.computerNames[here] ?? (snap.host.hostname.isEmpty ? "这台电脑" : snap.host.hostname),
                                   state: "已连接", on: true)
                } footer: {
                    if sessions.isEmpty {
                        Text("终端在电脑上一直运行，手机断开后再连上还能接着用。")
                    }
                }
            }
            ForEach(actionable) { c in
                Section {
                    ForEach((last[c.id] ?? []).filter { match($0.name) || match(c.name) }) { SavedTerminalRow(terminal: $0, computer: c) }
                    if c.reach != .offline {
                        Button { model.switchTo(c) } label: { Label("连接", systemImage: "bolt.horizontal") }
                    } else {
                        Button { model.wake(c) } label: { Label("唤醒电脑", systemImage: "power") }
                    }
                } header: {
                    ComputerHeader(name: displayName(c), state: c.reach.text, on: c.found)
                }
            }
            SSHServersSection(adding: $addingSSH)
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
            Section {
                Button { addingSSH = true } label: { Label("添加 SSH 服务器", systemImage: "server.rack") }
            } footer: {
                Text("没装 AnyRemote 的服务器，用 SSH 打开它的终端。")
            }
        }
        .listStyle(.insetGrouped)
        .refreshable {
            model.refreshState()
            try? await Task.sleep(for: .milliseconds(400))
        }
    }
}

/// A terminal from the last time its computer was connected: a tap connects and goes back into it.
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
                    Text(!opening ? "上次开着" : model.waking[computer.id] != nil ? "正在唤醒电脑…" : "正在打开…")
                        .font(.subheadline).foregroundStyle(Color.secondary)
                }
                Spacer(minLength: 0)
                if opening { ProgressView() }
            }
        }
        .disabled(opening)
    }
}

/// One of the connected computer's terminals: what runs in it, and what an AI in it is doing.
private struct SessionRow: View {
    @EnvironmentObject private var model: AppModel
    let session: TermSession
    @State private var ending = false

    var body: some View {
        let s = session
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
            Button(role: .destructive) { ending = true } label: { Label("结束这个终端", systemImage: "xmark.circle") }
        }
        .endTerminalConfirmation($ending, name: s.title.isEmpty ? "终端" : s.title) { model.killTerminal(s) }
    }
}

extension View {
    /// Asked before a terminal is ended, from the list and from its own screen: what runs in it stops too.
    func endTerminalConfirmation(_ asking: Binding<Bool>, name: String, end: @escaping () -> Void) -> some View {
        confirmationDialog("结束「\(name)」？", isPresented: asking, titleVisibility: .visible) {
            Button("结束", role: .destructive, action: end)
            Button("取消", role: .cancel) {}
        } message: {
            Text("里面正在运行的程序会一起停掉。")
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
