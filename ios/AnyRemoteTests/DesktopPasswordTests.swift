@testable import AnyRemote
import XCTest
import CryptoKit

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

    func testLaunchConsumesPasswordOnceAndKeepsOptOut() throws {
        for kind in ["ssh", "vnc", "rdp"] {
            let host = desktop(kind)
            XCTAssertTrue(ServerLaunch(host: host).remember)
            let launch = ServerLaunch(host: host, password: " test 密码 ", remember: false)
            XCTAssertFalse(String(decoding: try JSONEncoder().encode(launch.host), as: UTF8.self).contains(" test 密码 "))
            XCTAssertEqual(launch.takePassword(), " test 密码 ")
            XCTAssertEqual(launch.takePassword(), "")
            XCTAssertFalse(launch.remember)
        }
    }

    @MainActor
    func testServerPrivateKeyStaysWithOneLogin() throws {
        let model = AppModel()
        var host = SSHHost()
        host.addr = "example.invalid"
        host.user = "alex"
        host.auth = "private"
        let pem = P256.Signing.PrivateKey().pemRepresentation
        var record: SSHHost?
        XCTAssertNil(model.saveServer(host, privateKey: pem) { record = $0 })
        var saved = try XCTUnwrap(record)
        defer { model.removeSSHHost(saved) }
        XCTAssertEqual(saved.auth, "private")
        XCTAssertFalse(String(decoding: try JSONEncoder().encode(saved), as: UTF8.self).contains("PRIVATE KEY"))
        saved.name = "Renamed"
        XCTAssertNil(model.saveServer(saved))
        saved.user = "sam"
        XCTAssertNotNil(model.saveServer(saved))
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
