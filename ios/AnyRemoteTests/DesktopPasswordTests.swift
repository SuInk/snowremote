@testable import AnyRemote
import XCTest

final class DesktopPasswordTests: XCTestCase {
    private func desktop(_ kind: String) -> SSHHost {
        var host = SSHHost()
        host.id = UUID().uuidString
        host.addr = "example.invalid"
        host.user = "alex"
        host.kind = kind
        host.port = kind == "rdp" ? 3389 : 5900
        return host
    }

    func testCredentialBelongsToOneLogin() {
        let host = desktop("rdp")
        var edited = host
        edited.name = "Office"
        XCTAssertEqual(host.desktopPasswordKey, edited.desktopPasswordKey)
        for change: (inout SSHHost) -> Void in [
            { $0.id = "B" }, { $0.addr = "pc2.local" }, { $0.port = 3390 },
            { $0.user = "sam" }, { $0.kind = "vnc" },
        ] {
            edited = host
            change(&edited)
            XCTAssertNotEqual(host.desktopPasswordKey, edited.desktopPasswordKey)
        }
    }

    func testSaveReplaceAndForgetDesktopPassword() throws {
        for kind in ["rdp", "vnc"] {
            let host = desktop(kind)
            let key = host.desktopPasswordKey
            defer { Keychain.set(key, nil) }
            XCTAssertFalse(Keychain.contains(key))
            XCTAssertTrue(Keychain.set(key, " test 密码 ", deviceOnly: true))
            XCTAssertTrue(Keychain.contains(key))
            XCTAssertEqual(Keychain.get(key), " test 密码 ")
            XCTAssertTrue(Keychain.set(key, "changed-test", deviceOnly: true))
            XCTAssertEqual(Keychain.get(key), "changed-test")
            XCTAssertFalse(String(decoding: try JSONEncoder().encode(host), as: UTF8.self).contains("changed-test"))
            XCTAssertTrue(Keychain.set(key, nil))
            XCTAssertNil(Keychain.get(key))
        }
    }
}
