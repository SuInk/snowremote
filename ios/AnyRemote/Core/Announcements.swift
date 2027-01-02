import Foundation
import MarketplaceKit
import Security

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
    var createdAt: Int64?
    var isReply: Bool?

    enum CodingKeys: String, CodingKey {
        case id, title, body, blocks, link
        case createdAt = "created_at"
        case isReply = "is_reply"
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
    static func shown(_ list: [Announcement], closed: Set<String>, now: Date, announcements: Bool = true, replies: Bool = true) -> Announcement? {
        list.first { a in
            guard a.isReply == true ? replies : announcements else { return false }
            let end = a.expiresAt ?? 0
            return !closed.contains(a.id) && (end == 0 || end > Int64(now.timeIntervalSince1970))
        }
    }
}

/// Fetches the announcements while the app is in front, and remembers those closed. No sign-in is needed.
@MainActor
final class AnnouncementsModel: ObservableObject {
    @Published private(set) var shown: Announcement?
    @Published var announceAlerts = UserDefaults.standard.object(forKey: "notifyAnnouncements") as? Bool ?? true {
        didSet {
            UserDefaults.standard.set(announceAlerts, forKey: "notifyAnnouncements")
            update()
        }
    }
    @Published var replyAlerts = UserDefaults.standard.object(forKey: "notifyFeedbackReplies") as? Bool ?? true {
        didSet {
            UserDefaults.standard.set(replyAlerts, forKey: "notifyFeedbackReplies")
            update()
        }
    }
    @Published private(set) var list: [Announcement] = []
    @Published private(set) var unread = 0
    @Published private(set) var failed = false
    private var scope: String?
    private var generation = 0
    private static let closedKey = "closedAnnouncements"

    private var service: String {
        #if DEBUG
        // Trying one out against a service on this Mac.
        if let s = ProcessInfo.processInfo.environment["ANYREMOTE_ANNOUNCE_SERVICE"] { return s }
        #endif
        return AppModel.accountService
    }

    static func identity(_ model: AppModel) -> String {
        model.signedIn ? "user." + (model.sessionAccountID ?? model.account?.accountID ?? "") : "guest"
    }

    static func token(_ model: AppModel, create: Bool = false) -> String? {
        let scope = identity(model)
        guard scope != "user." else { return nil }
        let key = "feedback-inbox." + scope
        if let stored = Keychain.get(key) { return stored }
        guard create else { return nil }
        var bytes = [UInt8](repeating: 0, count: 32)
        guard SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes) == errSecSuccess else { return nil }
        let value = bytes.map { String(format: "%02x", $0) }.joined()
        return Keychain.set(key, value, deviceOnly: true) ? value : nil
    }

    func refresh(_ model: AppModel) async {
        let identity = Self.identity(model)
        generation += 1
        let requestID = generation
        if scope != identity {
            scope = identity
            list = []
        }
        update()
        var features = [model.signedIn ? "signed-in" : "guest"]
        if MeView.version.contains("-canary.") { features.append("canary") }
        if model.grouped { features.append("paired") }
        if model.tailnet.running { features.append("tailscale") }
        if Bundle.main.bundleIdentifier == AppStoreRelease.legacyBundle { features.append("legacy-ios") }
        if Bundle.main.bundleIdentifier == AppStoreRelease.snowBundle { features.append("snow-ios") }
        #if arch(arm64)
        features.append("arm64")
        #elseif arch(x86_64)
        features.append("amd64")
        #endif
        if !ProcessInfo.processInfo.isiOSAppOnMac, await Self.isTestFlight() { features.append("testflight") }
        guard requestID == generation, identity == Self.identity(model), !Task.isCancelled else { return }
        var parts = URLComponents(string: service + "/v1/announcements")
        parts?.queryItems = [URLQueryItem(name: "platform", value: "ios"), URLQueryItem(name: "inbox", value: "1"),
                             URLQueryItem(name: "version", value: MeView.version),
                             URLQueryItem(name: "features", value: features.joined(separator: ","))]
        guard let url = parts?.url else { failed = true; return }
        var request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 20)
        if service == AppModel.accountService, let token = Self.token(model) {
            request.setValue("Bearer " + token, forHTTPHeaderField: "Authorization")
        }
        struct Answer: Decodable { var announcements: [Announcement] }
        do {
            let (data, response) = try await URLSession.shared.data(for: request)
            guard (response as? HTTPURLResponse)?.statusCode == 200 else { throw URLError(.badServerResponse) }
            let answer = try JSONDecoder().decode(Answer.self, from: data)
            guard requestID == generation, identity == Self.identity(model), !Task.isCancelled else { return }
            list = answer.announcements
            failed = false
            update()
        } catch {
            if requestID == generation && !Task.isCancelled { failed = true }
        }
    }

    func close(_ a: Announcement) { markRead([a.id]) }
    func markAllRead() { markRead(list.map(\.id)) }
    func isUnread(_ a: Announcement) -> Bool { !closed.contains(a.id) }

    private func markRead(_ ids: [String]) {
        let saved = closed.filter { !ids.contains($0) } + ids
        UserDefaults.standard.set(Array(saved.suffix(500)), forKey: Self.closedKey)
        update()
    }

    private var closed: [String] { UserDefaults.standard.stringArray(forKey: Self.closedKey) ?? [] }

    private func update() {
        let now = Date(), read = Set(closed)
        list.removeAll { ($0.expiresAt ?? 0) > 0 && Double($0.expiresAt ?? 0) <= now.timeIntervalSince1970 }
        shown = Announcement.shown(list, closed: read, now: now, announcements: announceAlerts, replies: replyAlerts)
        unread = list.filter { !read.contains($0.id) }.count
    }

    @inline(never)
    private static func isTestFlight() async -> Bool {
        if case .testFlight? = try? await AppDistributor.current { return true }
        return false
    }
}
