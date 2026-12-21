import Mobilecore
import SwiftTerm
import SwiftUI
import UIKit

/// 终端, like 窗口: what waits for you on top, then each computer with its terminals and 新建终端
/// (the connected one live, the others one tap from connecting), then the SSH servers.
struct TerminalsView: View {
    @EnvironmentObject private var model: AppModel
    @State private var query = ""
    @State private var newOn = false
    @State private var addingSSH = false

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
        let others = model.computers.mine.filter { $0.id != here && match($0.name) }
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
                    if c.reach != .offline {
                        Button { model.switchTo(c) } label: { Label("连上它，新建或接着用终端", systemImage: "bolt.horizontal") }
                    } else {
                        Button { model.wake(c) } label: { Label("唤醒电脑", systemImage: "power") }
                    }
                } header: {
                    ComputerHeader(name: displayName(c), state: c.reach == .offline ? "离线" : "在线", on: c.reach != .offline)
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

/// One of the connected computer's terminals: what runs in it, and what an AI in it is doing.
private struct SessionRow: View {
    @EnvironmentObject private var model: AppModel
    let session: TermSession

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
                    Text(s.clients > 1 ? "运行中 · \(s.clients) 台设备在用" : "运行中")
                        .font(.subheadline).foregroundStyle(Color.secondary)
                }
                Spacer(minLength: 0)
                if let st = model.status(of: s) {
                    AIStatusBadge(status: st)
                }
            }
        }
        .swipeActions {
            Button("结束", role: .destructive) { model.killTerminal(s) }
        }
        .contextMenu {
            Button(role: .destructive) { model.killTerminal(s) } label: { Label("结束这个终端", systemImage: "xmark.circle") }
        }
    }
}

/// 新建终端: a shell, or one of the AI coding tools the computer has, in a half sheet.
private struct NewTerminalSheet: View {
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

/// One terminal session, live, with the phone's keyboard and the keys it lacks above it.
struct TerminalScreen: View {
    @EnvironmentObject private var model: AppModel
    let session: TermSession
    @StateObject private var voice = VoiceInput()
    @Environment(\.scenePhase) private var scenePhase

    /// The session as the computer last told it (session is as it was when opened).
    private var live: TermSession? { model.snapshot?.sessions.first { $0.sessionID == session.sessionID } }

    /// The computer says the program in it ended.
    private var ended: Bool {
        !(live?.running ?? true)
    }

    var body: some View {
        TerminalHost(session: session, core: model.core)
            .background(Color.black)
            .ignoresSafeArea(.container, edges: live?.voice == nil ? .bottom : [])
            .safeAreaInset(edge: .bottom, spacing: 0) {
                if let live, live.voice != nil, !ended { VoiceBar(voice: voice, target: .agent(live)) }
            }
            .onDisappear { voice.cancelRecording() }
            .onChange(of: scenePhase) { _, p in if p == .background { voice.cancelRecording() } }
            .navigationTitle(session.title.isEmpty ? "终端" : session.title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbarBackground(.visible, for: .navigationBar)
            .toolbarColorScheme(.dark, for: .navigationBar)
            .toolbar(.hidden, for: .tabBar)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    // A photo or file onto the computer, its path typed here (for an agent to read).
                    AttachMenu(symbol: "paperclip") { urls in
                        model.send(files: urls, pasteInto: nil) { paths in
                            let text = paths.map { "'" + $0.replacingOccurrences(of: "'", with: "'\\''") + "'" }.joined(separator: " ")
                            if !text.isEmpty { model.core?.terminalWrite(Data((text + " ").utf8)) }
                        }
                    }
                }
            }
            .overlay(alignment: .top) {
                if let up = model.upload { UploadCapsule(upload: up).padding(.top, 8) }
            }
            .overlay(alignment: .bottom) {
                if ended {
                    Label("这个终端已经结束", systemImage: "info.circle")
                        .padding(.horizontal, 16).padding(.vertical, 10)
                        .background(.ultraThinMaterial, in: Capsule())
                        .padding(.bottom, 40)
                }
            }
    }
}

extension TerminalView {
    /// The app's terminal: SwiftTerm with its key bar, white on black, Option as Meta. Shared by the
    /// computer's terminals and SSH servers.
    static func anyRemote(delegate: TerminalViewDelegate) -> TerminalView {
        let font = UIFont.monospacedSystemFont(ofSize: 13, weight: .regular)
        let tv = TerminalView(frame: .zero, font: font)
        tv.nativeBackgroundColor = .black
        tv.nativeForegroundColor = UIColor(white: 0.92, alpha: 1)
        tv.optionAsMetaKey = true
        tv.terminalDelegate = delegate
        return tv
    }
}

private struct TerminalHost: UIViewRepresentable {
    let session: TermSession
    let core: MobilecoreCore?

    func makeCoordinator() -> Coordinator { Coordinator(core: core) }

    func makeUIView(context: Context) -> TerminalView {
        let tv = TerminalView.anyRemote(delegate: context.coordinator)
        context.coordinator.view = tv
        let t = tv.getTerminal()
        context.coordinator.open(session.sessionID, cols: max(t.cols, 20), rows: max(t.rows, 5))
        DispatchQueue.main.async { _ = tv.becomeFirstResponder() }
        return tv
    }

    func updateUIView(_ tv: TerminalView, context: Context) {}

    static func dismantleUIView(_ tv: TerminalView, coordinator: Coordinator) {
        coordinator.close()
    }

    final class Coordinator: NSObject, TerminalViewDelegate, MobilecoreTermSinkProtocol {
        weak var view: TerminalView?
        let core: MobilecoreCore?
        private var open = false

        init(core: MobilecoreCore?) {
            self.core = core
        }

        func open(_ id: String, cols: Int, rows: Int) {
            guard let core else { return }
            do {
                try core.openTerminal(id, cols: cols, rows: rows, sink: self)
                open = true
            } catch {
                view?.feed(text: "\r\n无法打开终端：\(error.localizedDescription)\r\n")
            }
        }

        func close() {
            if open { core?.closeTerminal() }
            open = false
        }

        // MARK: Go → screen

        func onOutput(_ data: Data?) {
            guard let data, !data.isEmpty else { return }
            let bytes = [UInt8](data)
            DispatchQueue.main.async { [weak self] in self?.view?.feed(byteArray: bytes[...]) }
        }

        func onClosed() {}

        // MARK: screen → Go

        func send(source: TerminalView, data: ArraySlice<UInt8>) {
            core?.terminalWrite(Data(data))
        }

        func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) {
            core?.terminalResize(newCols, rows: newRows)
        }

        func setTerminalTitle(source: TerminalView, title: String) {}
        func hostCurrentDirectoryUpdate(source: TerminalView, directory: String?) {}
        func scrolled(source: TerminalView, position: Double) {}

        func requestOpenLink(source: TerminalView, link: String, params: [String: String]) {
            // Terminal output is untrusted: only plain web links open, in Safari.
            if let url = URL(string: link), let scheme = url.scheme?.lowercased(), scheme == "https" || scheme == "http" {
                UIApplication.shared.open(url)
            }
        }

        func bell(source: TerminalView) {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
        }

        func clipboardCopy(source: TerminalView, content: Data) {
            if let text = String(data: content, encoding: .utf8) { UIPasteboard.general.string = text }
        }

        func iTermContent(source: TerminalView, content: ArraySlice<UInt8>) {}
        func rangeChanged(source: TerminalView, startY: Int, endY: Int) {}
    }
}
