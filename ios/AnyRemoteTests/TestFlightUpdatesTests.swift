import MarketplaceKit
import XCTest
@testable import AnyRemote

final class TestFlightUpdatesTests: XCTestCase {
    private func feed(_ version: String = "0.2.18", _ build: String = "2023", minimum: String = "18.0",
                      expires: Int = 4102444800) -> Data {
        Data("""
        {"release":{"version":"\(version)","build":"\(build)","minimumOS":"\(minimum)","expiresAt":\(expires),
        "url":"https://example.org/"}}
        """.utf8)
    }

    private func check(_ data: Data) throws -> AppStoreRelease.Status {
        try AppStoreRelease.betaStatus(data: data, installed: "0.2.18", build: "2022", system: "18.0.1")
    }

    func testBetaBuildOrderAndCompatibility() throws {
        XCTAssertEqual(try check(feed("0.2.18", "2022")), .current)
        XCTAssertEqual(try check(feed("0.2.18", "999")), .current)
        XCTAssertEqual(try check(feed("0.2.17", "9999")), .current)
        XCTAssertEqual(try check(feed(minimum: "18.1")), .incompatible)
        XCTAssertEqual(try check(feed(expires: 1)), .noBeta)
        XCTAssertEqual(try check(Data(#"{"release":null}"#.utf8)), .noBeta)
        XCTAssertThrowsError(try check(feed("0.2.18", "2023-beta")))
        XCTAssertThrowsError(try check(Data(#"{"release":{"version":"0.2.18"}}"#.utf8)))
        guard case .available(let app) = try check(feed("0.2.19", "1")) else { return XCTFail("build reset") }
        XCTAssertEqual(app.displayVersion, "0.2.19 (1)")
    }

    func testIncompleteFeedsDoNotWithdrawUpdates() async throws {
        let empty = Data("{}".utf8)
        XCTAssertThrowsError(try check(empty))
        do {
            _ = try await AppStoreRelease.lookup(distributor: .testFlight, service: "https://example.org",
                                                 installed: "0.2.18", build: "2022", system: "18",
                                                 bundleID: AppStoreRelease.snowBundle) { _ in empty }
            XCTFail("Missing invitation key should fail the refresh")
        } catch DecodingError.keyNotFound { }
    }

    func testConnectionUpgradeUsesInstalledChannel() {
        let app = AppStoreRelease.snowBundle
        XCTAssertEqual(AppStoreRelease.updateURL(for: .appStore, bundleID: app).absoluteString,
                       "https://apps.apple.com/app/id6854263516")
        XCTAssertEqual(AppStoreRelease.updateURL(for: .testFlight, bundleID: app).absoluteString,
                       "https://testflight.apple.com/join/ERmXCjnC")
        XCTAssertEqual(AppStoreRelease.updateURL(for: .testFlight, bundleID: AppStoreRelease.legacyBundle),
                       AppStoreRelease.downloadURL)
        XCTAssertEqual(AppStoreRelease.updateURL(for: nil, bundleID: app), AppStoreRelease.downloadURL)
    }

    func testIndependentChannels() async throws {
        let service = "https://example.org"
        let result = try await AppStoreRelease.lookup(distributor: .testFlight, service: service, installed: "0.2.18",
                                                       build: "2022", system: "18.0", bundleID: AppStoreRelease.legacyBundle) { url in
            if url == AppStoreRelease.migrationURL { return Data(#"{"snowremoteInviteCode":null}"#.utf8) }
            XCTAssertEqual(url.absoluteString, service + "/v1/updates/testflight")
            return self.feed()
        }
        guard case .available(let app) = result else { return XCTFail("missing update") }
        XCTAssertEqual(app.url.absoluteString, "https://testflight.apple.com/join/GEKs567Y")
        XCTAssertEqual(app.channel, "TestFlight")
        XCTAssertEqual(app.displayVersion, "0.2.18 (2023)")
        let store = try await AppStoreRelease.lookup(distributor: .appStore, service: service, installed: "0.2.18",
                                                     build: "2022", system: "18.0") { url in
            XCTAssertEqual(url.host, "itunes.apple.com")
            return Data(#"{"resultCount":0,"results":[]}"#.utf8)
        }
        XCTAssertEqual(store, .unlisted)
    }

    func testInviteCutover() async throws {
        func check(_ bundle: String, _ code: String?) async throws -> AppStoreRelease.Status {
            try await AppStoreRelease.lookup(distributor: .testFlight, service: "https://example.org",
                                             installed: "0.2.18", build: "2022", system: "18", bundleID: bundle) { url in
                if url == AppStoreRelease.migrationURL {
                    guard let code else { throw URLError(.timedOut) }
                    return try JSONEncoder().encode(["snowremoteInviteCode": code])
                }
                return self.feed()
            }
        }
        for bundle in [AppStoreRelease.legacyBundle, AppStoreRelease.snowBundle] {
            do {
                _ = try await check(bundle, nil)
                XCTFail("A timeout isn't a withdrawn invitation")
            } catch let error as URLError {
                XCTAssertEqual(error.code, .timedOut)
            }
        }
        for code: String? in ["", "GEKs567Y", "https://evil.example", "../abcde"] {
            let legacy = try await check(AppStoreRelease.legacyBundle, code)
            XCTAssertEqual(legacy, try self.check(feed()))
            let newApp = try await check(AppStoreRelease.snowBundle, code)
            XCTAssertEqual(newApp, .noBeta)
        }
        let invite = URL(string: "https://testflight.apple.com/join/AbCd1234")!
        let migration = try await check(AppStoreRelease.legacyBundle, "AbCd1234")
        XCTAssertEqual(migration, .migrate(invite))
        guard case .available(let release) = try await check(AppStoreRelease.snowBundle, "AbCd1234")
        else { return XCTFail("Expected a beta update") }
        XCTAssertEqual(release.url, invite)
    }

    @MainActor
    func testAvailableUpdateSurvivesRelaunchAndOfflineRefreshUntilWithdrawn() async throws {
        let suite = UUID().uuidString
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let offer = try check(feed())
        let first = AppStoreUpdates(defaults: defaults) { offer }
        await first.check()
        let offline = AppStoreUpdates(defaults: defaults) { throw URLError(.timedOut) }
        XCTAssertEqual(offline.status, offer)
        await offline.check()
        XCTAssertEqual(offline.status, offer)
        XCTAssertTrue(offline.refreshFailed)
        let withdrawn = AppStoreUpdates(defaults: defaults) { .noBeta }
        XCTAssertNotNil(withdrawn.reminder)
        await withdrawn.check()
        XCTAssertNil(AppStoreUpdates(defaults: defaults).reminder)
    }

    @MainActor
    func testMigrationDismissalAndWithdrawal() async throws {
        let suite = UUID().uuidString
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let invite = URL(string: "https://testflight.apple.com/join/AbCd1234")!
        var result = AppStoreRelease.Status.migrate(invite)
        let model = AppStoreUpdates(defaults: defaults) { result }
        await model.check()
        XCTAssertEqual(model.migrationReminder, invite)
        model.dismissMigration(invite)
        let reopened = AppStoreUpdates(defaults: defaults) { result }
        XCTAssertEqual(reopened.status, .migrate(invite))
        XCTAssertNil(reopened.migrationReminder)
        await reopened.check()
        XCTAssertNil(reopened.migrationReminder)
        XCTAssertEqual(reopened.status, .migrate(invite))
        result = .noBeta
        await reopened.check(manual: true)
        XCTAssertEqual(reopened.status, .noBeta)
    }

    @MainActor
    func testSkipOnlyOneBuildAndWithdraw() async throws {
        let suite = UUID().uuidString
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let now = Date()
        var status = try check(feed(expires: Int(now.timeIntervalSince1970) + 60))
        let updates = AppStoreUpdates(defaults: defaults) { status }
        await updates.check(now: now)
        let release = try XCTUnwrap(updates.reminder)
        updates.skip(release)
        XCTAssertNil(updates.reminder)
        XCTAssertEqual(updates.status, status)
        let reopened = AppStoreUpdates(defaults: defaults) { status }
        await reopened.check(now: now)
        XCTAssertNil(reopened.reminder)
        status = .noBeta
        await reopened.check(now: now.addingTimeInterval(61))
        XCTAssertEqual(reopened.status, .noBeta)
        status = try check(feed("0.2.18", "2024"))
        await reopened.check(manual: true)
        XCTAssertEqual(reopened.reminder?.displayVersion, "0.2.18 (2024)")
        status = .noBeta
        await reopened.check(manual: true)
        XCTAssertNil(reopened.reminder)
    }
}
