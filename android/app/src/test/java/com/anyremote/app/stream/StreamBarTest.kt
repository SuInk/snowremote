package com.anyremote.app.stream

import com.anyremote.app.stream.StreamBarItem.*
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/// The same cases as the iPhone app's StreamBarTests.swift.
class StreamBarTest {
    private val standard = StreamBarLayout.of("")

    @Test fun neverEditedIsTheRowAsItComes() {
        assertEquals(standard.standard, standard)
        assertEquals(listOf(APPS, DISPLAY, KEYS, FILES, SKYDIVE, VOICE, KEYBOARD), standard.visible) // and 返回
        assertEquals("", standard.saved)
    }

    @Test fun anEditedRowComesBackAsItWas() {
        val l = standard.show(ENTER).move(ENTER, -1).hide(APPS)
        val again = StreamBarLayout.of(l.saved)
        assertEquals(l, again)
        assertEquals(listOf(DISPLAY, KEYS, FILES, SKYDIVE, VOICE, ENTER, KEYBOARD), again.visible)
        assertEquals(APPS, again.hiddenItems.first())
    }

    @Test fun movesPastHiddenOnesAndStopsAtTheEnds() {
        val l = standard.move(KEYS, -1) // over 鼠标
        assertEquals(listOf(APPS, KEYS, DISPLAY), l.visible.take(3))
        assertEquals(APPS, l.move(APPS, -1).visible.first())
        assertEquals(KEYBOARD, l.move(KEYBOARD, 1).visible.last())
    }

    @Test fun aHiddenOneComesBackToItsPlace() {
        val l = standard.hide(FILES).show(FILES)
        assertEquals(standard, l)
        assertEquals("", l.saved) // as it comes again: nothing kept
    }

    @Test fun aButtonAddedToTheAppComesAfterTheOneItFollows() {
        // Saved by an app without 说话 and 回车.
        val l = StreamBarLayout.of("files,keyboard,-apps,display,mouse,keys,split")
        assertEquals(listOf(FILES, SKYDIVE, VOICE, KEYBOARD, DISPLAY, MOUSE, KEYS, SPLIT), l.visible)
        assertTrue(MICROPHONE in l.hidden) // starts hidden
        assertTrue(ENTER in l.hidden) // one that starts hidden is there to add
        assertEquals(StreamBarItem.entries.toSet(), l.order.toSet())
    }

    @Test fun unknownAndRepeatedOnesAreLeftOut() {
        val l = StreamBarLayout.of("keyboard,actions,-keyboard,apps,-laser,paste")
        assertEquals(StreamBarItem.entries.size, l.order.size)
        assertEquals(StreamBarItem.entries.toSet(), l.order.toSet())
        assertEquals(standard.hidden, l.hidden)
    }

    @Test fun arrangeTakesOnlyTheShownButtons() {
        assertEquals(standard, standard.arrange(listOf(KEYBOARD, APPS)))
    }

    @Test fun rearrangeLeavesTheOthersWhereTheyAre() {
        // Skydive has nothing to do on this screen.
        val l = standard.rearrange(listOf(DISPLAY, APPS, FILES, KEYBOARD, VOICE))
        assertEquals(listOf(DISPLAY, APPS, KEYS, FILES, SKYDIVE, KEYBOARD, VOICE), l.visible)
        assertEquals(l, l.rearrange(listOf(APPS, ENTER))) // 回车 isn't shown
    }

    @Test fun anAddedOneGoesLast() {
        val l = standard.append(MOUSE)
        assertEquals(MOUSE, l.visible.last())
        assertEquals(l, StreamBarLayout.of(l.saved))
    }

    @Test fun displayIsEditedTheSameWay() {
        val first = DisplayLayout.of("")
        assertEquals(emptyList<DisplayItem>(), first.hiddenItems)
        val l = first.move(DisplayItem.QUALITY, -1).hide(DisplayItem.TURN)
        val again = DisplayLayout.of(l.saved)
        assertEquals(l, again)
        assertEquals(
            listOf(DisplayItem.REFLOW, DisplayItem.FIT_WIDTH, DisplayItem.FILL, DisplayItem.ROOM, DisplayItem.QUALITY),
            again.visible,
        )
        assertEquals(listOf(DisplayItem.TURN), again.hiddenItems)
        val none = again.visible.fold(again) { a, i -> a.hide(i) }
        assertEquals(emptyList<DisplayItem>(), DisplayLayout.of(none.saved).visible) // 编辑 is there all the same
    }

    @Test fun oneThatIsGoneIsLeftOutAndTheNewOnesComeIn() {
        val l = DisplayLayout.of("columns,reflow,-fitWidth,quality,sound,privacy,network,home,share")
        assertEquals(listOf(DisplayItem.REFLOW), l.visible.take(1))
        assertEquals(setOf(DisplayItem.REFLOW, DisplayItem.FILL, DisplayItem.ROOM, DisplayItem.TURN, DisplayItem.QUALITY), l.visible.toSet())
        assertEquals(listOf(DisplayItem.FIT_WIDTH), l.hiddenItems)
        assertEquals(PortraitMode.entries.toSet(), DisplayItem.entries.mapNotNull { it.mode }.toSet()) // none missed
    }

    @Test fun moreIsSortedInRowsOfFour() {
        val rows = BarGroup.rows(listOf(MOUSE, KEYS, SPLIT, ENTER, RIGHT_CLICK, QUALITY, PIP, SOUND, NETWORK, PRIVACY))
        assertEquals(
            listOf(listOf(QUALITY, PIP, SPLIT), listOf(MOUSE, KEYS, ENTER, RIGHT_CLICK), listOf(PRIVACY, SOUND, NETWORK, null)),
            rows.map { r -> r.map { it.item } },
        )
        assertEquals(listOf("安全", "声音网络", null, null), rows[2].map { it.heading })
        assertEquals(listOf(listOf(BarGroup.Cell())), BarGroup.rows(emptyList()))
    }

    @Test fun theTwoAreKeptApart() {
        assertNotEquals(StreamBarLayout.KEY, DisplayLayout.KEY)
        assertNotEquals("streamBar", StreamBarLayout.KEY) // 0.2.3's, a row with other buttons
    }
}
