import XCTest
@testable import AnyRemote

// The same cases as the Android app's StreamBarTest.kt.
final class StreamBarTests: XCTestCase {
    func testNeverEditedIsTheStandardRow() {
        let l = StreamBarLayout(saved: "")
        XCTAssertEqual(l, .standard)
        XCTAssertEqual(l.visible, [.apps, .display, .mouse, .keys, .split, .files, .voice, .keyboard])
        XCTAssertEqual(l.saved, "")
    }

    func testAnEditedRowComesBackAsItWas() {
        var l = StreamBarLayout.standard
        l.move(.keyboard, by: -1)
        l.hide(.split)
        let again = StreamBarLayout(saved: l.saved)
        XCTAssertEqual(again, l)
        XCTAssertEqual(again.visible, [.apps, .display, .mouse, .keys, .files, .keyboard, .voice])
        XCTAssertEqual(again.hiddenItems.first, .split)
    }

    func testMovesPastHiddenOnesAndStopsAtTheEnds() {
        var l = StreamBarLayout.standard
        l.hide(.display)
        l.move(.mouse, by: -1)
        XCTAssertEqual(l.visible.prefix(2), [.mouse, .apps])
        l.move(.mouse, by: -1)
        XCTAssertEqual(l.visible.first, .mouse)
        l.move(.keyboard, by: 1)
        XCTAssertEqual(l.visible.last, .keyboard)
    }

    func testAHiddenOneComesBackToItsPlace() {
        var l = StreamBarLayout.standard
        l.hide(.keys)
        l.show(.keys)
        XCTAssertEqual(l, .standard)
        XCTAssertEqual(l.saved, "") // as it comes again: nothing kept
    }

    func testAButtonAddedToTheAppShowsAfterTheOneItFollows() {
        // Saved by an app without 鼠标 and 键盘.
        let l = StreamBarLayout(saved: "files,-voice,display,apps,keys,split")
        XCTAssertEqual(l.visible, [.files, .keyboard, .display, .mouse, .apps, .keys, .split])
        XCTAssertEqual(l.order.prefix(3), [.files, .voice, .keyboard])
        XCTAssertTrue(l.hidden.contains(.voice))
        XCTAssertTrue(l.hidden.contains(.paste)) // one that starts hidden is there to add
    }

    func testUnknownAndRepeatedOnesAreLeftOut() {
        let l = StreamBarLayout(saved: "keys,teleport,-keys,apps,-laser")
        XCTAssertEqual(l.order.count, StreamBarItem.allCases.count)
        XCTAssertEqual(Set(l.order), Set(StreamBarItem.allCases))
        XCTAssertEqual(l.hidden, StreamBarLayout.standard.hidden)
    }

    func testEverythingHiddenIsKept() {
        var l = StreamBarLayout.standard
        StreamBarItem.allCases.forEach { l.hide($0) }
        XCTAssertEqual(StreamBarLayout(saved: l.saved).visible, [])
    }

    func testAnAddedButtonStaysAdded() {
        var l = StreamBarLayout.standard
        l.show(.enter)
        XCTAssertEqual(l.visible.last, .enter)
        XCTAssertEqual(StreamBarLayout(saved: l.saved), l)
    }

    func testArrangeTakesOnlyTheShownButtons() {
        var l = StreamBarLayout.standard
        l.arrange([.keys, .apps])
        XCTAssertEqual(l, .standard)
    }
}
