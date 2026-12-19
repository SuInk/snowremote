import SwiftUI

/// A server's usage, as the Go core reads it from /proc (sshconn.Stats).
struct SSHStats: Decodable {
    var ok = false
    var error: String?
    var linux = false
    var uptime_s: Double = 0
    var cpu: Double = -1
    var cores = 0
    var load1: Double = 0
    var mem_total: Double = 0, mem_used: Double = 0
    var disk_total: Double = 0, disk_used: Double = 0
    var rx_rate: Double = 0, tx_rate: Double = 0

    enum CodingKeys: String, CodingKey {
        case ok, error, linux, uptime_s, cpu, cores, load1, mem_total, mem_used, disk_total, disk_used, rx_rate, tx_rate
    }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        ok = (try? c.decode(Bool.self, forKey: .ok)) ?? false
        error = try? c.decode(String.self, forKey: .error)
        linux = (try? c.decode(Bool.self, forKey: .linux)) ?? false
        uptime_s = (try? c.decode(Double.self, forKey: .uptime_s)) ?? 0
        cpu = (try? c.decode(Double.self, forKey: .cpu)) ?? -1
        cores = (try? c.decode(Int.self, forKey: .cores)) ?? 0
        load1 = (try? c.decode(Double.self, forKey: .load1)) ?? 0
        mem_total = (try? c.decode(Double.self, forKey: .mem_total)) ?? 0
        mem_used = (try? c.decode(Double.self, forKey: .mem_used)) ?? 0
        disk_total = (try? c.decode(Double.self, forKey: .disk_total)) ?? 0
        disk_used = (try? c.decode(Double.self, forKey: .disk_used)) ?? 0
        rx_rate = (try? c.decode(Double.self, forKey: .rx_rate)) ?? 0
        tx_rate = (try? c.decode(Double.self, forKey: .tx_rate)) ?? 0
    }
}

/// The strip above a server's terminal: CPU, memory and disk as short meters, then network.
struct SSHStatsStrip: View {
    let stats: SSHStats

    var body: some View {
        Group {
            if !stats.ok {
                Text("读不到服务器状态：\(stats.error ?? "")").lineLimit(1)
            } else if !stats.linux {
                Text("不是 Linux 服务器，读不到资源占用")
            } else {
                HStack(spacing: 12) {
                    meter("CPU", stats.cpu < 0 ? nil : stats.cpu / 100)
                    meter("内存", frac(stats.mem_used, stats.mem_total))
                    meter("磁盘", frac(stats.disk_used, stats.disk_total))
                    Spacer(minLength: 0)
                    VStack(alignment: .trailing, spacing: 0) {
                        Text("↓ \(rate(stats.rx_rate))")
                        Text("↑ \(rate(stats.tx_rate))")
                    }
                    .font(.system(size: 10).monospacedDigit())
                }
            }
        }
        .font(.caption2)
        .foregroundStyle(.white.opacity(0.85))
        .padding(.horizontal, 12).padding(.vertical, 6)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(SwiftUI.Color(white: 0.1))
    }

    private func meter(_ label: String, _ f: Double?) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 4) {
                Text(label).foregroundStyle(.white.opacity(0.55))
                Text(f.map { String(format: "%.0f%%", $0 * 100) } ?? "—").monospacedDigit()
            }
            Capsule().fill(.white.opacity(0.12)).frame(width: 52, height: 4)
                .overlay(alignment: .leading) {
                    Capsule().fill(color(f ?? 0)).frame(width: 52 * min(max(f ?? 0, 0), 1), height: 4)
                }
        }
    }

    private func color(_ f: Double) -> SwiftUI.Color {
        f >= 0.9 ? .red : (f >= 0.75 ? .orange : .green)
    }

    private func frac(_ a: Double, _ b: Double) -> Double? { b > 0 ? a / b : nil }

    private func rate(_ n: Double) -> String {
        ByteCountFormatter.string(fromByteCount: Int64(n), countStyle: .binary) + "/s"
    }
}
