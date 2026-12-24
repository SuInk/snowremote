import XCTest
@testable import AnyRemote

// The same cases as the Android app's StreamBarTest.kt.
final class StreamBarTests: XCTestCase {
    func testNeverEditedIsTheRowAsItComes() {
        let l = StreamBarLayout(saved: "")
        XCTAssertEqual(l, .standard)
        XCTAssertEqual(l.visible, [.apps, .display, .files, .skydive, .voice, .keyboard]) // and 返回
        XCTAssertEqual(l.saved, "")
    }

    func testAnEditedRowComesBackAsItWas() {
        var l = StreamBarLayout.standard
        l.show(.paste)
        l.move(.paste, by: -1)
        l.hide(.apps)
        let again = StreamBarLayout(saved: l.saved)
        XCTAssertEqual(again, l)
        XCTAssertEqual(again.visible, [.display, .files, .skydive, .voice, .paste, .keyboard])
        XCTAssertEqual(again.hiddenItems.first, .apps)
    }

    func testMovesPastHiddenOnesAndStopsAtTheEnds() {
        var l = StreamBarLayout.standard
        l.move(.files, by: -1) // over 鼠标, 快捷键 and 分屏
        XCTAssertEqual(Array(l.visible.prefix(3)), [.apps, .files, .display])
        l.move(.apps, by: -1)
        XCTAssertEqual(l.visible.first, .apps)
        l.move(.keyboard, by: 1)
        XCTAssertEqual(l.visible.last, .keyboard)
    }

    func testAHiddenOneComesBackToItsPlace() {
        var l = StreamBarLayout.standard
        l.hide(.files)
        l.show(.files)
        XCTAssertEqual(l, .standard)
        XCTAssertEqual(l.saved, "") // as it comes again: nothing kept
    }

    func testAButtonAddedToTheAppComesAfterTheOneItFollows() {
        // Saved by an app without 说话 and 粘贴.
        let l = StreamBarLayout(saved: "files,keyboard,-apps,display,mouse,keys,split")
        XCTAssertEqual(l.visible, [.files, .skydive, .voice, .keyboard, .display, .mouse, .keys, .split]) // an edited row stays
        XCTAssertTrue(l.hidden.contains(.paste)) // one that starts hidden is there to add
        XCTAssertEqual(Set(l.order), Set(StreamBarItem.allCases))
    }

    func testUnknownAndRepeatedOnesAreLeftOut() {
        let l = StreamBarLayout(saved: "keyboard,actions,-keyboard,apps,-laser")
        XCTAssertEqual(l.order.count, StreamBarItem.allCases.count)
        XCTAssertEqual(Set(l.order), Set(StreamBarItem.allCases))
        XCTAssertEqual(l.hidden, StreamBarLayout.standard.hidden)
    }

    func testArrangeTakesOnlyTheShownButtons() {
        var l = StreamBarLayout.standard
        l.arrange([.keyboard, .apps])
        XCTAssertEqual(l, .standard)
    }

    func testDisplayIsEditedTheSameWay() {
        var l = DisplayLayout(saved: "")
        XCTAssertEqual(l.hiddenItems, [])
        l.move(.sound, by: -1)
        l.hide(.columns)
        let again = DisplayLayout(saved: l.saved)
        XCTAssertEqual(again, l)
        XCTAssertEqual(Array(again.visible.suffix(6)), [.sound, .quality, .privacy, .network, .home, .share])
        XCTAssertEqual(again.hiddenItems, [.columns])
        again.visible.forEach { l.hide($0) }
        XCTAssertEqual(DisplayLayout(saved: l.saved).visible, []) // 编辑 is there all the same
    }

    func testDisplayComesSortedByKind() {
        let kinds = DisplayLayout.standard.order.map(\.kind)
        XCTAssertEqual(zip(kinds, kinds.dropFirst()).filter { $0 != $1 }.count, 3) // each kind in one piece
        XCTAssertEqual(Set(DisplayItem.allCases.compactMap(\.mode)), Set(PortraitMode.allCases)) // none missed
    }

    func testTheTwoAreKeptApart() {
        XCTAssertNotEqual(StreamBarLayout.key, DisplayLayout.key)
        XCTAssertNotEqual(StreamBarLayout.key, "streamBar") // 0.2.3's, a row with other buttons
    }

    func testBigButtonsShareTheLinesEvenly() {
        XCTAssertEqual(BigBar.columns(9, width: 344), 5) // 5 and 4
        XCTAssertEqual(BigBar.columns(9, width: 377), 5)
        XCTAssertEqual(BigBar.columns(4, width: 377), 4) // all in one
        XCTAssertEqual(BigBar.columns(7, width: 377), 4) // 4 and 3, not 6 and 1
        XCTAssertEqual(BigBar.columns(6, width: 344), 6) // as the row comes: one line
        XCTAssertEqual(BigBar.columns(6, width: 347), 6)
        XCTAssertEqual(BigBar.columns(12, width: 344), 6)
        XCTAssertEqual(BigBar.columns(13, width: 344), 5) // three lines
        XCTAssertEqual(BigBar.columns(3, width: 20), 1)
        XCTAssertEqual(BigBar.columns(9, width: 800), 9)
        XCTAssertEqual(BigBar.height(9, width: 377), 2 * BigBar.line)
        XCTAssertEqual(BigBar.height(4, width: 377), BigBar.line)
    }

    func testWindowsPageIsNeverEmptyWithAppsOpen() {
        let open = ["qq", "chrome", "xcode"]
        XCTAssertEqual(PinnedApps.shown(open: open, added: []), Set(open)) // none added: all
        XCTAssertEqual(PinnedApps.shown(open: open, added: ["qq", "word"]), ["qq"])
        XCTAssertEqual(PinnedApps.shown(open: open, added: ["word"]), Set(open)) // the added one is closed
        XCTAssertEqual(PinnedApps.shown(open: [], added: ["word"]), [])
    }
}
