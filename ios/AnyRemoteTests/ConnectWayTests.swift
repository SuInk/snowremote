@testable import AnyRemote
import XCTest

/// The same cases as the Android app's ConnectWayTest.kt.
final class ConnectWayTests: XCTestCase {
    private let screen = FoundService(way: .vnc, name: "miku", host: "miku.local", addrs: ["192.168.1.9", "fe80::1%en0"], port: 5900)
    private let shell = FoundService(way: .ssh, name: "miku", host: "miku.local", addrs: ["192.168.1.9"], port: 22)

    func testRouteUsesP2PWhileSignalingStaysOnRelay() {
        var s = ConnectionState()
        s.phase = .connected
        s.endpoint = "100.64.0.2:24946"
        s.route = "tailnet"
        s.tailnetPath = "derp"
        XCTAssertEqual(s.routeLabel(), "Tailscale 中继")
        XCTAssertTrue(s.throughRelay)
        s.p2p = true
        XCTAssertEqual(s.routeLabel(), "P2P 直连")
        XCTAssertEqual(s.routeLabel(short: true), "P2P")
        XCTAssertFalse(s.throughRelay)
        s.tailnetPath = "direct"
        XCTAssertEqual(s.routeLabel(), "P2P 直连")
        s.p2p = false
        XCTAssertEqual(s.routeLabel(), "Tailscale")
        s.route = ""
        XCTAssertEqual(s.routeLabel(), "Tailscale")
        s.route = "relay"
        XCTAssertEqual(s.routeLabel(), "跨网中继")
        XCTAssertTrue(s.throughRelay)
        s.p2p = true
        XCTAssertEqual(s.routeLabel(), "P2P 直连")
    }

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

    func testComputerAndServerBadgesMatch() {
        typealias Badge = ScreenThumb.Badge
        XCTAssertEqual(Badge.computer(.lan).text, say("局域网", "Local network"))
        let online = say("在线", "Online")
        XCTAssertEqual(Badge.computer(.tailscale).text, online)
        XCTAssertEqual(Computer.Reach.tailscale.text, online)
        XCTAssertEqual(Badge.server(.online, route: .tailscale).text, online)
        XCTAssertEqual(Badge.server(.online, route: .tailscale).color, .green)
        XCTAssertEqual(Badge.server(.online, route: .lan).text, ServerRoute.lan.label)
        XCTAssertEqual(Badge.server(.online, route: .remote).text, online)
        XCTAssertEqual(Badge.computer(.looking).text, say("查找中", "Searching"))
        XCTAssertEqual(Badge.computer(.looking).color, .orange)
        XCTAssertEqual(Badge.computer(.offline).text, say("离线", "Offline"))
        XCTAssertEqual(Badge.computer(.offline).color, .gray)
        for route in ServerRoute.allCases {
            XCTAssertEqual(Badge.server(.looking, route: route).text, Badge.computer(.looking).text)
            XCTAssertEqual(Badge.server(.offline, route: route).text, Badge.computer(.offline).text)
        }
        XCTAssertEqual(Badge.server(.unknown, route: .tailscale).text, "Tailscale")
        XCTAssertEqual(Badge.server(.unknown, route: .tailscale).color, .blue)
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

    func testBonjourPrioritizesSameSubnetPhysicalIPv4() {
        let local: [[UInt8]] = [[192, 168, 31, 42]]
        let ordered = BonjourBrowser.prioritizeAddrs([
            "198.18.0.1",
            "100.88.1.2",
            "172.25.160.1",
            "169.254.9.10",
            "127.0.0.1",
            "10.0.0.8",
            "192.168.31.99",
        ], localV4s: local)
        XCTAssertEqual(ordered, ["192.168.31.99", "10.0.0.8", "172.25.160.1", "100.88.1.2"])
    }
}
