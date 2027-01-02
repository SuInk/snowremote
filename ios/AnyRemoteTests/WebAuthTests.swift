@testable import AnyRemote
import XCTest

@MainActor
final class WebAuthTests: XCTestCase {
    func testGoogleSceneReturnMatchesOnlyCurrentSession() async throws {
        let auth = WebAuth()
        let scheme = "com.googleusercontent.apps.test"
        let page = try XCTUnwrap(URL(string: "https://example.invalid/?state=current"))
        let good = try XCTUnwrap(URL(string: "\(scheme):/oauth2redirect?code=test&state=current"))
        let stale = try XCTUnwrap(URL(string: "\(scheme):/oauth2redirect?code=test&state=old"))
        let result = try await auth.runSession(page: page, scheme: scheme) { complete in
            XCTAssertFalse(auth.receiveGoogleReturn(stale))
            XCTAssertTrue(auth.receiveGoogleReturn(good))
            complete(nil, WebAuth.Canceled())
            return false
        }
        XCTAssertEqual(result, good)
        XCTAssertFalse(auth.receiveGoogleReturn(good))
    }

    func testFailedStartAndLateCallbackFinishOnlyOnce() async {
        let auth = WebAuth()
        var late: (@MainActor (URL?, Error?) -> Void)?
        do {
            _ = try await auth.runSession { complete in
                late = complete
                return false
            }
            XCTFail("Expected a launch failure")
        } catch {
            XCTAssertEqual((error as NSError).domain, "SnowRemote")
        }
        late?(nil, nil)
    }

    func testCallbackBeforeFailedStartWinsOnlyOnce() async throws {
        let auth = WebAuth()
        let url = try XCTUnwrap(URL(string: "anyremote://done"))
        let result = try await auth.runSession { complete in
            complete(url, nil)
            complete(nil, nil)
            return false
        }
        XCTAssertEqual(result, url)
    }

    func testCancellationAndStaleCallbackCannotFinishNextLogin() async throws {
        let auth = WebAuth()
        var stale: (@MainActor (URL?, Error?) -> Void)?
        do {
            _ = try await auth.runSession { complete in
                stale = complete
                auth.cancel()
                return true
            }
            XCTFail("Expected cancellation")
        } catch is WebAuth.Canceled {}
        let url = try XCTUnwrap(URL(string: "anyremote://new"))
        let result = try await auth.runSession { complete in
            stale?(nil, nil)
            complete(url, nil)
            return true
        }
        XCTAssertEqual(result, url)
    }
}
