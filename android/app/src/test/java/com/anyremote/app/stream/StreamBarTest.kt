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
        assertEquals(listOf(APPS, DISPLAY, FILES, SKYDIVE, VOICE, KEYBOARD), standard.visible) // and 返回
        assertEquals("", standard.saved)
    }

    @Test fun anEditedRowComesBackAsItWas() {
        val l = standard.show(PASTE).move(PASTE, -1).hide(APPS)
        val again = StreamBarLayout.of(l.saved)
        assertEquals(l, again)
        assertEquals(listOf(DISPLAY, FILES, SKYDIVE, VOICE, PASTE, KEYBOARD), again.visible)
        assertEquals(APPS, again.hiddenItems.first())
    }

    @Test fun movesPastHiddenOnesAndStopsAtTheEnds() {
        val l = standard.move(FILES, -1) // over 鼠标, 快捷键 and 分屏
        assertEquals(listOf(APPS, FILES, DISPLAY), l.visible.take(3))
        assertEquals(APPS, l.move(APPS, -1).visible.first())
        assertEquals(KEYBOARD, l.move(KEYBOARD, 1).visible.last())
    }

    @Test fun aHiddenOneComesBackToItsPlace() {
        val l = standard.hide(FILES).show(FILES)
        assertEquals(standard, l)
        assertEquals("", l.saved) // as it comes again: nothing kept
    }

    @Test fun aButtonAddedToTheAppComesAfterTheOneItFollows() {
        // Saved by an app without 说话 and 粘贴.
        val l = StreamBarLayout.of("files,keyboard,-apps,display,mouse,keys,split")
        assertEquals(listOf(FILES, SKYDIVE, VOICE, KEYBOARD, DISPLAY, MOUSE, KEYS, SPLIT), l.visible)
        assertTrue(PASTE in l.hidden) // one that starts hidden is there to add
        assertEquals(StreamBarItem.entries.toSet(), l.order.toSet())
    }

    @Test fun unknownAndRepeatedOnesAreLeftOut() {
        val l = StreamBarLayout.of("keyboard,actions,-keyboard,apps,-laser")
        assertEquals(StreamBarItem.entries.size, l.order.size)
        assertEquals(StreamBarItem.entries.toSet(), l.order.toSet())
        assertEquals(standard.hidden, l.hidden)
    }

    @Test fun arrangeTakesOnlyTheShownButtons() {
        assertEquals(standard, standard.arrange(listOf(KEYBOARD, APPS)))
    }

    @Test fun displayIsEditedTheSameWay() {
        val first = DisplayLayout.of("")
        assertEquals(emptyList<DisplayItem>(), first.hiddenItems)
        val l = first.move(DisplayItem.SOUND, -1).hide(DisplayItem.COLUMNS)
        val again = DisplayLayout.of(l.saved)
        assertEquals(l, again)
        assertEquals(
            listOf(DisplayItem.SOUND, DisplayItem.QUALITY, DisplayItem.PRIVACY, DisplayItem.NETWORK, DisplayItem.HOME, DisplayItem.SHARE),
            again.visible.takeLast(6),
        )
        assertEquals(listOf(DisplayItem.COLUMNS), again.hiddenItems)
        val none = again.visible.fold(again) { a, i -> a.hide(i) }
        assertEquals(emptyList<DisplayItem>(), DisplayLayout.of(none.saved).visible) // 编辑布局 is there all the same
    }

    @Test fun displayComesSortedByKind() {
        val kinds = DisplayLayout.of("").order.map { it.kind }
        assertEquals(3, kinds.zipWithNext().count { (a, b) -> a != b }) // each kind in one piece
        assertEquals(PortraitMode.entries.toSet(), DisplayItem.entries.mapNotNull { it.mode }.toSet()) // none missed
    }

    @Test fun theTwoAreKeptApart() {
        assertNotEquals(StreamBarLayout.KEY, DisplayLayout.KEY)
        assertNotEquals("streamBar", StreamBarLayout.KEY) // 0.2.3's, a row with other buttons
    }

    @Test
    fun bigButtonsShareTheLinesEvenly() {
        assertEquals(5, BigBar.columns(9, 344f)) // 360 dp: 5 and 4
        assertEquals(5, BigBar.columns(9, 377f)) // 393
        assertEquals(4, BigBar.columns(4, 377f)) // all in one
        assertEquals(4, BigBar.columns(7, 377f)) // 4 and 3, not 6 and 1
        assertEquals(6, BigBar.columns(6, 344f)) // as the row comes: one line
        assertEquals(6, BigBar.columns(6, 347f))
        assertEquals(6, BigBar.columns(12, 344f))
        assertEquals(5, BigBar.columns(13, 344f)) // three lines
        assertEquals(1, BigBar.columns(3, 20f))
        assertEquals(9, BigBar.columns(9, 800f))
    }
}
