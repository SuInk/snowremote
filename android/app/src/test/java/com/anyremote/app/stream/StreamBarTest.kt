package com.anyremote.app.stream

import com.anyremote.app.stream.StreamBarItem.*
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/// The same cases as the iPhone app's StreamBarTests.swift.
class StreamBarTest {
    private val standard = StreamBarLayout.STANDARD

    @Test fun neverEditedIsTheStandardRow() {
        val l = StreamBarLayout.of("")
        assertEquals(standard, l)
        assertEquals(listOf(APPS, DISPLAY, MOUSE, SPLIT, KEYS, FILES, MORE, KEYBOARD, ENTER), l.visible)
        assertEquals("", l.saved)
    }

    @Test fun anEditedRowComesBackAsItWas() {
        val l = standard.move(KEYBOARD, -1).hide(SPLIT)
        val again = StreamBarLayout.of(l.saved)
        assertEquals(l, again)
        assertEquals(listOf(APPS, DISPLAY, MOUSE, KEYS, FILES, KEYBOARD, MORE, ENTER), again.visible)
        assertEquals(SPLIT, again.hiddenItems.first())
    }

    @Test fun movesPastHiddenOnesAndStopsAtTheEnds() {
        var l = standard.hide(DISPLAY).move(MOUSE, -1)
        assertEquals(listOf(MOUSE, APPS), l.visible.take(2))
        l = l.move(MOUSE, -1)
        assertEquals(MOUSE, l.visible.first())
        l = l.move(ENTER, 1)
        assertEquals(ENTER, l.visible.last())
    }

    @Test fun aHiddenOneComesBackToItsPlace() {
        val l = standard.hide(KEYS).show(KEYS)
        assertEquals(standard, l)
        assertEquals("", l.saved) // as it comes again: nothing kept
    }

    @Test fun aButtonAddedToTheAppShowsAfterTheOneItFollows() {
        // Saved by an app without 鼠标 and 回车.
        val l = StreamBarLayout.of("files,more,-keyboard,display,apps,keys,split")
        assertEquals(listOf(FILES, MORE, ENTER, DISPLAY, MOUSE, APPS, KEYS, SPLIT), l.visible)
        assertEquals(listOf(FILES, MORE, KEYBOARD, ENTER), l.order.take(4))
        assertTrue(KEYBOARD in l.hidden)
        assertTrue(PASTE in l.hidden) // one that starts hidden is there to add
    }

    @Test fun unknownAndRepeatedOnesAreLeftOut() {
        val l = StreamBarLayout.of("keys,teleport,-keys,apps,-laser")
        assertEquals(StreamBarItem.entries.size, l.order.size)
        assertEquals(StreamBarItem.entries.toSet(), l.order.toSet())
        assertEquals(standard.hidden, l.hidden)
    }

    @Test fun everythingHiddenIsKept() {
        val l = StreamBarItem.entries.fold(standard) { a, i -> a.hide(i) }
        assertEquals(emptyList<StreamBarItem>(), StreamBarLayout.of(l.saved).visible)
    }

    @Test fun anAddedButtonStaysAdded() {
        val l = standard.show(PASTE)
        assertEquals(PASTE, l.visible.last())
        assertEquals(l, StreamBarLayout.of(l.saved))
    }

    @Test fun arrangeTakesOnlyTheShownButtons() {
        assertEquals(standard, standard.arrange(listOf(KEYS, APPS)))
    }
}
