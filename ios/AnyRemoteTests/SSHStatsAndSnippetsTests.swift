import XCTest
@testable import AnyRemote

final class SSHStatsAndSnippetsTests: XCTestCase {
    func testSSHStatsDecodingAndFormatting() throws {
        let json = """
        {"ok":true,"hostname":"edge-node","system":"Linux 6.8","usage":true,"uptime_s":90060,"cpu":34.6,"cores":8,"load1":0.35,"load5":0.28,"load15":0.21,"mem_used":2147483648,"mem_total":8589934592,"disk_used":10737418240,"disk_total":42949672960,"rx_rate":2048,"tx_rate":512}
        """
        let st = try JSONDecoder().decode(SSHStats.self, from: Data(json.utf8))
        XCTAssertTrue(st.hasLiveMetrics)
        XCTAssertEqual(st.hostname, "edge-node")
        XCTAssertEqual(st.cores, 8)
        XCTAssertEqual(st.cpuFraction ?? 0, 0.346, accuracy: 0.001)
        XCTAssertEqual(st.memFraction ?? 0, 0.25, accuracy: 0.001)
        XCTAssertEqual(st.diskFraction ?? 0, 0.25, accuracy: 0.001)
        XCTAssertEqual(SSHStats.formatBytes(2147483648), "2.0 GB")
        XCTAssertEqual(SSHStats.formatRate(512), "512 B/s")
        XCTAssertTrue(SSHStats.formatUptime(90060).contains("1"))

        let unsupported = try JSONDecoder().decode(SSHStats.self, from: Data(#"{"ok":true,"usage":false,"cpu":-1}"#.utf8))
        XCTAssertFalse(unsupported.hasLiveMetrics)
        XCTAssertNil(unsupported.cpuFraction)
    }

    func testSSHSnippetsAddAndRemove() {
        let defaults = SSHSnippets.decode("")
        XCTAssertFalse(defaults.isEmpty)

        let rawWithAdded = SSHSnippets.add(title: "查看服务日志", command: "journalctl -u app -f", in: "")
        let afterAdd = SSHSnippets.decode(rawWithAdded)
        XCTAssertEqual(afterAdd.count, defaults.count + 1)
        XCTAssertEqual(afterAdd.last?.title, "查看服务日志")
        XCTAssertEqual(afterAdd.last?.command, "journalctl -u app -f")

        if let id = afterAdd.last?.id {
            let rawAfterRemove = SSHSnippets.remove(id: id, in: rawWithAdded)
            XCTAssertEqual(SSHSnippets.decode(rawAfterRemove).count, defaults.count)
        }
    }
}
