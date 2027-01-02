import Foundation
import StoreKit
import MarketplaceKit

struct AppStoreRelease: Equatable, Codable {
    enum Destination: Equatable, Codable {
        case appStore(Int64)
        case testFlight(build: String, expires: Date, invite: URL)
    }

    let version: String
    let destination: Destination

    static let testFlightURL = URL(string: "https://testflight.apple.com/join/GEKs567Y")!
    static let downloadURL = URL(string: "https://snowremote.com/#download")!
    static let migrationURL = URL(string: "https://snowremote.com/download/testflight.json")!
    static let legacyBundle = "net.0oq.anyremote"
    static let snowBundle = "com.snowremote.app"
    static let snowTestFlightURL = URL(string: "https://testflight.apple.com/join/ERmXCjnC")!
    static let storeURL = URL(string: "https://apps.apple.com/app/id6854263516")!

    static func updateURL(for distributor: AppDistributor?, bundleID: String?) -> URL {
        guard bundleID == snowBundle else { return downloadURL }
        switch distributor {
        case .appStore?: return storeURL
        case .testFlight?: return snowTestFlightURL
        default: return downloadURL
        }
    }

    private struct Migration: Decodable {
        let snowremoteInviteCode: String?

        // A withdrawal sends an explicit null. A missing key is a failed refresh.
        private enum Keys: CodingKey { case snowremoteInviteCode }
        init(from decoder: Decoder) throws {
            let values = try decoder.container(keyedBy: Keys.self)
            snowremoteInviteCode = try values.decode(String?.self, forKey: .snowremoteInviteCode)
        }

        var invitation: URL? {
            guard let code = snowremoteInviteCode, code.utf8.count == 8,
                  code.allSatisfy({ $0.isASCII && ($0.isLetter || $0.isNumber) }),
                  code.lowercased() != AppStoreRelease.testFlightURL.lastPathComponent.lowercased()
            else { return nil }
            return URL(string: "https://testflight.apple.com/join/" + code)
        }
    }
    var url: URL {
        switch destination {
        case .appStore(let id): URL(string: "https://apps.apple.com/app/id\(id)")!
        case .testFlight(_, _, let invite): invite
        }
    }

    var channel: String {
        switch destination {
        case .appStore: "App Store"
        case .testFlight: "TestFlight"
        }
    }

    var displayVersion: String {
        switch destination {
        case .appStore: version
        case .testFlight(let build, _, _): "\(version) (\(build))"
        }
    }

    enum Status: Equatable, Codable {
        case unlisted, noBeta, current, incompatible, failed
        case available(AppStoreRelease)
        case migrate(URL)
    }

    private struct Response: Decodable {
        struct Listing: Decodable {
            let bundleId: String
            let trackId: Int64
            let version: String
            let minimumOsVersion: String
            let releaseDate: Date
            let currentVersionReleaseDate: Date?
        }
        let results: [Listing]
    }

    private struct BetaFeed: Decodable {
        struct Release: Decodable {
            let version: String
            let build: String
            let minimumOS: String
            let expiresAt: Int64
        }
        let release: Release?

        private enum Keys: CodingKey { case release }
        init(from decoder: Decoder) throws {
            let values = try decoder.container(keyedBy: Keys.self)
            release = try values.decode(Release?.self, forKey: .release)
        }
    }

    private static func components(_ version: String) throws -> [Int] {
        let parts = version.split(separator: ".", omittingEmptySubsequences: false)
        guard (1...3).contains(parts.count) else { throw URLError(.cannotParseResponse) }
        var values = [0, 0, 0]
        for (index, part) in parts.enumerated() {
            guard part.allSatisfy({ $0.isASCII && $0.isNumber }), let value = Int(part) else {
                throw URLError(.cannotParseResponse)
            }
            values[index] = value
        }
        return values
    }

    static func status(data: Data, bundle: String, installed: String, system: String, now: Date = Date()) throws -> Status {
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        let response = try decoder.decode(Response.self, from: data)
        guard let app = response.results.first(where: { $0.bundleId == bundle }),
              app.trackId > 0, app.releaseDate <= now, (app.currentVersionReleaseDate ?? app.releaseDate) <= now
        else { return .unlisted }
        guard try components(installed).lexicographicallyPrecedes(components(app.version)) else { return .current }
        guard try !components(system).lexicographicallyPrecedes(components(app.minimumOsVersion)) else { return .incompatible }
        return .available(Self(version: app.version, destination: .appStore(app.trackId)))
    }

    static func betaStatus(data: Data, installed: String, build: String, system: String, now: Date = Date(),
                           invite: URL = testFlightURL) throws -> Status {
        guard let beta = try JSONDecoder().decode(BetaFeed.self, from: data).release else { return .noBeta }
        let expires = Date(timeIntervalSince1970: TimeInterval(beta.expiresAt))
        guard expires > now else { return .noBeta }
        // Build numbers can start over on a new marketing version.
        let local = try components(installed) + components(build)
        let offered = try components(beta.version) + components(beta.build)
        guard local.lexicographicallyPrecedes(offered) else { return .current }
        guard try !components(system).lexicographicallyPrecedes(components(beta.minimumOS)) else { return .incompatible }
        return .available(Self(version: beta.version, destination: .testFlight(build: beta.build, expires: expires, invite: invite)))
    }

    // StoreKit gives a three-letter code, while the lookup endpoint takes two.
    static func country(_ storefront: String?, fallback: String?) throws -> String {
        let region = storefront.flatMap { Locale(identifier: "und_" + $0).region?.identifier } ?? fallback
        guard let region, region.count == 2, region.allSatisfy({ $0.isASCII && $0.isLetter }) else {
            throw URLError(.badURL)
        }
        return region.lowercased()
    }

    private static func fetch(_ url: URL) async throws -> Data {
        var request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 10)
        request.httpShouldHandleCookies = false
        let (data, response) = try await URLSession.shared.data(for: request)
        guard (response as? HTTPURLResponse)?.statusCode == 200 else { throw URLError(.badServerResponse) }
        return data
    }

    static func lookup() async throws -> Status {
        guard let installed = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String,
              let build = Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String else {
            throw URLError(.cannotParseResponse)
        }
        let os = ProcessInfo.processInfo.operatingSystemVersion
        let system = "\(os.majorVersion).\(os.minorVersion).\(os.patchVersion)"
        if ProcessInfo.processInfo.isiOSAppOnMac { return .current }
        let service = await AppModel.accountService
        return try await Self.lookupLive(service: service, installed: installed, build: build, system: system, get: fetch)
    }

    @inline(never)
    private static func lookupLive(service: String, installed: String, build: String,
                                   system: String, get: (URL) async throws -> Data) async throws -> Status {
        return try await lookup(distributor: AppDistributor.current, service: service,
                                installed: installed, build: build, system: system, get: get)
    }

    static func lookup(distributor: AppDistributor, service: String, installed: String, build: String,
                       system: String, bundleID: String? = Bundle.main.bundleIdentifier,
                       get: (URL) async throws -> Data) async throws -> Status {
        if case .testFlight = distributor {
            // The website switches the public invite and the migration notice together.
            // Never send a new-ID tester back to the legacy group.
            let migration = try await JSONDecoder().decode(Migration.self, from: get(migrationURL))
            let invite: URL
            switch bundleID {
            case legacyBundle:
                if let next = migration.invitation { return .migrate(next) }
                invite = testFlightURL
            case snowBundle:
                guard let next = migration.invitation else { return .noBeta }
                invite = next
            default:
                return .noBeta
            }
            guard let url = URL(string: service + "/v1/updates/testflight") else { throw URLError(.badURL) }
            return try await betaStatus(data: get(url), installed: installed, build: build, system: system, invite: invite)
        }
        guard let bundle = bundleID,
              var query = URLComponents(string: "https://itunes.apple.com/lookup") else { throw URLError(.badURL) }
        let storefront = await Storefront.current
        let region = try country(storefront?.countryCode, fallback: Locale.current.region?.identifier)
        query.queryItems = [
            URLQueryItem(name: "bundleId", value: bundle),
            URLQueryItem(name: "country", value: region),
            URLQueryItem(name: "entity", value: "software"),
        ]
        guard let url = query.url else { throw URLError(.badURL) }
        return try await status(data: get(url), bundle: bundle, installed: installed, system: system)
    }
}

@MainActor
final class AppStoreUpdates: ObservableObject {
    @Published private(set) var status: AppStoreRelease.Status?
    @Published private(set) var checking = false
    @Published private(set) var refreshFailed = false
    @Published private var skipped: String?
    private let defaults: UserDefaults
    private let lookup: () async throws -> AppStoreRelease.Status
    private var retryAt = Date.distantPast
    private static let skippedKey = "skippedAppStoreVersion"

    private static let cacheKey = "lastAvailableAppUpdate"
    private struct CachedUpdate: Codable {
        let installation: String
        let status: AppStoreRelease.Status
    }
    private static var installation: String {
        let bundle = Bundle.main
        return [bundle.bundleIdentifier, bundle.infoDictionary?["CFBundleShortVersionString"] as? String,
                bundle.infoDictionary?["CFBundleVersion"] as? String].compactMap { $0 }.joined(separator: "/")
    }

    init(defaults: UserDefaults = .standard, lookup: @escaping () async throws -> AppStoreRelease.Status = AppStoreRelease.lookup) {
        self.defaults = defaults
        self.lookup = lookup
        skipped = defaults.string(forKey: Self.skippedKey)
        if let data = defaults.data(forKey: Self.cacheKey),
           let cached = try? JSONDecoder().decode(CachedUpdate.self, from: data),
           cached.installation == Self.installation {
            status = cached.status
            expireBeta(at: Date())
        } else {
            defaults.removeObject(forKey: Self.cacheKey)
        }
    }

    var reminder: AppStoreRelease? {
        guard case .available(let app) = status, app.displayVersion != skipped else { return nil }
        return app
    }

    var migrationReminder: URL? {
        guard case .migrate(let url) = status, skipped != url.absoluteString else { return nil }
        return url
    }

    func dismissMigration(_ url: URL) {
        skipped = url.absoluteString
        defaults.set(skipped, forKey: Self.skippedKey)
    }

    func skip(_ app: AppStoreRelease) {
        skipped = app.displayVersion
        defaults.set(app.displayVersion, forKey: Self.skippedKey)
    }

    private func expireBeta(at now: Date) {
        if case .available(let app) = status, case .testFlight(_, let expires, _) = app.destination, now >= expires {
            status = .noBeta
            defaults.removeObject(forKey: Self.cacheKey)
            retryAt = .distantPast
        }
    }

    func check(manual: Bool = false, now: Date = Date()) async {
        expireBeta(at: now)
        guard !checking, manual || now >= retryAt else { return }
        checking = true
        defer { checking = false }
        do {
            let result = try await lookup()
            guard result != .failed else { throw URLError(.badServerResponse) }
            refreshFailed = false
            status = result
            switch result {
            case .available, .migrate:
                let cached = CachedUpdate(installation: Self.installation, status: result)
                defaults.set(try? JSONEncoder().encode(cached), forKey: Self.cacheKey)
            default:
                defaults.removeObject(forKey: Self.cacheKey)
            }
            retryAt = now.addingTimeInterval(30 * 60)
        } catch {
            refreshFailed = true
            switch status {
            case .available, .migrate: break
            default: status = .failed
            }
            retryAt = now.addingTimeInterval(15 * 60)
        }
    }
}
