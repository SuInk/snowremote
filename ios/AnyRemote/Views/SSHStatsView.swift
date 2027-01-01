import SwiftUI

/// A server's usage, as the Go core reads it (sshconn.Stats).
struct SSHStats: Decodable, Equatable {
    var ok = false
    var error: String?
    var hostname: String?
    var system: String?
    var usage = false
    var uptime_s: Double = 0
    var cpu: Double = -1
    var cores = 0
    var load1: Double = 0
    var load5: Double = 0
    var load15: Double = 0
    var mem_total: Double = 0, mem_used: Double = 0
    var swap_total: Double = 0, swap_used: Double = 0
    var disk_total: Double = 0, disk_used: Double = 0
    var rx_rate: Double = 0, tx_rate: Double = 0
    var rx_total: Double = 0, tx_total: Double = 0

    enum CodingKeys: String, CodingKey {
        case ok, error, hostname, system, usage, uptime_s, cpu, cores
        case load1, load5, load15
        case mem_total, mem_used, swap_total, swap_used
        case disk_total, disk_used, rx_rate, tx_rate, rx_total, tx_total
    }

    init(
        ok: Bool = false, error: String? = nil, hostname: String? = nil, system: String? = nil,
        usage: Bool = false, uptime_s: Double = 0, cpu: Double = -1, cores: Int = 0,
        load1: Double = 0, load5: Double = 0, load15: Double = 0,
        mem_total: Double = 0, mem_used: Double = 0,
        swap_total: Double = 0, swap_used: Double = 0,
        disk_total: Double = 0, disk_used: Double = 0,
        rx_rate: Double = 0, tx_rate: Double = 0,
        rx_total: Double = 0, tx_total: Double = 0
    ) {
        self.ok = ok
        self.error = error
        self.hostname = hostname
        self.system = system
        self.usage = usage
        self.uptime_s = uptime_s
        self.cpu = cpu
        self.cores = cores
        self.load1 = load1
        self.load5 = load5
        self.load15 = load15
        self.mem_total = mem_total
        self.mem_used = mem_used
        self.swap_total = swap_total
        self.swap_used = swap_used
        self.disk_total = disk_total
        self.disk_used = disk_used
        self.rx_rate = rx_rate
        self.tx_rate = tx_rate
        self.rx_total = rx_total
        self.tx_total = tx_total
    }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        ok = (try? c.decode(Bool.self, forKey: .ok)) ?? false
        error = try? c.decode(String.self, forKey: .error)
        hostname = try? c.decode(String.self, forKey: .hostname)
        system = try? c.decode(String.self, forKey: .system)
        usage = (try? c.decode(Bool.self, forKey: .usage)) ?? false
        uptime_s = (try? c.decode(Double.self, forKey: .uptime_s)) ?? 0
        cpu = (try? c.decode(Double.self, forKey: .cpu)) ?? -1
        cores = (try? c.decode(Int.self, forKey: .cores)) ?? 0
        load1 = (try? c.decode(Double.self, forKey: .load1)) ?? 0
        load5 = (try? c.decode(Double.self, forKey: .load5)) ?? 0
        load15 = (try? c.decode(Double.self, forKey: .load15)) ?? 0
        mem_total = (try? c.decode(Double.self, forKey: .mem_total)) ?? 0
        mem_used = (try? c.decode(Double.self, forKey: .mem_used)) ?? 0
        swap_total = (try? c.decode(Double.self, forKey: .swap_total)) ?? 0
        swap_used = (try? c.decode(Double.self, forKey: .swap_used)) ?? 0
        disk_total = (try? c.decode(Double.self, forKey: .disk_total)) ?? 0
        disk_used = (try? c.decode(Double.self, forKey: .disk_used)) ?? 0
        rx_rate = (try? c.decode(Double.self, forKey: .rx_rate)) ?? 0
        tx_rate = (try? c.decode(Double.self, forKey: .tx_rate)) ?? 0
        rx_total = (try? c.decode(Double.self, forKey: .rx_total)) ?? 0
        tx_total = (try? c.decode(Double.self, forKey: .tx_total)) ?? 0
    }

    var hasLiveMetrics: Bool { ok && usage }

    var cpuFraction: Double? { cpu >= 0 && cpu.isFinite ? min(max(cpu / 100, 0), 1) : nil }
    var memFraction: Double? { Self.fraction(mem_used, mem_total) }
    var swapFraction: Double? { Self.fraction(swap_used, swap_total) }
    var diskFraction: Double? { Self.fraction(disk_used, disk_total) }

    static func fraction(_ used: Double, _ total: Double) -> Double? {
        guard total > 0, used.isFinite, total.isFinite else { return nil }
        return min(max(used / total, 0), 1)
    }

    static func meterColor(_ f: Double) -> SwiftUI.Color {
        f >= 0.9 ? .red : (f >= 0.75 ? .orange : Color(red: 0.25, green: 0.82, blue: 0.45))
    }

    static func formatBytes(_ n: Double) -> String {
        let clamped = max(0, n.isFinite ? n : 0)
        if clamped < 1024 { return "\(Int(clamped)) B" }
        let units = ["KB", "MB", "GB", "TB"]
        var val = clamped / 1024
        var idx = 0
        while val >= 1024 && idx < units.count - 1 {
            val /= 1024
            idx += 1
        }
        return val >= 100 ? String(format: "%.0f %@", val, units[idx]) : String(format: "%.1f %@", val, units[idx])
    }

    static func formatRate(_ n: Double) -> String {
        formatBytes(n) + "/s"
    }

    static func formatUptime(_ seconds: Double) -> String {
        let total = max(0, Int(seconds.isFinite ? seconds : 0))
        guard total > 0 else { return "—" }
        let days = total / 86400
        let hours = (total % 86400) / 3600
        let mins = (total % 3600) / 60
        if days > 0 {
            return say("\(days) 天 \(hours) 小时", "\(days)d \(hours)h")
        }
        if hours > 0 {
            return say("\(hours) 小时 \(mins) 分", "\(hours)h \(mins)m")
        }
        return say("\(max(1, mins)) 分钟", "\(max(1, mins))m")
    }
}

/// Compact telemetry strip above an SSH terminal, shown only when live Linux/macOS metrics exist.
/// Tapping opens the full server monitor card.
struct SSHStatsStrip: View {
    let stats: SSHStats
    var onTap: (() -> Void)? = nil

    var body: some View {
        if stats.hasLiveMetrics {
            Button {
                onTap?()
            } label: {
                HStack(spacing: 12) {
                    meter("CPU", stats.cpuFraction)
                    meter(say("内存", "RAM"), stats.memFraction)
                    meter(say("磁盘", "Disk"), stats.diskFraction)
                    Spacer(minLength: 4)
                    HStack(spacing: 8) {
                        Text("↓ \(SSHStats.formatRate(stats.rx_rate))")
                        Text("↑ \(SSHStats.formatRate(stats.tx_rate))")
                    }
                    .font(.system(size: 10.5, weight: .medium).monospacedDigit())
                    .foregroundStyle(.white.opacity(0.72))
                    .lineLimit(1)
                }
                .font(.caption2)
                .foregroundStyle(.white.opacity(0.88))
                .padding(.horizontal, 12)
                .padding(.vertical, 6)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(TerminalTheme.chrome)
                .overlay(alignment: .bottom) {
                    Rectangle().fill(Color.white.opacity(0.08)).frame(height: 0.5)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(say("服务器资源状态，轻点查看详情", "Server resource usage, tap for details"))
        }
    }

    private func meter(_ label: String, _ f: Double?) -> some View {
        HStack(spacing: 5) {
            Text(label).foregroundStyle(.white.opacity(0.55))
            Text(f.map { String(format: "%.0f%%", $0 * 100) } ?? "—")
                .fontWeight(.medium)
                .monospacedDigit()
            Capsule()
                .fill(.white.opacity(0.12))
                .frame(width: 34, height: 4)
                .overlay(alignment: .leading) {
                    Capsule()
                        .fill(SSHStats.meterColor(f ?? 0))
                        .frame(width: 34 * min(max(f ?? 0, 0), 1), height: 4)
                }
        }
    }
}

/// Detailed server resource monitor card shown above the SSH bottom capsule bar.
struct SSHStatsPanel: View {
    let stats: SSHStats?
    @Binding var showTopStrip: Bool
    let onClose: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 8) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(say("服务器状态", "Server Status"))
                        .font(.headline)
                    if let st = stats, let sys = [st.hostname, st.system].compactMap({ $0?.trimmingCharacters(in: .whitespaces) }).filter({ !$0.isEmpty }).joined(separator: " · ") as String?, !sys.isEmpty {
                        Text(sys)
                            .font(.caption)
                            .foregroundStyle(.white.opacity(0.62))
                            .lineLimit(1)
                    }
                }
                Spacer(minLength: 8)
                Button {
                    UIImpactFeedbackGenerator(style: .light).impactOccurred()
                    showTopStrip.toggle()
                } label: {
                    Label(say("顶部状态条", "Top strip"), systemImage: showTopStrip ? "pin.fill" : "pin")
                        .font(.caption.weight(.semibold))
                        .padding(.horizontal, 10)
                        .padding(.vertical, 6)
                        .background(showTopStrip ? Color.accentColor : Color.white.opacity(0.12), in: Capsule())
                }
                .buttonStyle(.plain)
                PanelCloseButton(action: onClose)
            }

            if let stats {
                if !stats.ok {
                    statusNote(
                        icon: "exclamationmark.circle",
                        text: say("暂时无法读取服务器状态", "Unable to read server metrics")
                            + ((stats.error?.isEmpty == false) ? "：\(stats.error!)" : "")
                    )
                } else if !stats.usage {
                    statusNote(
                        icon: "info.circle",
                        text: say("仅支持显示 Linux 和 macOS 服务器的资源占用", "Resource monitoring is supported on Linux and macOS servers.")
                    )
                } else {
                    VStack(spacing: 10) {
                        metricCard(
                            title: "CPU",
                            value: stats.cpuFraction.map { String(format: "%.0f%%", $0 * 100) } ?? "—",
                            detail: cpuDetail(stats),
                            fraction: stats.cpuFraction
                        )
                        metricCard(
                            title: say("内存", "Memory"),
                            value: "\(SSHStats.formatBytes(stats.mem_used)) / \(SSHStats.formatBytes(stats.mem_total))",
                            detail: swapDetail(stats),
                            fraction: stats.memFraction
                        )
                        metricCard(
                            title: say("磁盘 (/)", "Disk (/)"),
                            value: "\(SSHStats.formatBytes(stats.disk_used)) / \(SSHStats.formatBytes(stats.disk_total))",
                            detail: stats.diskFraction.map { String(format: "%.0f%%", $0 * 100) } ?? "",
                            fraction: stats.diskFraction
                        )
                        HStack(spacing: 10) {
                            infoPill(
                                title: say("实时网速", "Throughput"),
                                value: "↓ \(SSHStats.formatRate(stats.rx_rate))  ↑ \(SSHStats.formatRate(stats.tx_rate))"
                            )
                            infoPill(
                                title: say("运行时间", "Uptime"),
                                value: SSHStats.formatUptime(stats.uptime_s)
                            )
                        }
                    }
                }
            } else {
                HStack(spacing: 10) {
                    ProgressView().tint(.white)
                    Text(say("正在读取服务器状态…", "Sampling server metrics…"))
                        .font(.subheadline)
                        .foregroundStyle(.white.opacity(0.75))
                }
                .padding(.vertical, 12)
                .frame(maxWidth: .infinity, alignment: .center)
            }
        }
    }

    private func cpuDetail(_ st: SSHStats) -> String {
        var parts: [String] = []
        if st.cores > 0 { parts.append(say("\(st.cores) 核", "\(st.cores) cores")) }
        if st.load1 > 0 || st.load5 > 0 || st.load15 > 0 {
            parts.append(String(format: "Load %.2f / %.2f / %.2f", st.load1, st.load5, st.load15))
        }
        return parts.joined(separator: " · ")
    }

    private func swapDetail(_ st: SSHStats) -> String {
        var parts: [String] = []
        if let f = st.memFraction { parts.append(String(format: "%.0f%%", f * 100)) }
        if st.swap_total > 0 {
            parts.append("Swap \(SSHStats.formatBytes(st.swap_used)) / \(SSHStats.formatBytes(st.swap_total))")
        }
        return parts.joined(separator: " · ")
    }

    private func metricCard(title: String, value: String, detail: String, fraction: Double?) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline) {
                Text(title)
                    .font(.subheadline.weight(.semibold))
                Spacer(minLength: 8)
                Text(value)
                    .font(.footnote.weight(.medium).monospacedDigit())
                    .foregroundStyle(.white.opacity(0.92))
            }
            Capsule()
                .fill(Color.white.opacity(0.12))
                .frame(height: 6)
                .overlay(alignment: .leading) {
                    GeometryReader { geo in
                        Capsule()
                            .fill(SSHStats.meterColor(fraction ?? 0))
                            .frame(width: geo.size.width * min(max(fraction ?? 0, 0), 1), height: 6)
                    }
                }
            if !detail.isEmpty {
                Text(detail)
                    .font(.caption2.monospacedDigit())
                    .foregroundStyle(.white.opacity(0.6))
                    .lineLimit(1)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 9)
        .background(Color.white.opacity(0.07), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
    }

    private func infoPill(title: String, value: String) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(title)
                .font(.caption2)
                .foregroundStyle(.white.opacity(0.58))
            Text(value)
                .font(.caption.weight(.medium).monospacedDigit())
                .lineLimit(1)
                .minimumScaleFactor(0.8)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 12)
        .padding(.vertical, 9)
        .background(Color.white.opacity(0.07), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
    }

    private func statusNote(icon: String, text: String) -> some View {
        HStack(spacing: 10) {
            Image(systemName: icon)
                .foregroundStyle(.white.opacity(0.7))
            Text(text)
                .font(.footnote)
                .foregroundStyle(.white.opacity(0.78))
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.white.opacity(0.07), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
    }
}

/// Quick reusable SSH command snippet stored locally on the phone.
struct SSHSnippet: Codable, Identifiable, Equatable {
    var id: String
    var title: String
    var command: String
}

enum SSHSnippets {
    static let key = "sshSnippets"

    static var defaults: [SSHSnippet] {
        [
            SSHSnippet(id: "tmux", title: "tmux", command: "tmux attach || tmux"),
            SSHSnippet(id: "top", title: say("进程监控", "Processes"), command: "htop || top"),
            SSHSnippet(id: "docker", title: "Docker", command: "docker ps"),
            SSHSnippet(id: "disk", title: say("磁盘空间", "Disk free"), command: "df -h"),
            SSHSnippet(id: "git", title: "Git Status", command: "git status -sb"),
            SSHSnippet(id: "ports", title: say("监听端口", "Listening ports"), command: "ss -tulpn 2>/dev/null || netstat -an | head -n 30"),
        ]
    }

    static func decode(_ raw: String) -> [SSHSnippet] {
        guard !raw.isEmpty, let data = raw.data(using: .utf8),
              let list = try? JSONDecoder().decode([SSHSnippet].self, from: data)
        else {
            return defaults
        }
        return list
    }

    static func encode(_ list: [SSHSnippet]) -> String {
        guard let data = try? JSONEncoder().encode(list),
              let str = String(data: data, encoding: .utf8)
        else { return "" }
        return str
    }

    static func add(title: String, command: String, in raw: String) -> String {
        let cleanCmd = command.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cleanCmd.isEmpty else { return raw }
        let cleanTitle = title.trimmingCharacters(in: .whitespacesAndNewlines)
        var list = decode(raw)
        list.append(SSHSnippet(
            id: UUID().uuidString,
            title: cleanTitle.isEmpty ? cleanCmd : cleanTitle,
            command: cleanCmd
        ))
        return encode(list)
    }

    static func remove(id: String, in raw: String) -> String {
        var list = decode(raw)
        list.removeAll { $0.id == id }
        return encode(list)
    }
}
