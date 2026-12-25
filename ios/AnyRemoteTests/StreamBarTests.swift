import XCTest
@testable import AnyRemote

// The same cases as the Android app's StreamBarTest.kt.
final class StreamBarTests: XCTestCase {
    func testNeverEditedIsTheRowAsItComes() {
        let l = StreamBarLayout(saved: "")
        XCTAssertEqual(l, .standard)
        XCTAssertEqual(l.visible, [.apps, .display, .files, .skydive, .microphone, .voice, .keyboard]) // and 返回
        XCTAssertEqual(l.saved, "")
    }

    func testAnEditedRowComesBackAsItWas() {
        var l = StreamBarLayout.standard
        l.show(.paste)
        l.move(.paste, by: -1)
        l.hide(.apps)
        let again = StreamBarLayout(saved: l.saved)
        XCTAssertEqual(again, l)
        XCTAssertEqual(again.visible, [.display, .files, .skydive, .microphone, .voice, .paste, .keyboard])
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
        XCTAssertEqual(l.visible, [.files, .skydive, .microphone, .voice, .keyboard, .display, .mouse, .keys, .split]) // an edited row stays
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

    func testRearrangeLeavesTheOthersWhereTheyAre() {
        var l = StreamBarLayout.standard // Skydive and 说话 have nothing to do on this screen
        l.rearrange([.display, .apps, .files, .keyboard, .voice])
        XCTAssertEqual(l.visible, [.display, .apps, .files, .skydive, .microphone, .keyboard, .voice])
        let before = l
        l.rearrange([.apps, .paste]) // 粘贴 isn't shown
        XCTAssertEqual(l, before)
    }

    func testAnAddedOneGoesLast() {
        var l = StreamBarLayout.standard
        l.append(.mouse)
        XCTAssertEqual(l.visible.last, .mouse)
        XCTAssertEqual(StreamBarLayout(saved: l.saved), l)
    }

    func testDisplayIsEditedTheSameWay() {
        var l = DisplayLayout(saved: "")
        XCTAssertEqual(l.hiddenItems, [])
        l.move(.quality, by: -1)
        l.hide(.turn)
        let again = DisplayLayout(saved: l.saved)
        XCTAssertEqual(again, l)
        XCTAssertEqual(again.visible, [.reflow, .fitWidth, .handheld, .quality])
        XCTAssertEqual(again.hiddenItems, [.turn])
        again.visible.forEach { l.hide($0) }
        XCTAssertEqual(DisplayLayout(saved: l.saved).visible, []) // 编辑 is there all the same
    }

    func testMoreIsSortedInRowsOfFour() {
        let rows = BarGroup.rows([.mouse, .keys, .split, .paste, .enter, .rightClick, .quality, .sound, .network, .privacy])
        XCTAssertEqual(rows.map { $0.map(\.item) }, [[.quality, .split], [.mouse, .keys, .paste, .enter], [.rightClick, .privacy, .sound, .network], [nil]])
        XCTAssertEqual(rows[2].map(\.heading), [nil, "安全", "声音网络", nil])
        XCTAssertEqual(BarGroup.rows([]), [[BarGroup.Cell()]])
    }

    func testOneThatIsGoneIsLeftOutAndTheNewOnesComeIn() {
        let l = DisplayLayout(saved: "columns,rotate,reflow,-handheld,fitWidth,quality,sound,privacy,network,home,share")
        XCTAssertEqual(l.visible.prefix(1), [.reflow])
        XCTAssertTrue(l.visible.contains(.turn))
        XCTAssertEqual(l.hiddenItems, [.handheld])
        XCTAssertEqual(Set(DisplayItem.allCases.compactMap(\.mode)), Set(PortraitMode.allCases)) // none missed
    }

    func testTheTwoAreKeptApart() {
        XCTAssertNotEqual(StreamBarLayout.key, DisplayLayout.key)
        XCTAssertNotEqual(StreamBarLayout.key, "streamBar") // 0.2.3's, a row with other buttons
    }

    func testWindowsPageIsNeverEmptyWithAppsOpen() {
        let open = ["qq", "chrome", "xcode"]
        XCTAssertEqual(PinnedApps.shown(open: open, added: []), Set(open)) // none added: all
        XCTAssertEqual(PinnedApps.shown(open: open, added: ["qq", "word"]), ["qq"])
        XCTAssertEqual(PinnedApps.shown(open: open, added: ["word"]), Set(open)) // the added one is closed
        XCTAssertEqual(PinnedApps.shown(open: [], added: ["word"]), [])
    }
}
