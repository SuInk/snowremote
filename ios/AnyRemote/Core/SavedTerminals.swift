import Foundation

/// A terminal kept in the list: one started from this phone, or picked with 留在列表. 终端 lists them
/// while their computer isn't connected, so going back to one is a single tap.
struct SavedTerminal: Codable, Equatable, Identifiable {
    var id: String // the session's
    var name: String
}

/// Those of every computer, by host ID: JSON, so @AppStorage redraws the page that reads it. The Android
/// app (SavedTerminals.kt) does the same.
enum SavedTerminals {
    static let key = "keptTerminals"
    static func decode(_ raw: String) -> [String: [SavedTerminal]] {
        (try? JSONDecoder().decode([String: [SavedTerminal]].self, from: Data(raw.utf8))) ?? [:]
    }

    /// The kept ones as they are now: those still running, names told apart by number.
    static func from(_ sessions: [TermSession], kept: Set<String>) -> [SavedTerminal] {
        var list = sessions.filter(\.running).map { SavedTerminal(id: $0.sessionID, name: $0.title.isEmpty ? "终端" : $0.title) }
        let count = Dictionary(grouping: list, by: \.name).mapValues(\.count)
        var at: [String: Int] = [:]
        for i in list.indices {
            let name = list[i].name
            guard count[name, default: 0] > 1 else { continue }
            at[name, default: 0] += 1
            list[i].name = "\(name) \(at[name]!)"
        }
        return list.filter { kept.contains($0.id) }
    }

    static func saw(_ s: StateSnapshot) {
        keep(from(s.sessions, kept: ids(s.host.hostID)), of: s.host.hostID)
    }

    /// Keeps one of the connected computer's terminals in the list for when it isn't.
    static func add(_ id: String, in s: StateSnapshot) {
        keep(from(s.sessions, kept: ids(s.host.hostID).union([id])), of: s.host.hostID)
    }

    private static func ids(_ hostID: String) -> Set<String> {
        Set((decode(UserDefaults.standard.string(forKey: key) ?? "")[hostID] ?? []).map(\.id))
    }

    static func forget(_ hostID: String) { keep([], of: hostID) }

    /// Takes one off the list. It goes on running on its computer.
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
