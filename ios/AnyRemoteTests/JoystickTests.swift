import XCTest
@testable import AnyRemote

/// The same cases as the Android app's JoystickTest.kt.
final class JoystickTests: XCTestCase {
    func testControlModeMigratesLegacyPointerPreference() {
        let suite = "JoystickTests.\(UUID().uuidString)"
        let d = UserDefaults(suiteName: suite)!
        defer { d.removePersistentDomain(forName: suite) }

        XCTAssertEqual(ControlMode.loadDesktop(from: d), .mouse)
        d.set(false, forKey: "desktopPointer")
        XCTAssertEqual(ControlMode.loadDesktop(from: d), .touch)

        ControlMode.joystick.saveDesktop(to: d)
        XCTAssertEqual(ControlMode.loadDesktop(from: d), .joystick)
        XCTAssertFalse(d.bool(forKey: "desktopPointer"))

        ControlMode.mouse.saveDesktop(to: d)
        XCTAssertEqual(ControlMode.loadDesktop(from: d), .mouse)
        XCTAssertTrue(d.bool(forKey: "desktopPointer"))

        XCTAssertEqual(ControlMode.loadRemoteDesktop(from: d), .touch)
        ControlMode.joystick.saveRemoteDesktop(to: d)
        XCTAssertEqual(ControlMode.loadRemoteDesktop(from: d), .joystick)
    }

    func testDualAndSingleStickLayoutCapabilities() {
        XCTAssertTrue(JoystickAction.dual.hasLeftStick)
        XCTAssertTrue(JoystickAction.dual.hasRightStick)
        XCTAssertFalse(JoystickAction.dual.usesTrackpadScreen)

        XCTAssertFalse(JoystickAction.mouse.hasLeftStick)
        XCTAssertTrue(JoystickAction.mouse.hasRightStick)
        XCTAssertFalse(JoystickAction.mouse.usesTrackpadScreen)

        XCTAssertTrue(JoystickAction.wasd.hasLeftStick)
        XCTAssertFalse(JoystickAction.wasd.hasRightStick)
        XCTAssertTrue(JoystickAction.wasd.usesTrackpadScreen)

        XCTAssertTrue(JoystickAction.arrows.hasLeftStick)
        XCTAssertFalse(JoystickAction.arrows.hasRightStick)
        XCTAssertTrue(JoystickAction.arrows.usesTrackpadScreen)
    }

    func testDeflectionAndFreeOriginClampWithinRadius() {
        XCTAssertEqual(JoystickMath.deflection(dx: 0, dy: 0, maxTravel: 32), .zero)
        let half = JoystickMath.deflection(dx: 16, dy: 0, maxTravel: 32)
        XCTAssertEqual(half.x, 0.5, accuracy: 0.001)
        XCTAssertEqual(half.y, 0, accuracy: 0.001)

        let far = JoystickMath.deflection(dx: 90, dy: 120, maxTravel: 32)
        XCTAssertEqual(hypot(far.x, far.y), 1.0, accuracy: 0.001)
        XCTAssertEqual(far.x, 0.6, accuracy: 0.001)
        XCTAssertEqual(far.y, 0.8, accuracy: 0.001)

        let shift = JoystickMath.clampOriginOffset(dx: 30, dy: 40, maxShift: 15)
        XCTAssertEqual(hypot(shift.width, shift.height), 15, accuracy: 0.001)
    }

    func testCursorStepHonorsDeadzoneAspectSpeedAndZoom() {
        let start = CGPoint(x: 0.5, y: 0.5)
        // Inside deadzone: cursor stays still.
        XCTAssertEqual(
            JoystickMath.stepCursor(start, deflection: CGPoint(x: 0.05, y: -0.05), dt: 0.05),
            start
        )

        // 45° push on 16:9 desktop moves equal pixel distance in X and Y (dx * 16 == dy * 9).
        let aspect: CGFloat = 16.0 / 9.0
        let diag = CGPoint(x: 0.7, y: 0.7)
        let moved = JoystickMath.stepCursor(start, deflection: diag, dt: 0.05, aspect: aspect)
        let pxX = (moved.x - start.x) * 1920
        let pxY = (moved.y - start.y) * 1080
        XCTAssertGreaterThan(pxX, 0)
        XCTAssertEqual(pxX, pxY, accuracy: 0.05)

        // Zooming in slows cursor step proportionally; fast speed accelerates it.
        let zoomed = JoystickMath.stepCursor(start, deflection: CGPoint(x: 1, y: 0), dt: 0.05, zoom: 2)
        let normal = JoystickMath.stepCursor(start, deflection: CGPoint(x: 1, y: 0), dt: 0.05, zoom: 1)
        let fast = JoystickMath.stepCursor(start, deflection: CGPoint(x: 1, y: 0), dt: 0.05, speed: JoystickSpeed.fast.multiplier)
        XCTAssertEqual((zoomed.x - start.x) * 2, normal.x - start.x, accuracy: 0.0005)
        XCTAssertGreaterThan(fast.x - start.x, normal.x - start.x)

        // Clamped to [0, 1].
        let edge = JoystickMath.stepCursor(CGPoint(x: 0.99, y: 0.01), deflection: CGPoint(x: 1, y: -1), dt: 0.1)
        XCTAssertEqual(edge.x, 1)
        XCTAssertEqual(edge.y, 0)
    }

    func testEightWayKeysWithHysteresisAndCleanRelease() {
        var keys = JoystickKeys()

        // Below engage threshold: nothing pressed.
        let idle = keys.update(deflection: CGPoint(x: 0, y: -0.15), action: .wasd)
        XCTAssertEqual(idle.down, [])
        XCTAssertEqual(idle.up, [])

        // Straight up -> W.
        let up = keys.update(deflection: CGPoint(x: 0, y: -0.8), action: .wasd)
        XCTAssertEqual(up.down, ["w"])
        XCTAssertEqual(up.up, [])
        XCTAssertEqual(keys.held, ["w"])

        // Diagonal up-right -> adds D while keeping W held.
        let upRight = keys.update(deflection: CGPoint(x: 0.65, y: -0.65), action: .wasd)
        XCTAssertEqual(upRight.down, ["d"])
        XCTAssertEqual(upRight.up, [])
        XCTAssertEqual(keys.held, ["w", "d"])

        // Slight wobble inside angular hysteresis stays on W+D without chattering.
        let steady = keys.update(deflection: CGPoint(x: 0.36, y: -0.90), action: .wasd)
        XCTAssertEqual(steady.down, [])
        XCTAssertEqual(steady.up, [])
        XCTAssertEqual(keys.held, ["w", "d"])

        // Radial hysteresis keeps keys held at r = 0.20 (>= releaseRadius 0.16).
        let softHold = keys.update(deflection: CGPoint(x: 0, y: -0.20), action: .wasd)
        XCTAssertEqual(softHold.up, ["d"])
        XCTAssertEqual(keys.held, ["w"])

        // Switching mode to Arrows releases W and presses Up.
        let arrows = keys.update(deflection: CGPoint(x: 0, y: -0.8), action: .arrows)
        XCTAssertEqual(arrows.up, ["w"])
        XCTAssertEqual(arrows.down, ["up"])
        XCTAssertEqual(keys.held, ["up"])

        // Release all clears everything.
        XCTAssertEqual(keys.releaseAll(), ["up"])
        XCTAssertEqual(keys.held, [])
        XCTAssertEqual(keys.releaseAll(), [])
    }

    func testClampedCenterKeepsOverlayInsideMargins() {
        let area = CGSize(width: 400, height: 700)
        let widget = CGSize(width: 140, height: 170)
        let topLeft = JoystickMath.clampedCenter(normalized: CGPoint(x: -1, y: -1), area: area, widgetSize: widget, margin: 10)
        XCTAssertEqual(topLeft.x, 80)
        XCTAssertEqual(topLeft.y, 95)

        let bottomRight = JoystickMath.clampedCenter(normalized: CGPoint(x: 2, y: 2), area: area, widgetSize: widget, margin: 10)
        XCTAssertEqual(bottomRight.x, 320)
        XCTAssertEqual(bottomRight.y, 605)
    }
}
