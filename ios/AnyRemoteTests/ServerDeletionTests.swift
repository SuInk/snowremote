import SwiftUI
import XCTest
@testable import AnyRemote

final class ServerDeletionTests: XCTestCase {
    private final class Rows: ObservableObject {
        @Published var hosts: [SSHHost] = []
        weak var screens: ServerScreens?
        var visibleID: String?
    }

    private struct Row: View {
        @EnvironmentObject var screens: ServerScreens
        let rows: Rows
        let host: SSHHost
        var body: some View {
            Text(host.displayTitle).onAppear {
                rows.screens = screens
                rows.visibleID = host.id
            }
        }
    }

    private struct Page: View {
        @ObservedObject var rows: Rows
        var body: some View {
            List(rows.hosts) { Row(rows: rows, host: $0) }
                .presentsServers()
        }
    }

    @MainActor func testConfirmationSurvivesReplacementBySameNamedRow() async throws {
        let rows = Rows()
        var target = SSHHost()
        target.id = "vnc1"
        target.kind = "vnc"
        target.name = "miku"
        rows.hosts = [target]
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let window = UIWindow(windowScene: scene)
        let controller = UIHostingController(rootView: Page(rows: rows))
        window.rootViewController = controller
        window.isHidden = false
        defer { window.isHidden = true }
        for _ in 0..<50 where rows.screens == nil { try await Task.sleep(for: .milliseconds(20)) }
        let screens = try XCTUnwrap(rows.screens)
        screens.deleting = target
        for _ in 0..<50 where controller.presentedViewController == nil { try await Task.sleep(for: .milliseconds(20)) }
        let alert = try XCTUnwrap(controller.presentedViewController as? UIAlertController)
        XCTAssertTrue(alert.title?.contains(target.name) == true)
        XCTAssertEqual(Set(alert.actions.compactMap(\.title)), ["取消", "删除"])
        var replacement = target
        replacement.id = "vnc2"
        rows.hosts = [replacement]
        for _ in 0..<100 where rows.visibleID != replacement.id || alert.isBeingPresented {
            try await Task.sleep(for: .milliseconds(20))
        }
        XCTAssertEqual(rows.visibleID, replacement.id)
        XCTAssertTrue(controller.presentedViewController === alert)
        XCTAssertFalse(alert.isBeingDismissed)
        XCTAssertEqual(screens.deleting?.id, target.id)
        screens.deleting = nil
        for _ in 0..<50 where controller.presentedViewController != nil { try await Task.sleep(for: .milliseconds(20)) }
        XCTAssertNil(controller.presentedViewController)
    }
}
