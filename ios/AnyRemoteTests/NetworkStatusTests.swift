import XCTest
@testable import AnyRemote

final class NetworkStatusTests: XCTestCase {
    private func stats(_ json: String) throws -> StreamStats { try JSONDecoder().decode(StreamStats.self, from: Data(json.utf8)) }

    func testPanelStaysInsideThePane() {
        let panel = CGSize(width: 80, height: 80)
        let portrait = NetworkPanelPosition(pane: CGSize(width: 280, height: 480), panel: panel)
        let landscape = NetworkPanelPosition(pane: CGSize(width: 480, height: 280), panel: panel)
        XCTAssertEqual(portrait.offset(x: 0.5, y: 0.75, drag: .zero), CGSize(width: 100, height: 300))
        XCTAssertEqual(landscape.offset(x: 0.5, y: 0.75, drag: .zero), CGSize(width: 200, height: 150))
        XCTAssertEqual(landscape.offset(x: 0.5, y: 0.75, drag: CGSize(width: -500, height: 500)), CGSize(width: 0, height: 200))
        XCTAssertEqual(NetworkPanelPosition(pane: .zero, panel: panel).offset(x: 1, y: 1, drag: panel), .zero)
    }

    func testDockOnlyWhenDraggedTowardAnEdge() {
        let position = NetworkPanelPosition(pane: CGSize(width: 280, height: 480), panel: CGSize(width: 80, height: 80))
        func dock(_ dx: CGFloat, _ dy: CGFloat) -> NetworkPanelEdge {
            let drag = CGSize(width: dx, height: dy)
            return position.edge(end: position.offset(x: 0.5, y: 0.5, drag: drag), drag: drag)
        }
        XCTAssertEqual(dock(-92, 0), .left)
        XCTAssertEqual(dock(120, 0), .right)
        XCTAssertEqual(dock(0, -200), .top)
        XCTAssertEqual(dock(0, 192), .bottom)
        XCTAssertEqual(dock(-91, 0), .none)
        XCTAssertEqual(dock(110, -210), .top)
        XCTAssertEqual(dock(-300, 210), .left)
        XCTAssertEqual(position.edge(end: CGSize(width: 0, height: 150), drag: CGSize(width: 0, height: 50)), .none)
        XCTAssertEqual(NetworkPanelPosition(pane: .zero, panel: .zero).edge(end: .zero, drag: position.travel), .none)
    }

    func testEdgeHandleFitsAfterRotation() {
        let pane = CGSize(width: 480, height: 280)
        let right = NetworkPanelPosition(pane: pane, panel: NetworkPanelEdge.right.handleSize)
        XCTAssertEqual(right.offset(x: 1, y: 0.5, drag: .zero), CGSize(width: 448, height: 116))
        let bottom = NetworkPanelPosition(pane: pane, panel: NetworkPanelEdge.bottom.handleSize)
        XCTAssertEqual(bottom.offset(x: 0.5, y: 1, drag: .zero), CGSize(width: 216, height: 248))
    }

    func testSwipeInwardPullsOutEdgeStrip() {
        XCTAssertTrue(NetworkPanelEdge.left.swipedIn(CGSize(width: 18, height: 0)))
        XCTAssertFalse(NetworkPanelEdge.left.swipedIn(CGSize(width: 17, height: 0)))
        XCTAssertFalse(NetworkPanelEdge.left.swipedIn(CGSize(width: -24, height: 0)))
        XCTAssertFalse(NetworkPanelEdge.left.swipedIn(CGSize(width: 20, height: 25)))
        XCTAssertTrue(NetworkPanelEdge.right.swipedIn(CGSize(width: -18, height: 5)))
        XCTAssertTrue(NetworkPanelEdge.top.swipedIn(CGSize(width: 5, height: 18)))
        XCTAssertTrue(NetworkPanelEdge.bottom.swipedIn(CGSize(width: 0, height: -18)))
        XCTAssertEqual(NetworkPanelEdge.left.inwardOffset(CGSize(width: 20, height: 30)), CGSize(width: 20, height: 0))
        XCTAssertEqual(NetworkPanelEdge.left.inwardOffset(CGSize(width: -20, height: 0)), .zero)
        XCTAssertEqual(NetworkPanelEdge.right.inwardOffset(CGSize(width: -80, height: 0)), CGSize(width: -24, height: 0))
    }

    func testIdleDimsPanelAndHandleUntilAlertOrDrag() {
        XCTAssertEqual(networkPanelOpacity(idle: true, dragging: false, docked: false, worst: .fine), 0.38)
        XCTAssertEqual(networkPanelOpacity(idle: true, dragging: false, docked: true, worst: .fine), 0.45)
        XCTAssertEqual(networkPanelOpacity(idle: false, dragging: false, docked: false, worst: .fine), 0.82)
        XCTAssertEqual(networkPanelOpacity(idle: true, dragging: true, docked: false, worst: .fine), 1.0)
        XCTAssertEqual(networkPanelOpacity(idle: true, dragging: false, docked: false, worst: .slow), 0.85)
        XCTAssertEqual(networkPanelOpacity(idle: true, dragging: false, docked: true, worst: .bad), 1.0)
    }

    func testWebRTCChannel() throws {
        let st = try stats(#"{"fps":5,"kb_per_frame":1,"delivery_ms":0,"width":0,"height":0,"direct":true,"via":"webrtc","route":"direct"}"#)
        let n = NetworkStatus(stats: st, clientVersion: "", clientSystem: "")
        XCTAssertEqual(n.short.first?.value, "UDP P2P 直连")
    }

    func testAllTheNumbers() throws {
        let st = try stats(#"{"fps":17,"kb_per_frame":9.8,"delivery_ms":30,"frame_ms":22,"recv_fps":17.2,"recv_kbps":166,"width":1920,"height":1080,"direct":false,"via":"tailnet-udp","media_rtt_ms":23,"loss_pct":6.24,"codec":"hevc","encoder":"hardware","encoder_is":"VideoToolbox","capture":"ScreenCaptureKit","app_version":"0.2.6","system":"macOS 15.1 (arm64)","client_ip":"100.64.0.8","host_ip":"100.64.0.9","route":"tailnet-relay","sealed":true}"#)
        let n = NetworkStatus(stats: st, rttMs: 349, decodeMs: 4, hardwareDecoding: true, clientVersion: "0.2.6", clientSystem: "iOS 26")
        let rows = n.groups.flatMap { $0 }
        XCTAssertEqual(rows.map { "\($0.name)=\($0.value)" }, [
            "网络延时=23 ms", "WebSocket 延时=349 ms", "帧延时=26 ms", "帧率=17 fps", "带宽占用=1.3 Mbps", "丢包率=6.2%",
            "加密通道=UDP Tailscale 中继", "被控端 IP=100.64.0.9", "控制端 IP=100.64.0.8", "被控端版本=0.2.6", "被控端系统=macOS 15.1 (arm64)",
            "客户端版本=0.2.6", "客户端系统=iOS 26", "编解码器=硬编/硬解", "编码器=VideoToolbox", "编码模式=H265", "采集方式=ScreenCaptureKit", "分辨率=1920×1080",
        ])
        XCTAssertEqual(rows.filter { $0.level == .bad }.map(\.name), ["丢包率"])
        XCTAssertEqual(n.slow.map(\.value), ["丢包 6.2%"])
        XCTAssertEqual(n.short.map(\.value), ["UDP Tailscale 中继", "H265", "17 fps", "1.3 Mbps", "网络 23 ms", "画面 26 ms", "丢包 6.2%"])
    }

    func testShortShowsCodecAndMetricFlags() throws {
        let st = try stats(#"{"fps":60,"kb_per_frame":10,"delivery_ms":15,"width":1920,"height":1080,"direct":true,"via":"webrtc","route":"direct","media_rtt_ms":18,"loss_pct":0,"codec":"hevc444"}"#)
        let n = NetworkStatus(stats: st, clientVersion: "", clientSystem: "")
        let byName = Dictionary(uniqueKeysWithValues: n.short.map { ($0.name, $0) })
        XCTAssertEqual(byName["编码方式"]?.value, "H265 4:4:4")
        XCTAssertEqual(byName["编码方式"]?.metric, false)
        XCTAssertEqual(byName["网络延时"]?.metric, true)
        XCTAssertEqual(byName["丢包率"]?.metric, true)
    }

    /// An older computer tells less: what isn't known isn't there.
    func testOlderComputer() throws {
        let st = try stats(#"{"fps":5,"kb_per_frame":1,"delivery_ms":0,"width":0,"height":0,"direct":false,"via":"websocket","route":"direct"}"#)
        let n = NetworkStatus(stats: st, still: true, clientVersion: "", clientSystem: "")
        XCTAssertEqual(n.groups.flatMap { $0 }.map { "\($0.name)=\($0.value)" },
                       ["帧率=静止", "带宽占用=0.0 Mbps", "丢包率=TCP 不统计", "加密通道=TCP 直连（未加密）"])
    }

    func testInputToFrameIncludesDecode() throws {
        let st = try stats(#"{"fps":30,"kb_per_frame":1,"delivery_ms":45,"frame_ms":25,"response_ms":68,"width":640,"height":480,"direct":true}"#)
        let n = NetworkStatus(stats: st, decodeMs: 4, clientVersion: "", clientSystem: "")
        XCTAssertTrue(n.short.contains { $0.value == "操作约 72 ms" })
        XCTAssertFalse(n.short.contains { $0.name == "帧延时" })
        XCTAssertTrue(n.groups.flatMap { $0 }.contains { $0.value == "29 ms" })
    }

    func testControlIsOnlyInDetailsOnDirectVideo() throws {
        var st = try stats(#"{"fps":10,"kb_per_frame":1,"delivery_ms":30,"width":0,"height":0,"direct":true,"via":"webrtc"}"#)
        func status() -> NetworkStatus { NetworkStatus(stats: st, rttMs: 349, clientVersion: "", clientSystem: "") }
        XCTAssertFalse(status().short.contains { $0.name == "网络延时" })
        XCTAssertTrue(status().groups.flatMap { $0 }.contains { $0.name == "WebSocket 延时" && $0.value == "349 ms" })
        st.mediaRTTMs = 28
        XCTAssertEqual(status().worst, .fine)
        XCTAssertTrue(status().short.contains { $0.value == "网络 28 ms" })
        st.via = "websocket"
        XCTAssertEqual(status().slow.map(\.value), ["网络 349 ms"])
    }

    func testYellowThenRed() throws {
        let st = try stats(#"{"fps":5,"kb_per_frame":1,"delivery_ms":0,"width":0,"height":0,"direct":false,"via":"websocket"}"#)
        func level(_ ms: Int) -> NetworkStatus.Level? { NetworkStatus(stats: st, rttMs: ms, clientVersion: "", clientSystem: "").short.last?.level }
        XCTAssertEqual(level(150), .fine)
        XCTAssertEqual(level(151), .slow)
        XCTAssertEqual(level(300), .slow)
        XCTAssertEqual(level(301), .bad)
    }

    func testSlowNumbersComeAndGoByThemselves() {
        var n = SlowNotice()
        let t = Date()
        func see(_ slow: Bool, _ s: Double) -> Bool { n.see(slow ? .slow : .fine, at: t.addingTimeInterval(s)); return n.shown }
        XCTAssertFalse(see(true, 0))
        XCTAssertFalse(see(false, 1)) // only a hitch
        XCTAssertFalse(see(true, 2))
        XCTAssertFalse(see(true, 3))
        XCTAssertTrue(see(true, 4))
        XCTAssertTrue(see(false, 5))
        XCTAssertTrue(see(true, 7)) // slow again: it stays
        XCTAssertTrue(see(false, 8))
        XCTAssertFalse(see(false, 12))
    }

    func testSlowNumbersDisappearUntilWorse() {
        var n = SlowNotice()
        let t = Date()
        func see(_ l: NetworkStatus.Level, _ s: Double) -> String {
            n.see(l, at: t.addingTimeInterval(s))
            return n.told ? "numbers" : ""
        }
        XCTAssertEqual(see(.slow, 0), "")
        XCTAssertEqual(see(.slow, 2), "numbers")
        XCTAssertEqual(see(.slow, 4), "numbers")
        XCTAssertEqual(see(.slow, 5), "")
        XCTAssertEqual(see(.bad, 6), "numbers") // worse: said again
        XCTAssertEqual(see(.bad, 9), "")
        XCTAssertEqual(see(.slow, 10), "")
        XCTAssertEqual(see(.bad, 11), "") // as bad as it was: not again
        XCTAssertEqual(see(.fine, 12), "")
        XCTAssertEqual(see(.fine, 16), "")
        XCTAssertEqual(see(.slow, 17), "")
        XCTAssertEqual(see(.slow, 19), "numbers") // slow anew
    }
}
