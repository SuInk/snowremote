import XCTest
@testable import AnyRemote

final class LockMotionTests: XCTestCase {
    func testLockedMacWithoutDisplayExplainsMissingPermissions() throws {
        let payload = #"{"host":{"host_id":"a","hostname":"local-test-mac","os":"darwin","has_gui":true,"screen_locked":true,"screen_recording_granted":false,"accessibility_granted":false},"displays":[]}"#
        let snapshot = try JSONDecoder().decode(StateSnapshot.self, from: Data(payload.utf8))
        var host = snapshot.host
        XCTAssertTrue(snapshot.displays.isEmpty)
        for text in ["local-test-mac", "锁屏", "屏幕录制", "辅助功能"] { XCTAssertTrue(host.desktopUnavailable.contains(text)) }
        host.screenRecordingGranted = true
        XCTAssertFalse(host.desktopUnavailable.contains("屏幕录制"))
        host.accessibilityGranted = true
        XCTAssertNil(host.desktopPermissionHelp)
        XCTAssertTrue(host.desktopUnavailable.contains("解锁"))
        host.screenLocked = false
        XCTAssertTrue(host.desktopUnavailable.contains("显示器"))
    }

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

    @MainActor func testLockedDesktopWithoutDisplaysOpensLockStreamDirectly() {
        let model = AppModel()
        let conn = #"{"phase":"connected","route":"tailscale","host":{"host_id":"plan","hostname":"plan","os":"darwin","has_gui":true,"screen_recording_granted":true,"accessibility_granted":true,"screen_locked":true,"can_unlock":true}}"#
        let lockedSnap = #"{"host":{"host_id":"plan","hostname":"plan","os":"darwin","has_gui":true,"screen_recording_granted":true,"accessibility_granted":true,"screen_locked":true,"can_unlock":true},"displays":[]}"#
        let unlockedSnap = #"{"host":{"host_id":"plan","hostname":"plan","os":"darwin","has_gui":true,"screen_recording_granted":true,"accessibility_granted":true,"screen_locked":false,"can_unlock":true},"displays":[{"display_id":2147483649,"name":"Built-in","main":true}]}"#

        model.handle(kind: "state", data: Data(conn.utf8))
        model.retryDesktop()
        model.handle(kind: "snapshot", data: Data(lockedSnap.utf8))
        XCTAssertEqual(model.streaming, .pendingDesktop)
        XCTAssertNil(model.desktopIssue)

        model.handle(kind: "snapshot", data: Data(unlockedSnap.utf8))
        XCTAssertEqual(model.streaming?.id, 2147483649)
        XCTAssertFalse(model.streaming?.isPendingDesktop ?? true)
    }
}
