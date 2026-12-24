@testable import AnyRemote
import XCTest

/// The same cases as the Android app's TailnetAccountTest.kt.
final class TailnetAccountTests: XCTestCase {
    func testSaysWhoAndWhere() {
        let named = TailnetAccount(id: "1", login: "me@example.com", name: "Me")
        XCTAssertEqual([named.title, named.detail], ["Me", "Tailscale · me@example.com"])
        let login = TailnetAccount(id: "1", login: "me@example.com")
        XCTAssertEqual([login.title, login.detail], ["me@example.com", "Tailscale"])
        let own = TailnetAccount(id: "2", controlURL: "https://hs.example.com:8443", login: "me", name: "")
        XCTAssertEqual([own.title, own.detail], ["me", "Headscale · hs.example.com:8443"])
        XCTAssertEqual(TailnetAccount(id: "3", controlURL: "https://hs.example.com").title, "Headscale")
    }
}
