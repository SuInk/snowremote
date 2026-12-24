import Foundation

/// How 窗口 and 终端 order what they list, picked on their 排序 page.
enum ListSort: String, CaseIterable {
    case manual = "手动排序", recent = "按最近", name = "按应用名" // as kept on the phone already

    var label: String {
        switch self {
        case .manual: "手动"
        case .recent: "按最近"
        case .name: "按名称"
        }
    }
}

/// The places things were dragged to, by list ("windows:<host>", "terminals:<host>", "servers"): JSON,
/// so @AppStorage redraws the page that reads it. The Android app (ListOrder.kt) does the same.
enum ManualOrder {
    static let key = "manualOrder"
    static let servers = "servers"
    static func windows(_ host: String) -> String { "windows:" + host }
    static func terminals(_ host: String) -> String { "terminals:" + host }

    /// Terminals come and go: how many places are kept of a list.
    static let limit = 60

    static func decode(_ raw: String) -> [String: [String]] {
        (try? JSONDecoder().decode([String: [String]].self, from: Data(raw.utf8))) ?? [:]
    }

    /// The dragged ones first, in their places; the others after them, as they came.
    static func apply<T>(_ items: [T], _ order: [String], id: (T) -> String) -> [T] {
        let rank = Dictionary(order.enumerated().map { ($1, $0) }, uniquingKeysWith: { a, _ in a })
        return items.enumerated().sorted {
            (rank[id($0.element)] ?? .max, $0.offset) < (rank[id($1.element)] ?? .max, $1.offset)
        }.map(\.element)
    }

    /// Keeps a list as shown now. Those not shown (closed for now) keep places after it.
    static func keep(_ raw: inout String, list: String, shown: [String]) {
        var all = decode(raw)
        let now = Set(shown)
        all[list] = Array((shown + (all[list] ?? []).filter { !now.contains($0) }).prefix(limit))
        guard let data = try? JSONEncoder().encode(all) else { return }
        raw = String(decoding: data, as: UTF8.self)
    }
}

/// 电脑文件's order.
enum FileSort: String, CaseIterable {
    case time = "按时间", name = "按名称", size = "按大小"
}

extension RemoteFolder {
    /// What the page shows: folders first, then in the order picked; a search is by name, in this folder.
    func shown(_ sort: FileSort, hidden: Bool, query: String) -> [RemoteFile] {
        let q = query.trimmingCharacters(in: .whitespaces)
        return entries.filter { (hidden || !$0.hidden) && (q.isEmpty || $0.name.localizedCaseInsensitiveContains(q)) }
            .sorted { a, b in
                if a.dir != b.dir { return a.dir }
                switch sort {
                case .time where a.modTime != b.modTime: return a.modTime > b.modTime
                case .size where !a.dir && a.size != b.size: return a.size > b.size
                default: return a.name.localizedStandardCompare(b.name) == .orderedAscending
                }
            }
    }

    /// The folders down to this one, each to go back to: 主目录 › 下载 › …; from the disk's root when
    /// outside the home folder.
    var crumbs: [(name: String, path: String)] {
        let sep: Character = path.contains("\\") && !path.contains("/") ? "\\" : "/"
        func trimmed(_ s: String) -> String { s.count > 1 && s.last == sep ? String(s.dropLast()) : s }
        let here = trimmed(path), home = trimmed(home ?? "")
        var out: [(name: String, path: String)] = []
        var rest = Substring(here), at = ""
        if !home.isEmpty, here == home || here.hasPrefix(home + String(sep)) {
            out.append(("主目录", home))
            at = home
            rest = here.dropFirst(home.count)
        } else if here.first == sep {
            out.append((String(sep), String(sep)))
        }
        for part in rest.split(separator: sep) {
            at += at.isEmpty && here.first != sep ? String(part) : String(sep) + part
            // A Windows drive alone means its current folder: C:\ is its root.
            out.append((String(part), part.last == ":" ? at + String(sep) : at))
        }
        return out
    }
}
