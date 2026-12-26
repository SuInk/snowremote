import Combine
import SafariServices
import SwiftUI
import UIKit

/// A port on the computer forwarded to this phone, as the core lists it.
struct PortForward: Decodable, Identifiable, Equatable {
    var hostID: String
    var hostName: String
    var remotePort: Int
    var localPort: Int
    var connections: Int
    var lastError: String

    var id: Int { localPort }
    var url: URL { URL(string: "http://127.0.0.1:\(localPort)")! }

    enum CodingKeys: String, CodingKey {
        case hostID = "host_id", hostName = "host_name"
        case remotePort = "remote_port", localPort = "local_port"
        case connections, lastError = "last_error"
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hostID = try c.decodeIfPresent(String.self, forKey: .hostID) ?? ""
        hostName = try c.decodeIfPresent(String.self, forKey: .hostName) ?? ""
        remotePort = try c.decodeIfPresent(Int.self, forKey: .remotePort) ?? 0
        localPort = try c.decodeIfPresent(Int.self, forKey: .localPort) ?? 0
        connections = try c.decodeIfPresent(Int.self, forKey: .connections) ?? 0
        lastError = try c.decodeIfPresent(String.self, forKey: .lastError) ?? ""
    }
}

private struct ForwardResult: Decodable {
    var localPort: Int?
    var error: String?
    enum CodingKeys: String, CodingKey { case localPort = "local_port", error }
}

/// Opens what a computer serves to itself (a dev server on localhost:3000, say) on this phone,
/// through the encrypted connection, like tailcat's `forward`.
struct PortForwardView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @State private var portText = ""
    @State private var forwards: [PortForward] = []
    @State private var error: String?
    @State private var browsing: PortForward?
    @FocusState private var portFocused: Bool

    private let common = [3000, 5173, 8000, 8080]
    private let tick = Timer.publish(every: 1, on: .main, in: .common).autoconnect()

    private var hostID: String { model.connection.host.hostID }
    private var mine: [PortForward] { forwards.filter { $0.hostID == hostID } }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    HStack {
                        TextField("电脑上的端口，如 3000", text: $portText)
                            .keyboardType(.numberPad)
                            .focused($portFocused)
                            .onSubmit(add)
                        Button("打开", action: add)
                            .buttonStyle(.borderless)
                            .font(.subheadline.weight(.semibold))
                            .disabled(Int(portText) == nil)
                    }
                    if let error {
                        Text(error).font(.footnote).foregroundStyle(.red)
                    }
                } header: {
                    Text("打开电脑上的网页")
                } footer: {
                    Text("比如电脑上正在开发的网站。会在 AnyRemote 里打开，走同一条加密连接。")
                }

                Section {
                    HStack(spacing: 8) {
                        ForEach(common, id: \.self) { p in
                            Button { portText = String(p); add() } label: {
                                Text(String(p))
                                    .font(.subheadline.monospacedDigit())
                                    .frame(maxWidth: .infinity, minHeight: 36)
                                    .background(Color(uiColor: .secondarySystemGroupedBackground), in: Capsule())
                            }
                            .buttonStyle(.bouncy)
                            .accessibilityLabel("打开端口 \(String(p))")
                        }
                    }
                    .listRowInsets(EdgeInsets())
                    .listRowBackground(Color.clear)
                }

                if !mine.isEmpty {
                    Section {
                        ForEach(mine) { f in
                            row(f)
                        }
                    } header: {
                        Text("正在转发")
                    } footer: {
                        Text("切到别的 App 时会停止。")
                    }
                }
            }
            .navigationTitle("端口转发")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ComputerPageBar(title: "端口转发", computer: model.connection.host.hostname) { dismiss() }
            }
            .onAppear(perform: reload)
            .onReceive(tick) { _ in reload() }
            .sheet(item: $browsing) { f in
                SafariView(url: f.url).ignoresSafeArea()
            }
        }
    }

    private func row(_ f: PortForward) -> some View {
        HStack(spacing: 12) {
            Button { browsing = f } label: {
                HStack(spacing: 12) {
                    Image(systemName: "globe")
                        .font(.title2)
                        .foregroundStyle(f.connections > 0 ? Color.green : Color.accentColor)
                        .frame(width: 32)
                    VStack(alignment: .leading, spacing: 2) {
                        Text("端口 \(String(f.remotePort))").foregroundStyle(Color.primary)
                        Group {
                            if !f.lastError.isEmpty && f.connections == 0 {
                                Text(f.lastError).foregroundStyle(.red)
                            } else {
                                Text(f.connections > 0 ? "\(f.connections) 个连接" : "点一下打开")
                            }
                        }
                        .font(.subheadline)
                        .foregroundStyle(Color.secondary)
                        .lineLimit(1)
                    }
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            Button("停止", role: .destructive) { stop(f) }
                .buttonStyle(.borderless)
                .accessibilityLabel("停止转发端口 \(String(f.remotePort))")
        }
        .contextMenu {
            Button { browsing = f } label: { Label("在 App 内打开", systemImage: "safari") }
            Button { UIPasteboard.general.string = f.url.absoluteString } label: { Label("拷贝地址", systemImage: "doc.on.doc") }
            Button(role: .destructive) { stop(f) } label: { Label("停止转发", systemImage: "xmark.circle") }
        }
    }

    private func add() {
        guard let port = Int(portText), let core = model.core else { return }
        let json = core.forwardPort(port)
        guard let r = try? JSONDecoder().decode(ForwardResult.self, from: Data(json.utf8)) else { return }
        if let e = r.error, !e.isEmpty {
            error = e
            return
        }
        error = nil
        portText = ""
        portFocused = false
        reload()
        if let local = r.localPort, let f = forwards.first(where: { $0.localPort == local }) {
            browsing = f
        }
    }

    private func stop(_ f: PortForward) {
        model.core?.stopForward(f.localPort)
        reload()
    }

    private func reload() {
        guard let json = model.core?.forwardsJSON(),
              let list = try? JSONDecoder().decode([PortForward].self, from: Data(json.utf8)) else { return }
        if list != forwards { forwards = list }
    }
}

/// Safari inside the app: the forwarded port lives in this app, so the page has to open here,
/// not in Safari (which would send the app to the background and its listener to sleep).
private struct SafariView: UIViewControllerRepresentable {
    let url: URL

    func makeUIViewController(context: Context) -> SFSafariViewController {
        let vc = SFSafariViewController(url: url)
        vc.dismissButtonStyle = .close
        return vc
    }

    func updateUIViewController(_ vc: SFSafariViewController, context: Context) {}
}
