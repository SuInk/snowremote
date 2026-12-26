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
    var hardwareDecoding: Bool?
    var clientVersion = MeView.version
    var clientSystem = "\(UIDevice.current.systemName) \(UIDevice.current.systemVersion)"

    private var frameMs: Int? { stats?.frameMs.map { Int(($0 + decodeMs).rounded()) } }
    private var mbps: Double { still ? 0 : (stats?.recvKBps ?? 0) * 8 / 1024 }
    private var fps: String { still ? "静止" : "\(Int((stats?.recvFPS ?? 0).rounded())) fps" }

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
        let ways = ["direct": "直连", "tailnet-direct": "Tailscale 直连", "tailnet-relay": "Tailscale 中继",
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
                  decodeMs: session.decodeMs, hardwareDecoding: session.hardwareDecoding)
    }
}

/// The short numbers in the picture's top left corner; touches go through to the picture.
struct NetworkStatusCorner: View {
    let rows: [NetworkStatus.Row]

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            ForEach(rows, id: \.name) { r in
                Text(r.value).foregroundStyle(r.level.color(.white.opacity(0.92)))
            }
        }
        .font(.system(size: 11, weight: .medium).monospacedDigit())
        .lineLimit(1)
        .padding(.horizontal, 7)
        .padding(.vertical, 5)
        .background(Color.black.opacity(0.5), in: RoundedRectangle(cornerRadius: 7))
        .padding(6)
        .allowsHitTesting(false)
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

/// The corner: all the short numbers when they are to stay, else the slow ones for a moment, then a dot
/// while it is slow.
struct NetworkStatusOverlay: View {
    @EnvironmentObject private var model: AppModel
    @ObservedObject var session: StreamSession
    let pinned: Bool
    @State private var notice = SlowNotice()
    private let tick = Timer.publish(every: 1, on: .main, in: .common).autoconnect()

    var body: some View {
        let status = NetworkStatus(model: model, session: session)
        let rows = pinned ? status.short : notice.told ? status.slow : []
        ZStack(alignment: .topLeading) {
            if !rows.isEmpty {
                NetworkStatusCorner(rows: rows).transition(.opacity)
            } else if notice.shown, !pinned {
                NetworkStatusDot(level: notice.level).transition(.opacity)
            }
        }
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
                    Toggle("一直显示在画面上", isOn: $pinned)
                } footer: {
                    Text("在画面左上角显示一小列数字，不挡操作。没打开时，网络变慢会显示几秒，再缩成一个小圆点。")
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
