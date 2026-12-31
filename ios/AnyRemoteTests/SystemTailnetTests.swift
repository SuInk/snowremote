import XCTest
@testable import AnyRemote

final class SystemTailnetTests: XCTestCase {
    func testRememberedTailnetIsOnlyADiscoveryHint() throws {
        let decoder = JSONDecoder()
        let state = try decoder.decode(ConnectionState.self, from: Data(#"{"phase":"connected","tailnet_endpoint":"100.70.1.2:24946"}"#.utf8))
        let old = Data(#"{"hostID":"pc","name":"Mac","endpoints":"192.168.1.2:24946","lastConnected":1}"#.utf8)
        var pc = try decoder.decode(SavedComputer.self, from: old)
        XCTAssertEqual(pc.discoveryEndpoints, pc.endpoints)
        XCTAssertNil(pc.magicDNS)
        pc.magicDNS = "desk.home.ts.net"
        pc.tailnetEndpoint = state.tailnetEndpoint
        let saved = try decoder.decode(SavedComputer.self, from: JSONEncoder().encode(pc))
        XCTAssertEqual(saved.magicDNS, "desk.home.ts.net")
        XCTAssertEqual(saved.discoveryEndpoints, "192.168.1.2:24946,100.70.1.2:24946")
        XCTAssertEqual(saved.endpoints, "192.168.1.2:24946")
        pc.endpoints = saved.discoveryEndpoints
        XCTAssertEqual(pc.discoveryEndpoints, pc.endpoints)
    }

    func testMissingAddressExplainsSystemTailscale() {
        var state = ConnectionState()
        state.phase = .failed
        state.errorCode = "network"
        let missing = ConnectFailure(state, signedOut: false)
        let system = say("系统 Tailscale", "system Tailscale")
        XCTAssertTrue(missing.tip.contains(system))
        XCTAssertTrue(missing.offerManualAddress)
        state.endpoint = "192.168.1.2:24946"
        let known = ConnectFailure(state, signedOut: false)
        XCTAssertFalse(known.tip.contains(system))
        XCTAssertFalse(known.offerManualAddress)
        XCTAssertTrue(known.tip.contains(say("内置 Tailscale", "built-in Tailscale")))
    }
}
