import Combine
import SwiftUI

/// 网络状态: the picture's numbers, all of them on a page, and the short ones over the picture.
struct NetworkStatus {
    /// How much a number is felt: green when healthy (for graded metrics), then yellow, then red.
    enum Level: Int, Comparable {
        case fine, slow, bad
        static func < (a: Level, b: Level) -> Bool { a.rawValue < b.rawValue }

        init(_ v: Double?, slow: Double, bad: Double) {
            let v = v ?? 0
            self = v > bad ? .bad : v > slow ? .slow : .fine
        }

        static let uuGreenDark = Color(red: 0.235, green: 0.910, blue: 0.525)
        static let uuGreenLight = Color(red: 0.094, green: 0.627, blue: 0.345)
        static let uuYellow = Color(red: 1.0, green: 0.788, blue: 0.2)
        static let uuRed = Color(red: 1.0, green: 0.322, blue: 0.322)

        func color(_ fine: Color) -> Color { self == .bad ? Self.uuRed : self == .slow ? Self.uuYellow : fine }

        var handleColor: Color {
            switch self {
            case .bad: Self.uuRed.opacity(0.78)
            case .slow: Self.uuYellow.opacity(0.68)
            case .fine: .white.opacity(0.36)
            }
        }
    }

    struct Row: Equatable {
        let name: String
        let value: String
        var level = Level.fine
        var metric = false

        var cornerColor: Color { level.color(metric ? Level.uuGreenDark : .white.opacity(0.92)) }
        func sheetColor(dark: Bool) -> Color {
            level.color(metric ? (dark ? Level.uuGreenDark : Level.uuGreenLight) : .primary)
        }
    }

    var stats: StreamStats?
    var still = false
    var rttMs: Int?
    var decodeMs: Double = 0
    var decodedFPS: Double = 0
    var hardwareDecoding: Bool?
    var clientVersion = MeView.version
    var clientSystem = "\(UIDevice.current.systemName) \(UIDevice.current.systemVersion)"

    private var responseMs: Int? { stats?.responseMs.map { Int(($0 + decodeMs).rounded()) } }
    private var response: Level { Level(responseMs.map(Double.init), slow: 150, bad: 300) }
    private var frameMs: Int? { stats?.frameMs.map { Int(($0 + decodeMs).rounded()) } }
    private var mbps: Double { still ? 0 : (stats?.recvKBps ?? 0) * 8 / 1024 }
    private var fps: String {
        if still { return "静止" }
        let v = decodedFPS > 0 ? decodedFPS : (stats?.recvFPS ?? 0)
        return "\(Int(v.rounded())) fps"
    }

    private var networkMs: Int? { stats?.networkMs(control: rttMs) }
    private var network: Level { Level(networkMs.map(Double.init), slow: 150, bad: 300) }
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

    private var codec: String? {
        guard let raw = stats?.codec, !raw.isEmpty else { return nil }
        return ["hevc": "H265", "hevc444": "H265 4:4:4", "h264": "H264", "jpeg": "JPEG"][raw] ?? raw
    }

    /// In groups: how quick it is, what it goes through, how it is made. What an older computer
    /// doesn't tell is left out.
    var groups: [[Row]] {
        func row(_ name: String, _ value: String?, _ level: Level = .fine, metric: Bool = false) -> Row? {
            value.flatMap { $0.isEmpty ? nil : Row(name: name, value: $0, level: level, metric: metric) }
        }
        return [
            [row("操作延时（估算）", responseMs.map { "\($0) ms" }, response, metric: true),
             row("网络延时", networkMs.map { "\($0) ms" }, network, metric: true),
             row("WebSocket 延时", stats?.via == "websocket" ? nil : rttMs.map { "\($0) ms" }),
             row("帧延时", frameMs.map { "\($0) ms" }, frames, metric: true),
             row("帧率", stats == nil ? nil : fps), row("带宽占用", stats == nil ? nil : String(format: "%.1f Mbps", mbps)),
             row("丢包率", loss, lossy, metric: stats?.lossPct != nil)],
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
        if let codec { out.append(Row(name: "编码方式", value: codec)) }
        if stats != nil {
            out.append(Row(name: "帧率", value: fps))
            out.append(Row(name: "带宽", value: String(format: "%.1f Mbps", mbps)))
        }
        if let responseMs { out.append(Row(name: "操作延时（估算）", value: "操作约 \(responseMs) ms", level: response, metric: true)) }
        if let networkMs { out.append(Row(name: "网络延时", value: "网络 \(networkMs) ms", level: network, metric: true)) }
        if responseMs == nil, let frameMs { out.append(Row(name: "帧延时", value: "画面 \(frameMs) ms", level: frames, metric: true)) }
        if let l = stats?.lossPct { out.append(Row(name: "丢包率", value: String(format: "丢包 %.1f%%", l), level: lossy, metric: true)) }
        return out
    }

    /// Those that are slow now: they come over the picture by themselves (SlowNotice).
    var slow: [Row] { short.filter { $0.level > .fine } }
    var worst: Level { slow.map(\.level).max() ?? .fine }

    static let pinnedKey = "networkStatusPinned"
}

/// Show a brief warning for sustained slowness, then only if it gets worse.
struct SlowNotice: Equatable {
    private(set) var shown = false
    private(set) var told = false
    private var level = NetworkStatus.Level.fine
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
                Text(r.value).foregroundStyle(r.cornerColor)
            }
        }
        .font(.system(size: 10, weight: .medium).monospacedDigit())
        .lineLimit(1)
        .shadow(color: .black.opacity(0.85), radius: 1)
        .padding(.horizontal, 6)
        .padding(.vertical, 4)
        .background(.black.opacity(0.38), in: RoundedRectangle(cornerRadius: 7))
        .padding(6)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("network-status-corner")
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

    func inwardOffset(_ drag: CGSize, maxPull: CGFloat = 24) -> CGSize {
        switch self {
        case .left: CGSize(width: min(maxPull, max(0, drag.width)), height: 0)
        case .right: CGSize(width: max(-maxPull, min(0, drag.width)), height: 0)
        case .top: CGSize(width: 0, height: min(maxPull, max(0, drag.height)))
        case .bottom: CGSize(width: 0, height: max(-maxPull, min(0, drag.height)))
        case .none: .zero
        }
    }

    func swipedIn(_ drag: CGSize) -> Bool {
        let threshold: CGFloat = 18
        switch self {
        case .left: return drag.width >= threshold && abs(drag.width) >= abs(drag.height)
        case .right: return drag.width <= -threshold && abs(drag.width) >= abs(drag.height)
        case .top: return drag.height >= threshold && abs(drag.height) >= abs(drag.width)
        case .bottom: return drag.height <= -threshold && abs(drag.height) >= abs(drag.width)
        case .none: return false
        }
    }
}

func networkPanelOpacity(idle: Bool, dragging: Bool, docked: Bool, worst: NetworkStatus.Level) -> Double {
    if dragging { return 1.0 }
    if worst > .fine { return docked ? 1.0 : 0.85 }
    if idle { return docked ? 0.45 : 0.38 }
    return docked ? 1.0 : 0.82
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

/// Pinned statistics or a brief warning.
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
    @GestureState private var handleDrag = CGSize.zero
    @State private var details = false
    @State private var lastActive = Date()
    @State private var idle = false
    private let tick = Timer.publish(every: 1, on: .main, in: .common).autoconnect()

    private func touch() {
        lastActive = Date()
        idle = false
    }

    var body: some View {
        let status = NetworkStatus(model: model, session: session)
        let rows = pinned ? status.short : notice.told ? status.slow : []
        let docked = pinned && edge != .none
        let dragging = drag != .zero || handleDrag != .zero
        let panelOpacity = networkPanelOpacity(idle: idle, dragging: dragging, docked: docked, worst: status.worst)
        GeometryReader { pane in
            let position = NetworkPanelPosition(pane: pane.size, panel: panel)
            if docked {
                let handle = NetworkPanelPosition(pane: pane.size, panel: edge.handleSize)
                let pull = edge.inwardOffset(handleDrag)
                let base = handle.offset(x: x, y: y, drag: .zero)
                Capsule()
                    .fill(status.worst.handleColor)
                    .frame(width: edge.vertical ? 2.5 : 24, height: edge.vertical ? 24 : 2.5)
                    .padding(.horizontal, edge.vertical ? 3 : 5)
                    .padding(.vertical, edge.vertical ? 5 : 3)
                    .background(.black.opacity(0.16), in: RoundedRectangle(cornerRadius: 5))
                    .frame(width: edge.handleSize.width, height: edge.handleSize.height, alignment: edge.alignment)
                    .contentShape(Rectangle())
                    .opacity(panelOpacity)
                    .offset(x: base.width + pull.width, y: base.height + pull.height)
                    .gesture(DragGesture(minimumDistance: 4, coordinateSpace: .global)
                        .updating($handleDrag) { value, delta, _ in delta = value.translation }
                        .onChanged { value in
                            touch()
                            if edge.swipedIn(value.translation) {
                                edge = .none
                                touch()
                            }
                        }
                        .onEnded { value in
                            if edge.swipedIn(value.translation) { edge = .none }
                            touch()
                        })
                    .accessibilityLabel(say("从边缘向内滑出展开网络状态浮窗", "Swipe inward to show network stats"))
                    .accessibilityAction {
                        edge = .none
                        touch()
                    }
            } else if !rows.isEmpty {
                NetworkStatusCorner(rows: rows)
                    .quarterTurned(session.pictureTurned)
                    .onGeometryChange(for: CGSize.self) { $0.size } action: { panel = $0 }
                    .opacity(panelOpacity)
                    .contentShape(Rectangle())
                    .gesture(DragGesture(minimumDistance: 5, coordinateSpace: .global)
                        .updating($drag) { value, delta, _ in delta = value.translation }
                        .onChanged { _ in touch() }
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
                            touch()
                        })
                    .onTapGesture {
                        touch()
                        details = true
                    }
                    .accessibilityAddTraits(.isButton)
                    .accessibilityHint(say("轻点查看网络状态，拖动可移位置", "Tap for details or drag to move"))
                    .offset(position.offset(x: x, y: y, drag: drag))
                    .transition(.opacity)
            }
        }
        .sheet(isPresented: $details) { NetworkStatusSheet(session: session) }
        .animation(.easeOut(duration: 0.2), value: rows.isEmpty)
        .animation(.easeInOut(duration: 0.45), value: panelOpacity)
        .onChange(of: pinned) { _, _ in touch() }
        .onChange(of: edge) { _, _ in touch() }
        .onReceive(tick) { now in
            notice.see(NetworkStatus(model: model, session: session).worst, at: now)
            idle = !dragging && now.timeIntervalSince(lastActive) >= 4
        }
    }
}

/// All the numbers, and whether the short ones stay over the picture.
struct NetworkStatusSheet: View {
    @EnvironmentObject private var model: AppModel
    @ObservedObject var session: StreamSession
    @AppStorage(NetworkStatus.pinnedKey) private var pinned = false
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var colorScheme

    var body: some View {
        NavigationStack {
            List {
                Section {
                    Toggle(say("一直显示在画面上", "Always show on screen"), isOn: $pinned)
                } footer: {
                    Text(say("轻点浮窗查看详情。常显时，拖到边缘松手即可收起，从边缘向内滑出展开，静置几秒后自动弱化显示。关闭常显后，仅在网络变慢时短暂显示。", "Tap the panel for details. When always visible, drag it to an edge to hide it, swipe inward from the strip to pull it back out, and it dims automatically when idle. Otherwise, stats appear briefly when the network slows down."))
                }
                ForEach(Array(NetworkStatus(model: model, session: session).groups.enumerated()), id: \.offset) { _, rows in
                    Section {
                        ForEach(rows, id: \.name) { r in
                            LabeledContent(r.name) {
                                Text(r.value).monospacedDigit().foregroundStyle(r.sheetColor(dark: colorScheme == .dark)).textSelection(.enabled)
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
