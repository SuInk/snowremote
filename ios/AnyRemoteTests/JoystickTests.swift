import XCTest
import SwiftUI
@testable import AnyRemote

/// The same cases as the Android app's JoystickTest.kt.
final class JoystickTests: XCTestCase {
    @MainActor func testDualStickPreferencesAreIndependent() {
        let suite = "JoystickTests.\(UUID().uuidString)"
        let d = UserDefaults(suiteName: suite)!
        defer { d.removePersistentDomain(forName: suite) }
        let left = DualStickSlot(left: true, landscape: true, store: d)
        let right = DualStickSlot(left: false, landscape: true, store: d)
        left.x = 0.55
        left.size = 0.8
        right.size = 1.2
        XCTAssertEqual(DualStickSlot(left: true, landscape: true, store: d).x, 0.55)
        XCTAssertEqual(DualStickSlot(left: true, landscape: false, store: d).x, 0.32)
        left.reset()
        XCTAssertEqual(left.x, 0.32)
        XCTAssertEqual(left.size, 1)
        XCTAssertEqual(right.size, 1.2)
        XCTAssertEqual(right.x, 0.68)
    }

    @MainActor func testDualStickFitsEachHalf() {
        let widget = CGSize(width: 144, height: 184)
        for area in [CGSize(width: 160, height: 500), CGSize(width: 340, height: 150)] {
            let scale = DualStickSlot.scale(1.2, in: area, widget: widget)
            XCTAssertLessThanOrEqual(widget.width * scale, area.width)
            XCTAssertLessThanOrEqual(widget.height * scale, area.height)
        }
    }

    @MainActor func testNativeLandscapeMorePanel() async throws {
        // Desktop streams carry the display flag in the high bit.
        let display = try JSONDecoder().decode(DisplayInfo.self, from: Data(#"{"display_id":2147483649}"#.utf8))
        let model = AppModel()
        let session = StreamSession(target: .desktop(display), model: model)
        XCTAssertTrue(session.target.isDesktop)
        let view = StreamWorkspace {
            Color.indigo
        } controls: {
            StreamControls(session: session, active: session, voice: VoiceInput(), voiceCardOpen: .constant(false),
                           mic: LiveMicrophone(), askMic: .constant(false), skydive: .constant(false),
                           typing: .constant(false), typingBump: .constant(0), panel: .constant(nil), status: "",
                           appLink: RemoteAppLink(hostID: "test", hostName: "Test", appID: "demo", appName: "Demo"),
                           homeScreenHelp: .constant(false), over: .more, below: nil, otherHost: nil,
                           openComputer: { _ in }, floating: false, onSplit: { _ in },
                           back: { BarIcon(symbol: "chevron.left") })
        }
        .environmentObject(model)
        .environment(\.verticalSizeClass, .compact)
        .environment(\.colorScheme, .dark)
        .frame(width: 852, height: 393)
        .background(Color.black)
        try await render(view, size: CGSize(width: 852, height: 393), name: "NativeMore")
    }

    @MainActor func testLandscapeWorkspaceRespectsSafeArea() async throws {
        let size = CGSize(width: 852, height: 393)
        for side in [true, false] {
            let picture = UIView()
            let toolbar = UIView()
            let content = StreamWorkspace(allowSidebar: side) {
                TestSurface(view: picture)
            } controls: {
                TestSurface(view: toolbar).frame(height: side ? nil : streamRowHeight)
            }
            .environment(\.verticalSizeClass, .compact)
            .safeAreaInset(edge: .leading, spacing: 0) { Color.black.frame(width: 59) }
            .safeAreaInset(edge: .trailing, spacing: 0) { Color.black.frame(width: 44) }
            .safeAreaInset(edge: .bottom, spacing: 0) { Color.black.frame(height: 21) }
            .frame(width: size.width, height: size.height)
            try await render(content, size: size, name: side ? "SafeSidebar" : "SafeBottomBar")
            let width = size.width - 59 - 44
            let height = size.height - 21
            XCTAssertEqual(picture.bounds.width, width - (side ? streamRowHeight + 12 : 0), accuracy: 1)
            XCTAssertEqual(picture.bounds.height, height - (side ? 0 : streamRowHeight), accuracy: 1)
            XCTAssertEqual(toolbar.bounds.width, side ? streamRowHeight + 12 : width, accuracy: 1)
            XCTAssertEqual(toolbar.bounds.height, side ? height : streamRowHeight, accuracy: 1)
        }
    }

    @MainActor func testToolbarUsesShortEdgeWhenRotated() async throws {
        for side in [true, false] {
            let size = side ? CGSize(width: 750, height: 360) : CGSize(width: 390, height: 740)
            let session = RemoteDesktopSession(host: SSHHost(), core: nil)
            let surface = UIView()
            surface.backgroundColor = .systemIndigo
            let content = StreamWorkspace {
                TestSurface(view: surface)
                    .overlay {
                        JoystickOverlay(turned: false, aspect: 1, cursor: { .zero }, onCursorMove: { _, _ in },
                            onLeftClick: {}, onRightClick: {}, onDragBegin: { _ in }, onDragEnd: { _ in },
                            onScroll: { _ in }, onKeyDown: { _, _ in }, onKeyUp: { _ in })
                    }
            } controls: {
                DesktopControls(session: session, typing: .constant(false), back: {})
            }
            .environment(\.verticalSizeClass, side ? .compact : .regular)
            .environment(\.horizontalSizeClass, .compact)
            .environment(\.colorScheme, .dark)
            .frame(width: size.width, height: size.height)
            .background(Color.black)
            try await render(content, size: size, name: side ? "Landscape" : "Portrait")
            XCTAssertEqual(surface.bounds.width, size.width - (side ? streamRowHeight + 12 : 0), accuracy: 1)
            XCTAssertEqual(surface.bounds.height, size.height - (side ? 0 : streamRowHeight + 12), accuracy: 1)
        }
    }

    @MainActor func testGameBoardInBothOrientations() async throws {
        let defaults = UserDefaults.standard
        let old = defaults.string(forKey: JoystickAction.key)
        defaults.set(JoystickAction.wasd.rawValue, forKey: JoystickAction.key)
        defer { defaults.set(old, forKey: JoystickAction.key) }
        for wide in [true, false] {
            let size = wide ? CGSize(width: 600, height: 320) : CGSize(width: 320, height: 520)
            let board = GameBoard(look: { _ in }, press: { _, _ in }, area: size, wide: wide,
                                  enabled: .constant(true)) {
                JoystickOverlay(turned: false, aspect: 1, cursor: { .zero }, onCursorMove: { _, _ in },
                    onLeftClick: {}, onRightClick: {}, onDragBegin: { _ in }, onDragEnd: { _ in },
                    onScroll: { _ in }, onKeyDown: { _, _ in }, onKeyUp: { _ in })
            }
            try await render(board.background(Color.indigo), size: size, name: wide ? "GameWide" : "GameTall")
        }
    }

    @MainActor private func render<V: View>(_ content: V, size: CGSize, name: String) async throws {
        let host = UIHostingController(rootView: content)
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let window = UIWindow(windowScene: scene)
        window.rootViewController = UIViewController()
        window.isHidden = false
        defer { window.isHidden = true }
        window.rootViewController?.addChild(host)
        host.safeAreaRegions = []
        host.view.frame = CGRect(origin: .zero, size: size)
        window.rootViewController?.view.addSubview(host.view)
        host.didMove(toParent: window.rootViewController)
        host.view.layoutIfNeeded()
        await Task.yield()
        let image = UIGraphicsImageRenderer(size: size).image { _ in
            host.view.drawHierarchy(in: host.view.bounds, afterScreenUpdates: true)
        }
        let attachment = XCTAttachment(image: image)
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }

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

    @MainActor func testTwoFingerScrollAtCursorInEveryJoystickLayout() {
        let view = RemoteScreenUIView(frame: CGRect(x: 0, y: 0, width: 400, height: 800))
        let cursor = CGPoint(x: 0.6, y: 0.4)
        view.cursor = cursor
        view.layoutIfNeeded()
        for action in JoystickAction.allCases {
            view.pointer = action.usesTrackpadScreen
            for zoom: CGFloat in [1, 2] {
                view.zoomForTesting(zoom)
                view.fingersDown(CGPoint(x: 100, y: 400), CGPoint(x: 200, y: 400))
                view.fingersMoved(CGPoint(x: 100, y: 380), CGPoint(x: 200, y: 380))
                XCTAssertEqual(view.twoScroll, cursor, action.rawValue)
            }
        }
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

    func testLandscapeSidebarFitsDefaultToolbarWithoutClipping() {
        // iPhone 15/16 Pro landscape safe height (393 - 21 = 372pt) with 6 default buttons + More + Back.
        XCTAssertFalse(SidebarLayout.scrolls(roomHeight: 372, itemCount: 6))
        XCTAssertEqual(SidebarLayout.slotHeight(roomHeight: 372, itemCount: 6), 44, accuracy: 0.1)

        // Smaller iPhone landscape safe height (375 - 21 = 354pt) still fits without overflowing.
        XCTAssertFalse(SidebarLayout.scrolls(roomHeight: 354, itemCount: 6))
        XCTAssertGreaterThanOrEqual(SidebarLayout.slotHeight(roomHeight: 354, itemCount: 6), SidebarLayout.minSlotHeight)

        // Customized toolbar with many extra items falls back to scrolling.
        XCTAssertTrue(SidebarLayout.scrolls(roomHeight: 372, itemCount: 9))
    }

    @MainActor func testVerticalListSnapsHorizontalOffsetAfterRotation() async throws {
        let model = AppModel()
        let announcements = AnnouncementsModel()
        let updates = AppStoreUpdates()
        let conn = #"{"phase":"connected","route":"tailscale","host":{"host_id":"plan","hostname":"plan","os":"darwin","has_gui":true,"screen_recording_granted":true,"accessibility_granted":true,"screen_locked":true,"can_unlock":true}}"#
        let unlock = #"{"phase":"working"}"#
        model.handle(kind: "state", data: Data(conn.utf8))
        model.handle(kind: "unlock", data: Data(unlock.utf8))
        let view = NavigationStack {
            ComputerList(embedded: true, title: "电脑")
        }
        .environmentObject(model)
        .environmentObject(announcements)
        .environmentObject(updates)
        .environment(\.colorScheme, .dark)
        let host = UIHostingController(rootView: view)
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let window = UIWindow(windowScene: scene)
        window.rootViewController = host
        window.frame = CGRect(origin: .zero, size: CGSize(width: 393, height: 852))
        window.isHidden = false
        defer { window.isHidden = true }
        host.view.layoutIfNeeded()
        try await Task.sleep(for: .milliseconds(250))

        func findScrollView(_ v: UIView) -> UIScrollView? {
            if let sv = v as? UIScrollView { return sv }
            for sub in v.subviews { if let found = findScrollView(sub) { return found } }
            return nil
        }
        let sv = try XCTUnwrap(findScrollView(host.view))
        sv.contentOffset.x = 60
        try await Task.sleep(for: .milliseconds(50))
        XCTAssertEqual(sv.contentOffset.x, -sv.adjustedContentInset.left, accuracy: 0.5)

        let image = UIGraphicsImageRenderer(size: CGSize(width: 393, height: 852)).image { _ in
            host.view.drawHierarchy(in: host.view.bounds, afterScreenUpdates: true)
        }
        let attachment = XCTAttachment(image: image)
        attachment.name = "ComputersListAfter"
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}


private struct TestSurface: UIViewRepresentable {
    let view: UIView
    func makeUIView(context: Context) -> UIView { view }
    func updateUIView(_ uiView: UIView, context: Context) {}
}
