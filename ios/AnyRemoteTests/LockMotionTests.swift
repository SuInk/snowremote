import XCTest
@testable import AnyRemote

final class LockMotionTests: XCTestCase {
    func testShakeSettles() {
        XCTAssertEqual(LockMotion.shakeOffset(0), 0)
        XCTAssertEqual(LockMotion.shakeOffset(LockMotion.shake), 0)
        XCTAssertEqual(LockMotion.shakeOffset(-1), 0)
        let most = stride(from: 0, to: LockMotion.shake, by: 0.001).map { abs(LockMotion.shakeOffset($0)) }.max() ?? 0
        XCTAssertGreaterThan(most, 6)
        XCTAssertLessThanOrEqual(most, 12)
    }

    func testBreathes() {
        XCTAssertEqual(LockMotion.breathOpacity(0), 1, accuracy: 0.001)
        XCTAssertEqual(LockMotion.breathOpacity(LockMotion.breath), LockMotion.dimmed, accuracy: 0.001)
        XCTAssertEqual(LockMotion.breathOpacity(LockMotion.breath * 2), 1, accuracy: 0.001)
    }

    func testOpensOnlyOnceTheComputerSaysSo() throws {
        func host(_ locked: Bool) throws -> HostInfo {
            try JSONDecoder().decode(HostInfo.self, from: Data(#"{"host_id":"a","screen_locked":\#(locked)}"#.utf8))
        }
        let working = try JSONDecoder().decode(UnlockStatus.self, from: Data(#"{"phase":"working"}"#.utf8))
        XCTAssertEqual(LockPhase(host: nil, status: nil), .locked)
        XCTAssertEqual(LockPhase(host: try host(true), status: nil), .locked)
        XCTAssertEqual(LockPhase(host: try host(true), status: working), .working)
        XCTAssertEqual(LockPhase(host: try host(false), status: working), .opened)
        let done = try JSONDecoder().decode(UnlockStatus.self, from: Data(#"{"phase":"done"}"#.utf8))
        XCTAssertEqual(LockPhase(host: try host(true), status: done), .opened) // its state comes a moment later
    }
}
