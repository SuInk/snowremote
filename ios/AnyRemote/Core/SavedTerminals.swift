import Foundation

/// A terminal that ran on a computer when it was last connected. 终端 lists them while the computer
/// isn't connected, so going back to one is a single tap.
struct SavedTerminal: Codable, Equatable, Identifiable {
    var id: String // the session's
    var name: String
}

/// Those of every computer, by host ID: JSON, so @AppStorage redraws the page that reads it. The Android
/// app (SavedTerminals.kt) and the Mac (last_terminals.go) keep the same.
enum SavedTerminals {
    static let key = "lastTerminals"
    /// How many are kept of a computer, the newest ones.
    static let limit = 8

    static func decode(_ raw: String) -> [String: [SavedTerminal]] {
        (try? JSONDecoder().decode([String: [SavedTerminal]].self, from: Data(raw.utf8))) ?? [:]
    }

    /// What to keep of a computer's sessions: the running ones, names told apart by number.
    static func from(_ sessions: [TermSession]) -> [SavedTerminal] {
        var list = sessions.filter(\.running).map { SavedTerminal(id: $0.sessionID, name: $0.title.isEmpty ? "终端" : $0.title) }
        let count = Dictionary(grouping: list, by: \.name).mapValues(\.count)
        var at: [String: Int] = [:]
        for i in list.indices {
            let name = list[i].name
            guard count[name, default: 0] > 1 else { continue }
            at[name, default: 0] += 1
            list[i].name = "\(name) \(at[name]!)"
        }
        return Array(list.suffix(limit))
    }

    static func saw(_ s: StateSnapshot) {
        keep(from(s.sessions), of: s.host.hostID)
    }

    static func forget(_ hostID: String) { keep([], of: hostID) }

    /// Takes one off the list. Still running, it is back the next time its computer is connected.
    static func remove(_ id: String, of hostID: String) {
        let all = decode(UserDefaults.standard.string(forKey: key) ?? "")
        keep((all[hostID] ?? []).filter { $0.id != id }, of: hostID)
    }

    private static func keep(_ list: [SavedTerminal], of hostID: String) {
        var all = decode(UserDefaults.standard.string(forKey: key) ?? "")
        guard !hostID.isEmpty, all[hostID] ?? [] != list else { return }
        all[hostID] = list.isEmpty ? nil : list
        guard let data = try? JSONEncoder().encode(all) else { return }
        UserDefaults.standard.set(String(data: data, encoding: .utf8), forKey: key)
    }
}
