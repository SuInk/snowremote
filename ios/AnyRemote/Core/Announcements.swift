import Foundation

/// What whoever runs the account service tells everyone (internal/account/announcements.go).
struct Announcement: Codable, Equatable, Identifiable {
    var id: String
    var title: String
    /// The words alone. blocks has them with their looks; nil from a service from before Markdown.
    var body: String
    var blocks: [Block]?
    var link: String?
    /// Unix seconds; nil or 0: until deleted.
    var expiresAt: Int64?

    enum CodingKeys: String, CodingKey {
        case id, title, body, blocks, link
        case expiresAt = "expires_at"
    }

    /// A piece of the body, which the service reads from Markdown (internal/account/announcemd.go).
    struct Block: Codable, Equatable {
        var kind: String // text, heading, code, image or rule; others are skipped
        var level: Int?
        var indent: Int?
        var marker: String?
        var quote: Bool?
        var runs: [Run]?
        var text: String?
        var url: String?
    }

    struct Run: Codable, Equatable {
        var text: String
        var bold: Bool?
        var italic: Bool?
        var strike: Bool?
        var code: Bool?
        var url: String?
    }

    /// The newest of list (newest first) neither closed nor over.
    static func shown(_ list: [Announcement], closed: [String], now: Date) -> Announcement? {
        list.first { a in
            let end = a.expiresAt ?? 0
            return !closed.contains(a.id) && (end == 0 || end > Int64(now.timeIntervalSince1970))
        }
    }
}

/// Fetches the announcements while the app is in front, and remembers those closed. No sign-in is needed.
@MainActor
final class AnnouncementsModel: ObservableObject {
    @Published private(set) var shown: Announcement?
    private var list: [Announcement] = []
    private var fetchedAt: Date?
    private var fetching = false
    private static let closedKey = "closedAnnouncements"

    private var service: String {
        #if DEBUG
        // Trying one out against a service on this Mac.
        if let s = ProcessInfo.processInfo.environment["ANYREMOTE_ANNOUNCE_SERVICE"] { return s }
        #endif
        return AppModel.accountService
    }

    /// Asked each time the app comes to the front; it looks at most every 10 minutes.
    func refresh() async {
        update()
        if fetching { return }
        if let at = fetchedAt, Date().timeIntervalSince(at) < 600 { return }
        guard let url = URL(string: service + "/v1/announcements?platform=ios") else { return }
        fetching = true
        defer { fetching = false }
        struct Answer: Decodable { var announcements: [Announcement] }
        guard let (data, resp) = try? await URLSession.shared.data(for: URLRequest(url: url, timeoutInterval: 20)),
              (resp as? HTTPURLResponse)?.statusCode == 200,
              let answer = try? JSONDecoder().decode(Answer.self, from: data) else { return } // offline: tried again next time
        fetchedAt = Date()
        list = answer.announcements
        update()
    }

    func close(_ a: Announcement) {
        UserDefaults.standard.set(Array((closed + [a.id]).suffix(200)), forKey: Self.closedKey)
        update()
    }

    private var closed: [String] { UserDefaults.standard.stringArray(forKey: Self.closedKey) ?? [] }

    private func update() { shown = Announcement.shown(list, closed: closed, now: Date()) }
}
