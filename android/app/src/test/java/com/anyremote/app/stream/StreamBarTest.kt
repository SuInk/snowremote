package com.anyremote.app.stream

import com.anyremote.app.stream.StreamBarItem.*
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/// The same cases as the iPhone app's StreamBarTests.swift.
class StreamBarTest {
    private val standard = StreamBarLayout.STANDARD

    @Test fun neverEditedIsTheFiveButtonRow() {
        val l = StreamBarLayout.of("")
        assertEquals(standard, l)
        assertEquals(listOf(APPS, ACTIONS, FILES, KEYBOARD), l.visible) // and 返回
        assertEquals("", l.saved)
    }

    @Test fun anEditedRowComesBackAsItWas() {
        val l = standard.show(VOICE).move(VOICE, -1).hide(APPS)
        val again = StreamBarLayout.of(l.saved)
        assertEquals(l, again)
        assertEquals(listOf(ACTIONS, FILES, VOICE, KEYBOARD), again.visible)
        assertEquals(APPS, again.hiddenItems.first())
    }

    @Test fun movesPastHiddenOnesAndStopsAtTheEnds() {
        var l = standard.hide(APPS).show(SPLIT).move(SPLIT, -1)
        assertEquals(listOf(ACTIONS, FILES, SPLIT, KEYBOARD), l.visible)
        l = l.move(ACTIONS, -1)
        assertEquals(ACTIONS, l.visible.first())
        l = l.move(KEYBOARD, 1)
        assertEquals(KEYBOARD, l.visible.last())
    }

    @Test fun aHiddenOneComesBackToItsPlace() {
        val l = standard.hide(APPS).show(APPS)
        assertEquals(standard, l)
        assertEquals("", l.saved) // as it comes again: nothing kept
    }

    @Test fun actionsAlwaysStays() {
        assertEquals(standard, standard.hide(ACTIONS))
        assertTrue(ACTIONS in StreamBarLayout.of("apps,-actions,-keyboard").visible)
    }

    @Test fun aButtonAddedToTheAppComesAfterTheOneItFollows() {
        // Saved by an app without 键盘 and 说话.
        val l = StreamBarLayout.of("files,actions,-apps,mouse")
        assertEquals(listOf(FILES, KEYBOARD, ACTIONS, MOUSE), l.visible)
        assertTrue(VOICE in l.hidden) // one that starts hidden is there to add
        assertEquals(StreamBarItem.entries.toSet(), l.order.toSet())
    }

    @Test fun unknownAndRepeatedOnesAreLeftOut() {
        val l = StreamBarLayout.of("keyboard,teleport,-keyboard,apps,-laser")
        assertEquals(StreamBarItem.entries.size, l.order.size)
        assertEquals(StreamBarItem.entries.toSet(), l.order.toSet())
        assertEquals(standard.hidden, l.hidden)
    }

    @Test fun everythingHiddenLeavesActions() {
        val l = StreamBarItem.entries.fold(standard) { a, i -> a.hide(i) }
        assertEquals(listOf(ACTIONS), StreamBarLayout.of(l.saved).visible)
    }

    @Test fun arrangeTakesOnlyTheShownButtons() {
        assertEquals(standard, standard.arrange(listOf(KEYBOARD, APPS)))
    }
}
