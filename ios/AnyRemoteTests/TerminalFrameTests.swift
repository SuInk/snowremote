import SwiftTerm
import XCTest
@testable import AnyRemote

final class TerminalFrameTests: XCTestCase {
    /// 40 lines of 10, of which the keyboard leaves 200 in sight.
    private func up(_ now: CGFloat, row: Int, shown: CGFloat = 200) -> CGFloat {
        TerminalFrame.up(from: now, row: row, line: 10, height: 400, shown: shown)
    }

    func testMovesOnlyAsFarAsTheLineTypedInNeeds() {
        XCTAssertEqual(up(0, row: 3), 0) // a few lines at the top: nothing is hidden
        XCTAssertEqual(up(0, row: 30), 140) // with three lines below it
        XCTAssertEqual(up(0, row: 39), 200) // the last line: no further than the terminal goes
        XCTAssertEqual(up(140, row: 25), 140) // still in sight: it stays
        XCTAssertEqual(up(140, row: 5), 50) // back up
        XCTAssertEqual(up(140, row: 30, shown: 400), 0) // the keyboard is gone
    }

    @MainActor func testKeepsItsSizeWhileTheKeyboardIsUp() {
        let tv = TerminalView.anyRemote(delegate: Quiet())
        let f = TerminalFrame(tv)
        f.frame = CGRect(x: 0, y: 0, width: 390, height: 600)
        f.layoutIfNeeded()
        let rows = tv.getTerminal().rows
        f.hold = true
        f.frame.size.height = 300
        f.layoutIfNeeded()
        XCTAssertEqual(tv.getTerminal().rows, rows)
        XCTAssertEqual(tv.frame.height, 600)
        f.hold = false
        f.frame.size.height = 500 // really smaller now
        f.layoutIfNeeded()
        let settled = expectation(description: "settled")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.5) { settled.fulfill() }
        wait(for: [settled])
        f.layoutIfNeeded() // it is in no window, which would do this
        XCTAssertEqual(tv.frame.height, 500)
        XCTAssertLessThan(tv.getTerminal().rows, rows)
    }
}

/// Takes what a terminal tells and does nothing with it.
private final class Quiet: TerminalViewDelegate {
    func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) {}
    func setTerminalTitle(source: TerminalView, title: String) {}
    func hostCurrentDirectoryUpdate(source: TerminalView, directory: String?) {}
    func send(source: TerminalView, data: ArraySlice<UInt8>) {}
    func scrolled(source: TerminalView, position: Double) {}
    func requestOpenLink(source: TerminalView, link: String, params: [String: String]) {}
    func bell(source: TerminalView) {}
    func clipboardCopy(source: TerminalView, content: Data) {}
    func iTermContent(source: TerminalView, content: ArraySlice<UInt8>) {}
    func rangeChanged(source: TerminalView, startY: Int, endY: Int) {}
}
