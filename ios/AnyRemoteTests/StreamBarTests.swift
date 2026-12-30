import XCTest
@testable import AnyRemote

// The same cases as the Android app's StreamBarTest.kt.
final class StreamBarTests: XCTestCase {
    func testOverviewDoesNotRequireMultipleDesktops() throws {
        for count in [nil, 1, 3] as [Int?] {
            let field = count.map { ",\"space_count\":\($0)" } ?? ""
            let data = Data("{\"spaces\":true\(field)}".utf8)
            let host = try JSONDecoder().decode(HostInfo.self, from: data)
            XCTAssertTrue(host.spaces)
            XCTAssertEqual(host.canStepSpace, count == 3)
        }
        XCTAssertFalse(HostInfo().spaces)
    }

    func testRemoteDesktopShowsOnlyImplementedActions() {
        let layout = StreamBarLayout.standard
        XCTAssertEqual(layout.visible.filter(\.availableOnRemoteDesktop), [.display, .keys, .keyboard])
        XCTAssertEqual(StreamBarItem.more(layout.hiddenItems.filter(\.availableOnRemoteDesktop)), [.mouse])
        var edited = layout
        edited.append(.sound)
        edited.append(.mouse)
        edited.hide(.keys)
        let saved = StreamBarLayout(saved: edited.saved)
        XCTAssertEqual(saved.visible.filter(\.availableOnRemoteDesktop), [.display, .keyboard, .mouse])
        XCTAssertEqual(saved.hiddenItems.filter(\.availableOnRemoteDesktop), [.keys, .enter, .rightClick])
        XCTAssertEqual(StreamBarItem.more(saved.hiddenItems.filter(\.availableOnRemoteDesktop)), [.keys, .enter])
        XCTAssertTrue(saved.visible.contains(.sound))
    }

    func testNeverEditedIsTheRowAsItComes() {
        let l = StreamBarLayout(saved: "")
        XCTAssertEqual(l, .standard)
        XCTAssertEqual(l.visible, [.apps, .display, .keys, .files, .skydive, .voice, .keyboard]) // and 返回
        XCTAssertEqual(l.saved, "")
    }

    func testAnEditedRowComesBackAsItWas() {
        var l = StreamBarLayout.standard
        l.show(.enter)
        l.move(.enter, by: -1)
        l.hide(.apps)
        let again = StreamBarLayout(saved: l.saved)
        XCTAssertEqual(again, l)
        XCTAssertEqual(again.visible, [.display, .keys, .files, .skydive, .voice, .enter, .keyboard])
        XCTAssertEqual(again.hiddenItems.first, .apps)
    }

    func testMovesPastHiddenOnesAndStopsAtTheEnds() {
        var l = StreamBarLayout.standard
        l.move(.keys, by: -1) // over 鼠标
        XCTAssertEqual(Array(l.visible.prefix(3)), [.apps, .keys, .display])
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
        // Saved by an app without 说话 and 回车.
        let l = StreamBarLayout(saved: "files,keyboard,-apps,display,mouse,keys,split")
        XCTAssertEqual(l.visible, [.files, .skydive, .voice, .keyboard, .display, .mouse, .keys, .split]) // an edited row stays
        XCTAssertTrue(l.hidden.contains(.microphone)) // starts hidden
        XCTAssertTrue(l.hidden.contains(.enter)) // one that starts hidden is there to add
        XCTAssertEqual(Set(l.order), Set(StreamBarItem.allCases))
    }

    func testUnknownAndRepeatedOnesAreLeftOut() {
        let l = StreamBarLayout(saved: "keyboard,actions,-keyboard,apps,-laser,paste")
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
        var l = StreamBarLayout.standard // Skydive has nothing to do on this screen
        l.rearrange([.display, .apps, .files, .keyboard, .voice])
        XCTAssertEqual(l.visible, [.display, .apps, .keys, .files, .skydive, .keyboard, .voice])
        let before = l
        l.rearrange([.apps, .enter]) // 回车 isn't shown
        XCTAssertEqual(l, before)
    }

    func testAnAddedOneGoesLast() {
        var l = StreamBarLayout.standard
        l.append(.mouse)
        XCTAssertEqual(l.visible.last, .mouse)
        XCTAssertEqual(StreamBarLayout(saved: l.saved), l)
    }

    func testMoreHasTheSwitchesLast() {
        XCTAssertEqual(StreamBarItem.more([.sound, .mouse, .network, .quality, .privacy, .pip]), [.mouse, .pip, .privacy, .sound, .network])
        XCTAssertEqual(StreamBarItem.more([.quality, .display]), [.quality, .display])
        XCTAssertEqual(StreamBarItem.more([]), [])
    }

    func testAHeldButtonGoesWhereTheFingerIs() {
        var d = BarDrag()
        d.scrolled = 50
        XCTAssertEqual(d.pickUp(at: 170, width: 50), 4)
        XCTAssertEqual(d.offset(at: 4, count: 8, width: 50), 0)
        d.finger = 145
        XCTAssertEqual(d.place(from: 4, count: 8, width: 50), 4) // half way
        d.finger = 135
        XCTAssertEqual(d.place(from: 4, count: 8, width: 50), 3)
        XCTAssertEqual(d.place(from: 3, count: 8, width: 50), 3) // stays there
        XCTAssertEqual(d.offset(at: 3, count: 8, width: 50), 15) // still under the finger
        d.finger = 60
        XCTAssertEqual(d.place(from: 3, count: 8, width: 50), 2)
        d.finger = -200
        XCTAssertEqual(d.place(from: 2, count: 8, width: 50), 0)
        XCTAssertEqual(d.offset(at: 0, count: 8, width: 50), 0)
    }

    func testTheRowComesAlongAtItsEnds() {
        var d = BarDrag()
        _ = d.pickUp(at: 290, width: 50)
        XCTAssertNil(d.scroll(room: 300, content: 400)) // only held
        d.finger = 150
        XCTAssertNil(d.scroll(room: 300, content: 400))
        d.finger = 299
        XCTAssertEqual(d.scroll(room: 300, content: 400), 4)
        d.scrolled = 100
        XCTAssertNil(d.scroll(room: 300, content: 400)) // the end
        d.finger = 5
        XCTAssertEqual(d.scroll(room: 300, content: 400), 96)
    }

    func testTheTwoAreKeptApart() {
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
