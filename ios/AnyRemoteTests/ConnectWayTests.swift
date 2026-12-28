@testable import AnyRemote
import XCTest

/// The same cases as the Android app's ConnectWayTest.kt.
final class ConnectWayTests: XCTestCase {
    private let screen = FoundService(way: .vnc, name: "miku", host: "miku.local", addrs: ["192.168.1.9", "fe80::1%en0"], port: 5900)
    private let shell = FoundService(way: .ssh, name: "miku", host: "miku.local", addrs: ["192.168.1.9"], port: 22)

    func testAutoIsAnyRemoteUnlessOnlyTheSystemsOwnAnswers() {
        XCTAssertEqual(ConnectWay.use(.auto, answers: true, services: [.vnc, .ssh]), .anyremote)
        XCTAssertEqual(ConnectWay.use(.auto, answers: false, services: [.ssh, .vnc]), .vnc)
        XCTAssertEqual(ConnectWay.use(.auto, answers: false, services: [.ssh]), .ssh)
        XCTAssertEqual(ConnectWay.use(.auto, answers: false, services: []), .anyremote)
    }

    func testThePickedOneIsUsed() {
        XCTAssertEqual(ConnectWay.use(.vnc, answers: true, services: []), .vnc)
        XCTAssertEqual(ConnectWay.use(.ssh, answers: true, services: [.vnc]), .ssh)
        XCTAssertEqual(ConnectWay.use(.anyremote, answers: false, services: [.vnc]), .anyremote)
    }

    func testAServiceIsKnownByAddressOrName() {
        XCTAssertTrue(screen.isOn(names: ["书房"], endpoints: ["100.64.0.2:7890", "192.168.1.9:7890"]))
        XCTAssertTrue(screen.isOn(names: ["Miku.local"], endpoints: []))
        XCTAssertFalse(screen.isOn(names: ["miku 2"], endpoints: ["192.168.1.90:7890"]))
    }

    func testAnAddressWithoutItsPort() {
        XCTAssertEqual(FoundService.address("192.168.1.9:7890"), "192.168.1.9")
        XCTAssertEqual(FoundService.address("[FE80::1]:7890"), "fe80::1")
        XCTAssertEqual(FoundService.address("fe80::1"), "fe80::1")
        XCTAssertEqual(FoundService.address("wss://a.example.com/x"), "a.example.com")
    }

    func testStrangersAreOneEachWithoutThoseListed() {
        let nas = FoundService(way: .ssh, name: "nas", host: "nas.local", addrs: ["192.168.1.7"], port: 22)
        XCTAssertEqual(FoundService.strangers([shell, screen, nas], computers: [], servers: []), [screen, nas])
        XCTAssertEqual(FoundService.strangers([screen, shell, nas], computers: [(["miku"], [])], servers: ["NAS.local"]), [])
    }

    func testServerRouteClassification() {
        XCTAssertEqual(ServerRoute.of("192.168.1.20"), .lan)
        XCTAssertEqual(ServerRoute.of("10.0.0.5"), .lan)
        XCTAssertEqual(ServerRoute.of("172.16.0.10"), .lan)
        XCTAssertEqual(ServerRoute.of("127.0.0.1"), .lan)
        XCTAssertEqual(ServerRoute.of("miku.local"), .lan)
        XCTAssertEqual(ServerRoute.of("[fe80::1]"), .lan)
        XCTAssertEqual(ServerRoute.of("100.64.0.96"), .tailscale)
        XCTAssertEqual(ServerRoute.of("100.127.255.1"), .tailscale)
        XCTAssertEqual(ServerRoute.of("win.tail1234.ts.net"), .tailscale)
        XCTAssertEqual(ServerRoute.of("fd7a:115c:a1e0::1"), .tailscale)
        XCTAssertEqual(ServerRoute.of("8.8.8.8"), .remote)
        XCTAssertEqual(ServerRoute.of("rdp.example.com"), .remote)
    }

    func testRememberedDirectRoute() throws {
        let now = Date(timeIntervalSince1970: 1_000_000) // saved long before this launch
        let lan = "192.168.4.2:1234", ts = "100.68.7.8:1234"
        let both = lan + "," + ts
        var saved = SavedComputer(hostID: "A", name: "Studio", endpoints: both, lastConnected: now)
        let old = try JSONEncoder().encode(saved)
        saved = try JSONDecoder().decode(SavedComputer.self, from: old)
        XCTAssertNil(saved.directHint)
        var state = ConnectionState()
        state.host.hostID = "A"
        state.phase = .connected
        state.endpoint = lan
        saved.noteRoute(state, now: now)
        XCTAssertEqual(saved.preferredEndpoint(in: both), lan)
        state.route = "tailnet"
        state.endpoint = ts
        state.tailnetPath = "derp"
        state.p2p = true
        saved.noteRoute(state, now: now)
        XCTAssertEqual(saved.preferredEndpoint(in: both), lan)
        state.tailnetPath = "direct"
        state.host.hostID = "B"
        saved.noteRoute(state, now: now)
        XCTAssertEqual(saved.preferredEndpoint(in: both), lan)
        state.host.hostID = "A"
        saved.noteRoute(state, now: now)
        let restored = try JSONDecoder().decode(SavedComputer.self, from: JSONEncoder().encode(saved))
        XCTAssertEqual(restored.preferredEndpoint(in: both), ts)
        XCTAssertEqual(restored.preferredEndpoint(in: lan), "")
    }

    func testReprobeOnInterfaceChangeOrRecovery() {
        var link = NetworkWatch.LinkHistory()
        XCTAssertFalse(link.update(.wifi))
        XCTAssertFalse(link.update(.wifi))
        XCTAssertTrue(link.update(.cellular))
        XCTAssertFalse(link.update(.offline))
        XCTAssertTrue(link.update(.cellular))
        XCTAssertTrue(link.update(.wifi))
        XCTAssertFalse(link.update(.wifi))
    }
}
