import Combine
import SwiftUI

/// 网络状态: the picture's numbers, all of them on a page, and the short ones over the picture.
struct NetworkStatus {
    /// How much a number is felt: yellow, then red.
    enum Level: Int, Comparable {
        case fine, slow, bad
        static func < (a: Level, b: Level) -> Bool { a.rawValue < b.rawValue }

        init(_ v: Double?, slow: Double, bad: Double) {
            let v = v ?? 0
            self = v > bad ? .bad : v > slow ? .slow : .fine
        }

        func color(_ fine: Color) -> Color { self == .bad ? .red : self == .slow ? .yellow : fine }
    }

    struct Row: Equatable {
        let name: String
        let value: String
        var level = Level.fine
    }

    var stats: StreamStats?
    var still = false
    var rttMs: Int?
    var decodeMs: Double = 0
    var decodedFPS: Double = 0
    var hardwareDecoding: Bool?
    var clientVersion = MeView.version
    var clientSystem = "\(UIDevice.current.systemName) \(UIDevice.current.systemVersion)"

    private var frameMs: Int? { stats?.frameMs.map { Int(($0 + decodeMs).rounded()) } }
    private var mbps: Double { still ? 0 : (stats?.recvKBps ?? 0) * 8 / 1024 }
    private var fps: String {
        if still { return "静止" }
        let v = decodedFPS > 0 ? decodedFPS : (stats?.recvFPS ?? 0)
        return "\(Int(v.rounded())) fps"
    }

    private var network: Level { Level(rttMs.map(Double.init), slow: 100, bad: 200) }
    private var frames: Level { Level(frameMs.map(Double.init), slow: 150, bad: 300) }
    private var lossy: Level { Level(stats?.lossPct, slow: 2, bad: 5) }

    /// TCP sends lost packets again by itself and tells no one.
    private var loss: String? {
        if let l = stats?.lossPct { return String(format: "%.1f%%", l) }
        return stats?.via == "websocket" ? "TCP 不统计" : nil
    }

    private var channel: String? {
        guard let st = stats, let via = st.via, !via.isEmpty else { return nil }
        let ways = ["relay": "跨网中继", "direct": via == "webrtc" ? "P2P 直连" : "直连", "tailnet-direct": "Tailscale 直连", "tailnet-relay": "Tailscale 中继",
                    "tailnet": "Tailscale", "wireguard": "WireGuard"]
        let s = (via == "websocket" ? "TCP " : "UDP ") + (ways[st.route ?? ""] ?? "")
        return st.sealed == true || via == "webrtc" ? s : s + "（未加密）" // WebRTC encrypts by itself
    }

    private var coders: String? {
        guard let st = stats, let codec = st.codec, !codec.isEmpty else { return nil }
        let enc = ["hardware": "硬编", "software": "软编"][st.encoder ?? ""]
        let dec = codec == "jpeg" ? "软解" : hardwareDecoding.map { $0 ? "硬解" : "软解" }
        return [enc, dec].compactMap { $0 }.joined(separator: "/")
    }

    /// In groups: how quick it is, what it goes through, how it is made. What an older computer
    /// doesn't tell is left out.
    var groups: [[Row]] {
        func row(_ name: String, _ value: String?, _ level: Level = .fine) -> Row? {
            value.flatMap { $0.isEmpty ? nil : Row(name: name, value: $0, level: level) }
        }
        let codec = stats?.codec.map { ["hevc": "H265", "hevc444": "H265 4:4:4", "h264": "H264", "jpeg": "JPEG"][$0] ?? $0 }
        return [
            [row("网络延时", rttMs.map { "\($0) ms" }, network), row("帧延时", frameMs.map { "\($0) ms" }, frames),
             row("帧率", stats == nil ? nil : fps), row("带宽占用", stats == nil ? nil : String(format: "%.1f Mbps", mbps)),
             row("丢包率", loss, lossy)],
            [row("加密通道", channel), row("被控端 IP", stats?.hostIP), row("控制端 IP", stats?.clientIP),
             row("被控端版本", stats?.appVersion), row("被控端系统", stats?.system),
             row("客户端版本", clientVersion), row("客户端系统", clientSystem)],
            [row("编解码器", coders), row("编码器", stats?.encoderIs), row("编码模式", codec), row("采集方式", stats?.capture),
             row("分辨率", stats.flatMap { $0.width > 0 ? "\($0.width)×\($0.height)" : nil })],
        ].map { $0.compactMap { $0 } }.filter { !$0.isEmpty }
    }

    /// The few to keep in sight, one short line each.
    var short: [Row] {
        var out: [Row] = []
        if let channel { out.append(Row(name: "通道", value: channel)) }
        if stats != nil {
            out.append(Row(name: "帧率", value: fps))
            out.append(Row(name: "带宽", value: String(format: "%.1f Mbps", mbps)))
        }
        if let rttMs { out.append(Row(name: "网络延时", value: "网络 \(rttMs) ms", level: network)) }
        if let frameMs { out.append(Row(name: "帧延时", value: "画面 \(frameMs) ms", level: frames)) }
        if let l = stats?.lossPct { out.append(Row(name: "丢包率", value: String(format: "丢包 %.1f%%", l), level: lossy)) }
        return out
    }

    /// Those that are slow now: they come over the picture by themselves (SlowNotice).
    var slow: [Row] { short.filter { $0.level > .fine } }
    var worst: Level { slow.map(\.level).max() ?? .fine }

    static let pinnedKey = "networkStatusPinned"
}

/// When the slow numbers come over the picture by themselves: not for a moment's hitch, and not gone
/// again with the first good one. They are said for a moment, again when it gets worse, and are only a
/// dot in between: a corner of the picture is not to be covered for as long as the network is slow.
struct SlowNotice: Equatable {
    private(set) var shown = false
    /// The numbers, not only the dot.
    private(set) var told = false
    /// The worst it was since it is shown: the dot's color.
    private(set) var level = NetworkStatus.Level.fine
    private var since: Date?
    private var toldAt = Date.distantPast

    mutating func see(_ now: NetworkStatus.Level, at time: Date) {
        let slow = now > .fine
        if slow == shown {
            since = nil
        } else {
            let from = since ?? time
            since = from
            if time.timeIntervalSince(from) >= (slow ? 2 : 4) {
                shown = slow
                since = nil
                level = .fine
            }
        }
        if shown, now > level {
            level = now
            toldAt = time
        }
        told = shown && time.timeIntervalSince(toldAt) < 3
    }
}

extension NetworkStatus {
    @MainActor init(model: AppModel, session: StreamSession) {
        self.init(stats: model.streamStats, still: model.streamStill, rttMs: model.rttMs,
                  decodeMs: session.decodeMs, decodedFPS: session.decodedFPS, hardwareDecoding: session.hardwareDecoding)
    }
}

/// Keep the text legible on both light and dark desktops.
struct NetworkStatusCorner: View {
    let rows: [NetworkStatus.Row]

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            ForEach(rows, id: \.name) { r in
                Text(r.value).foregroundStyle(r.level.color(.white.opacity(0.92)))
            }
        }
        .font(.system(size: 10, weight: .medium).monospacedDigit())
        .lineLimit(1)
        .shadow(color: .black.opacity(0.85), radius: 1)
        .padding(.horizontal, 6)
        .padding(.vertical, 4)
        .background(.black.opacity(0.30), in: RoundedRectangle(cornerRadius: 7))
        .padding(6)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("network-status-corner")
    }
}

/// What is left of the slow numbers after a moment.
struct NetworkStatusDot: View {
    let level: NetworkStatus.Level

    var body: some View {
        Circle().fill(level.color(.white))
            .frame(width: 7, height: 7)
            .overlay { Circle().stroke(Color.black.opacity(0.35), lineWidth: 1) }
            .padding(6)
            .allowsHitTesting(false)
            .accessibilityLabel(level == .bad ? "网络很慢" : "网络偏慢")
    }
}

enum NetworkPanelEdge: String {
    case none, left, right, top, bottom

    var vertical: Bool { self == .left || self == .right }
    var handleSize: CGSize { vertical ? CGSize(width: 32, height: 48) : CGSize(width: 48, height: 32) }
    var alignment: Alignment {
        switch self {
        case .left: .leading
        case .right: .trailing
        case .top: .top
        case .bottom: .bottom
        case .none: .center
        }
    }
}

/// Save a fraction of the available travel so rotation and split view keep the panel on screen.
struct NetworkPanelPosition {
    let travel: CGSize
    init(pane: CGSize, panel: CGSize) {
        travel = CGSize(width: max(0, pane.width - panel.width), height: max(0, pane.height - panel.height))
    }

    // Require motion toward the edge so sliding along it doesn't tuck the panel away.
    func edge(end: CGSize, drag: CGSize) -> NetworkPanelEdge {
        let horizontal = travel.width > 0 && (drag.width < -5 && end.width <= 8 ||
            drag.width > 5 && travel.width - end.width <= 8)
        let vertical = travel.height > 0 && (drag.height < -5 && end.height <= 8 ||
            drag.height > 5 && travel.height - end.height <= 8)
        if horizontal && (!vertical || abs(drag.width) >= abs(drag.height)) {
            return drag.width < 0 ? .left : .right
        }
        if vertical { return drag.height < 0 ? .top : .bottom }
        return .none
    }

    func offset(x: Double, y: Double, drag: CGSize) -> CGSize {
        CGSize(width: min(travel.width, max(0, x * travel.width + drag.width)),
               height: min(travel.height, max(0, y * travel.height + drag.height)))
    }
}

/// The corner: all the short numbers when they are to stay, else the slow ones for a moment, then a dot
/// while it is slow.
struct NetworkStatusOverlay: View {
    @EnvironmentObject private var model: AppModel
    @ObservedObject var session: StreamSession
    let pinned: Bool
    @State private var notice = SlowNotice()
    @AppStorage("networkPanelX") private var x = 0.0
    @AppStorage("networkPanelY") private var y = 0.0
    @AppStorage("networkPanelEdge") private var edge = NetworkPanelEdge.none
    @State private var panel = CGSize.zero
    @GestureState private var drag = CGSize.zero
    @State private var details = false
    private let tick = Timer.publish(every: 1, on: .main, in: .common).autoconnect()

    var body: some View {
        let status = NetworkStatus(model: model, session: session)
        let rows = pinned ? status.short : notice.told ? status.slow : []
        GeometryReader { pane in
            let position = NetworkPanelPosition(pane: pane.size, panel: panel)
            if pinned, edge != .none {
                let handle = NetworkPanelPosition(pane: pane.size, panel: edge.handleSize)
                Button {
                    edge = .none
                } label: {
                    Capsule()
                        .fill(status.worst.color(.white))
                        .frame(width: edge.vertical ? 3 : 26, height: edge.vertical ? 26 : 3)
                        .padding(5)
                        .background(.black.opacity(0.6), in: RoundedRectangle(cornerRadius: 6))
                        .frame(width: edge.handleSize.width, height: edge.handleSize.height, alignment: edge.alignment)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(say("展开网络状态浮窗", "Show network stats"))
                .offset(handle.offset(x: x, y: y, drag: .zero))
            } else if !rows.isEmpty {
                NetworkStatusCorner(rows: rows)
                    .onGeometryChange(for: CGSize.self) { $0.size } action: { panel = $0 }
                    .opacity(drag == .zero ? 0.82 : 1)
                    .contentShape(Rectangle())
                    .gesture(DragGesture(minimumDistance: 5, coordinateSpace: .global)
                        .updating($drag) { value, delta, _ in delta = value.translation }
                        .onEnded { value in
                            let end = position.offset(x: x, y: y, drag: value.translation)
                            edge = pinned ? position.edge(end: end, drag: value.translation) : .none
                            if position.travel.width > 0 { x = end.width / position.travel.width }
                            if position.travel.height > 0 { y = end.height / position.travel.height }
                            switch edge {
                            case .left: x = 0
                            case .right: x = 1
                            case .top: y = 0
                            case .bottom: y = 1
                            case .none: break
                            }
                        })
                    .onTapGesture { details = true }
                    .accessibilityAddTraits(.isButton)
                    .accessibilityHint(say("轻点查看网络状态，拖动可移位置", "Tap for details or drag to move"))
                    .offset(position.offset(x: x, y: y, drag: drag))
                    .transition(.opacity)
            } else if notice.shown, !pinned {
                NetworkStatusDot(level: notice.level)
                    .offset(position.offset(x: x, y: y, drag: .zero))
                    .transition(.opacity)
            }
        }
        .sheet(isPresented: $details) { NetworkStatusSheet(session: session) }
        .animation(.easeOut(duration: 0.2), value: rows.isEmpty)
        .animation(.easeOut(duration: 0.2), value: notice.shown)
        .onReceive(tick) { notice.see(NetworkStatus(model: model, session: session).worst, at: $0) }
    }
}

/// All the numbers, and whether the short ones stay over the picture.
struct NetworkStatusSheet: View {
    @EnvironmentObject private var model: AppModel
    @ObservedObject var session: StreamSession
    @AppStorage(NetworkStatus.pinnedKey) private var pinned = false
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            List {
                Section {
                    Toggle(say("一直显示在画面上", "Always show on screen"), isOn: $pinned)
                } footer: {
                    Text(say("轻点浮窗查看详情。常显时，拖到边缘松手即可收起，轻点边缘的短条展开。关闭常显后，仅在网络变慢时短暂显示。", "Tap the panel for details. When always visible, drag it to an edge to hide it. Tap the strip to bring it back. Otherwise, stats appear briefly when the network slows down."))
                }
                ForEach(Array(NetworkStatus(model: model, session: session).groups.enumerated()), id: \.offset) { _, rows in
                    Section {
                        ForEach(rows, id: \.name) { r in
                            LabeledContent(r.name) {
                                Text(r.value).monospacedDigit().foregroundStyle(r.level.color(.primary)).textSelection(.enabled)
                            }
                        }
                    }
                }
            }
            .listSectionSpacing(.compact)
            .navigationTitle("网络状态")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("完成") { dismiss() } } }
        }
        .presentationDetents([.medium, .large])
    }
}
