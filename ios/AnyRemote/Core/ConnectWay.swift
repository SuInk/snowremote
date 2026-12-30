import Foundation

/// How a computer is connected to: SnowRemote on it, or what the system itself has. The Android app's
/// is the same (ConnectWay.kt).
enum ConnectWay: String, CaseIterable, Identifiable {
    case auto = "", anyremote, vnc, ssh

    var id: String { rawValue }

    var title: String {
        switch self {
        case .auto: return "自动"
        case .anyremote: return "SnowRemote"
        case .vnc: return "屏幕共享（VNC）"
        case .ssh: return "SSH（只有终端）"
        }
    }

    /// The one to use now. 自动 is SnowRemote, unless only the computer's own services answer.
    /// answers: SnowRemote on it was found, or is still being looked for.
    static func use(_ picked: ConnectWay, answers: Bool, services: [ConnectWay]) -> ConnectWay {
        if picked != .auto { return picked }
        return answers ? .anyremote : other(services) ?? .anyremote
    }

    /// What there is besides SnowRemote: the screen before a terminal.
    static func other(_ services: [ConnectWay]) -> ConnectWay? { [.vnc, .ssh].first(where: services.contains) }
}

/// Screen sharing or SSH, as a computer announces it on the local network (Bonjour).
struct FoundService: Equatable, Identifiable {
    var way: ConnectWay
    /// The computer's name.
    var name: String
    /// miku.local
    var host: String
    var addrs: [String]
    var port: Int

    var id: String { way.rawValue + ":" + name }

    /// Whether it is that computer's: at one of its addresses, or under its name.
    func isOn(names: [String], endpoints: [String]) -> Bool {
        let at = Set(endpoints.map(Self.address))
        if at.contains(host.lowercased()) || addrs.contains(where: { at.contains($0.lowercased()) }) { return true }
        return names.contains { computerName(now: $0, last: nil, account: nil).caseInsensitiveCompare(name) == .orderedSame }
    }

    /// An endpoint's address, without scheme, port and brackets.
    static func address(_ endpoint: String) -> String {
        var s = endpoint.lowercased()
        if let r = s.range(of: "://") { s = String(s[r.upperBound...]) }
        s = String(s.prefix { $0 != "/" })
        if s.hasPrefix("[") { return String(s.dropFirst().prefix { $0 != "]" }) }
        return s.filter { $0 == ":" }.count == 1 ? String(s.prefix { $0 != ":" }) : s
    }

    /// Those of computers in neither list, one for each: its screen before a terminal.
    static func strangers(_ found: [FoundService], computers: [(names: [String], endpoints: [String])], servers: [String]) -> [FoundService] {
        var byName: [String: FoundService] = [:]
        for s in found where !computers.contains(where: { s.isOn(names: $0.names, endpoints: $0.endpoints) }) && !s.isOn(names: [], endpoints: servers) {
            if let had = byName[s.name], had.way == .vnc { continue }
            byName[s.name] = s
        }
        return byName.values.sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
    }
}
