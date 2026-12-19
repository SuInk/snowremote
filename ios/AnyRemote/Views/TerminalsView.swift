import Mobilecore
import SwiftTerm
import SwiftUI
import UIKit

/// The computer's terminal sessions: open one, start one, end one.
struct TerminalsView: View {
    @EnvironmentObject private var model: AppModel

    var body: some View {
        NavigationStack(path: $model.terminalPath) {
            Group {
                if let snap = model.snapshot, model.connection.phase == .connected {
                    sessions(snap)
                } else {
                    // No computer picked: the computers, one tap from their terminals.
                    ComputerList(embedded: true, title: "终端")
                }
            }
            .navigationTitle("终端")
            .navigationBarTitleDisplayMode(.inline)
            .navigationDestination(for: TermSession.self) { s in
                TerminalScreen(session: s)
            }
            .toolbar {
                if model.connection.phase == .connected {
                    ToolbarItem(placement: .principal) { ComputerCapsule(host: model.connection.host) }
                    ToolbarItem(placement: .topBarTrailing) { NewTerminalMenu() }
                }
            }
        }
    }

    @ViewBuilder
    private func sessions(_ snap: StateSnapshot) -> some View {
        if snap.sessions.isEmpty {
            ContentUnavailableView {
                Label("还没有终端", systemImage: "apple.terminal")
            } description: {
                Text("终端在电脑上一直运行，手机断开后再连上还能接着用。")
            } actions: {
                NewTerminalMenu(prominent: true)
            }
        } else {
            List {
                ForEach(snap.sessions) { s in
                    NavigationLink(value: s) {
                        HStack(spacing: 12) {
                            Image(systemName: "apple.terminal")
                                .font(.title3)
                                .foregroundStyle(s.running ? Color.accentColor : Color.secondary)
                                .frame(width: 32)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(s.title.isEmpty ? "终端" : s.title).foregroundStyle(Color.primary)
                                Text(s.running ? (s.clients > 1 ? "运行中 · \(s.clients) 台设备在用" : "运行中") : "已结束")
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
            .refreshable {
                model.refreshState()
                try? await Task.sleep(for: .milliseconds(400))
            }
        }
    }
}

/// Starts a shell, or an AI coding CLI the computer has.
private struct NewTerminalMenu: View {
    @EnvironmentObject private var model: AppModel
    var prominent = false

    var body: some View {
        Menu {
            Button { model.createTerminal(preset: "shell", title: "终端") } label: { Label("终端（Shell）", systemImage: "apple.terminal") }
            let clis = (model.snapshot?.apps ?? []).filter { $0.installedCLI && $0.category != "terminal" }
            if !clis.isEmpty {
                Section("AI 编程") {
                    ForEach(clis) { app in
                        Button { model.createTerminal(preset: app.id, title: app.name) } label: { Text(app.name) }
                    }
                }
            }
        } label: {
            if prominent {
                Label("新建终端", systemImage: "plus")
            } else {
                Image(systemName: "plus")
            }
        }
        .accessibilityLabel("新建终端")
    }
}

/// One terminal session, live, with the phone's keyboard and the keys it lacks above it.
struct TerminalScreen: View {
    @EnvironmentObject private var model: AppModel
    let session: TermSession

    /// The computer says the program in it ended.
    private var ended: Bool {
        !(model.snapshot?.sessions.first { $0.sessionID == session.sessionID }?.running ?? true)
    }

    var body: some View {
        TerminalHost(session: session, core: model.core)
            .background(Color.black)
            .ignoresSafeArea(.container, edges: .bottom)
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
