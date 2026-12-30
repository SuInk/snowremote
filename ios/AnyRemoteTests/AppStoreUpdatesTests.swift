import XCTest
@testable import AnyRemote

final class AppStoreUpdatesTests: XCTestCase {
    private let bundle = "net.0oq.snowremote"

    private func check(_ version: String, installed: String = "0.2.18", id: Int = 12345,
                       product: String = "net.0oq.snowremote", minimum: String = "18.0",
                       date: String = "2020-01-01T00:00:00Z") throws -> AppStoreRelease.Status {
        let json = """
        {"resultCount":1,"results":[{"bundleId":"\(product)","trackId":\(id),"version":"\(version)",
        "minimumOsVersion":"\(minimum)","releaseDate":"\(date)","trackViewUrl":"https://example.org/"}]}
        """
        return try AppStoreRelease.status(data: Data(json.utf8), bundle: bundle, installed: installed, system: "18.0.1")
    }

    func testNoListingOrWrongProduct() throws {
        let data = Data(#"{"resultCount":0,"results":[]}"#.utf8)
        XCTAssertEqual(try AppStoreRelease.status(data: data, bundle: bundle, installed: "0.2.18", system: "18"), .unlisted)
        XCTAssertEqual(try check("1.0", product: "net.example.other"), .unlisted)
        XCTAssertEqual(try check("1.0", id: 0), .unlisted)
        XCTAssertEqual(try check("1.0", date: "2099-01-01T00:00:00Z"), .unlisted)
    }

    func testNewerCompatibleReleaseAndAppStoreLink() throws {
        guard case .available(let app) = try check("0.10.0") else { return XCTFail("Expected an update") }
        XCTAssertEqual(app.url.absoluteString, "https://apps.apple.com/app/id12345")
        XCTAssertEqual(try check("1.0", minimum: "18.1"), .incompatible)
        XCTAssertEqual(try check("0.2.18"), .current)
        XCTAssertEqual(try check("0.2.9"), .current)
        XCTAssertEqual(try check("1.0.0", installed: "1.0"), .current)
        XCTAssertThrowsError(try check("1..0"))
        XCTAssertThrowsError(try check("1.0beta"))
    }

    func testRegion() throws {
        XCTAssertEqual(try AppStoreRelease.country("CHN", fallback: "US"), "cn")
        XCTAssertEqual(try AppStoreRelease.country("USA", fallback: "CN"), "us")
        XCTAssertEqual(try AppStoreRelease.country(nil, fallback: "GB"), "gb")
        XCTAssertThrowsError(try AppStoreRelease.country(nil, fallback: nil))
    }

    @MainActor
    func testManualCheckAndSkipOnlyThatVersion() async throws {
        let suite = UUID().uuidString
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        var result = AppStoreRelease.Status.unlisted
        var calls = 0
        let model = AppStoreUpdates(defaults: defaults) { calls += 1; return result }
        let now = Date()
        await model.check(now: now)
        XCTAssertNil(model.reminder)
        result = try check("1.0")
        await model.check(now: now.addingTimeInterval(60))
        XCTAssertEqual(calls, 1)
        await model.check(manual: true, now: now)
        let release = try XCTUnwrap(model.reminder)
        model.skip(release)
        XCTAssertNil(model.reminder)
        XCTAssertEqual(model.status, .available(release))
        let reopened = AppStoreUpdates(defaults: defaults) { result }
        await reopened.check(now: now)
        XCTAssertNil(reopened.reminder)
        XCTAssertEqual(reopened.status, .available(release))
        result = try check("1.1")
        await reopened.check(now: now.addingTimeInterval(6 * 3600))
        XCTAssertEqual(reopened.reminder?.version, "1.1")
    }

    @MainActor
    func testTransientFailure() async throws {
        var calls = 0
        let model = AppStoreUpdates {
            calls += 1
            if calls == 1 { throw URLError(.timedOut) }
            return .current
        }
        let now = Date()
        await model.check(now: now)
        XCTAssertNil(model.reminder)
        XCTAssertEqual(model.status, .failed)
        XCTAssertFalse(model.checking)
        await model.check(now: now.addingTimeInterval(60))
        XCTAssertEqual(calls, 1)
        await model.check(now: now.addingTimeInterval(15 * 60))
        XCTAssertEqual(model.status, .current)
    }
}
