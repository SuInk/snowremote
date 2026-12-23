import XCTest
@testable import AnyRemote

// The same cases as the Android app's StreamBarTest.kt.
final class StreamBarTests: XCTestCase {
    func testNeverEditedIsTheFiveButtonRow() {
        let l = StreamBarLayout(saved: "")
        XCTAssertEqual(l, .standard)
        XCTAssertEqual(l.visible, [.apps, .actions, .files, .keyboard]) // and 返回
        XCTAssertEqual(l.saved, "")
    }

    func testAnEditedRowComesBackAsItWas() {
        var l = StreamBarLayout.standard
        l.show(.voice)
        l.move(.voice, by: -1)
        l.hide(.apps)
        let again = StreamBarLayout(saved: l.saved)
        XCTAssertEqual(again, l)
        XCTAssertEqual(again.visible, [.actions, .files, .voice, .keyboard])
        XCTAssertEqual(again.hiddenItems.first, .apps)
    }

    func testMovesPastHiddenOnesAndStopsAtTheEnds() {
        var l = StreamBarLayout.standard
        l.hide(.apps)
        l.show(.split)
        l.move(.split, by: -1)
        XCTAssertEqual(l.visible, [.actions, .files, .split, .keyboard])
        l.move(.actions, by: -1)
        XCTAssertEqual(l.visible.first, .actions)
        l.move(.keyboard, by: 1)
        XCTAssertEqual(l.visible.last, .keyboard)
    }

    func testAHiddenOneComesBackToItsPlace() {
        var l = StreamBarLayout.standard
        l.hide(.apps)
        l.show(.apps)
        XCTAssertEqual(l, .standard)
        XCTAssertEqual(l.saved, "") // as it comes again: nothing kept
    }

    func testActionsAlwaysStays() {
        var l = StreamBarLayout.standard
        l.hide(.actions)
        XCTAssertEqual(l, .standard)
        XCTAssertTrue(StreamBarLayout(saved: "apps,-actions,-keyboard").visible.contains(.actions))
    }

    func testAButtonAddedToTheAppComesAfterTheOneItFollows() {
        // Saved by an app without 键盘 and 说话.
        let l = StreamBarLayout(saved: "files,actions,-apps,mouse")
        XCTAssertEqual(l.visible, [.files, .keyboard, .actions, .mouse])
        XCTAssertTrue(l.hidden.contains(.voice)) // one that starts hidden is there to add
        XCTAssertEqual(Set(l.order), Set(StreamBarItem.allCases))
    }

    func testUnknownAndRepeatedOnesAreLeftOut() {
        let l = StreamBarLayout(saved: "keyboard,teleport,-keyboard,apps,-laser")
        XCTAssertEqual(l.order.count, StreamBarItem.allCases.count)
        XCTAssertEqual(Set(l.order), Set(StreamBarItem.allCases))
        XCTAssertEqual(l.hidden, StreamBarLayout.standard.hidden)
    }

    func testEverythingHiddenLeavesActions() {
        var l = StreamBarLayout.standard
        StreamBarItem.allCases.forEach { l.hide($0) }
        XCTAssertEqual(StreamBarLayout(saved: l.saved).visible, [.actions])
    }

    func testArrangeTakesOnlyTheShownButtons() {
        var l = StreamBarLayout.standard
        l.arrange([.keyboard, .apps])
        XCTAssertEqual(l, .standard)
    }
}
