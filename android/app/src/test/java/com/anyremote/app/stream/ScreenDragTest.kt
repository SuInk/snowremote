package com.anyremote.app.stream

import com.anyremote.app.stream.ScreenDrag.MOVE_PICTURE
import com.anyremote.app.stream.ScreenDrag.SCROLL
import com.anyremote.app.stream.ScreenDrag.SCROLL_UP_DOWN
import org.junit.Assert.assertEquals
import org.junit.Test

/// The same cases as the iPhone app's ScreenDragTests.swift.
class ScreenDragTest {
    @Test fun zoomedInSidewaysMovesThePicture() {
        assertEquals(MOVE_PICTURE, ScreenDrag.decide(12f, 0f, wide = true, zoomed = true))
        assertEquals(MOVE_PICTURE, ScreenDrag.decide(-12f, 5f, wide = true, zoomed = true))
    }

    @Test fun zoomedInUpAndDownScrollsWithoutDriftingSideways() {
        assertEquals(SCROLL_UP_DOWN, ScreenDrag.decide(0f, 12f, wide = true, zoomed = true))
        assertEquals(SCROLL_UP_DOWN, ScreenDrag.decide(4f, -12f, wide = true, zoomed = true))
    }

    @Test fun aSlantIsOneOrTheOther() {
        assertEquals(SCROLL_UP_DOWN, ScreenDrag.decide(10f, 10f, wide = true, zoomed = true))
        assertEquals(MOVE_PICTURE, ScreenDrag.decide(13f, 10f, wide = true, zoomed = true))
    }

    @Test fun aPictureThatFitsScrollsTheComputerBothWays() {
        assertEquals(SCROLL, ScreenDrag.decide(12f, 0f, wide = false, zoomed = false))
        assertEquals(SCROLL, ScreenDrag.decide(0f, 12f, wide = false, zoomed = false))
        // Pinched larger, but still no wider than the screen: nothing to move to.
        assertEquals(SCROLL, ScreenDrag.decide(12f, 0f, wide = false, zoomed = true))
    }

    @Test fun columnsNotZoomedStayAsTheyWere() {
        assertEquals(MOVE_PICTURE, ScreenDrag.decide(12f, 0f, wide = true, zoomed = false))
        assertEquals(SCROLL, ScreenDrag.decide(10f, 10f, wide = true, zoomed = false))
    }

    @Test fun stopsAtTheEdges() {
        // 300 long over a screen 100 long: up to 100 off the middle either way.
        assertEquals(50f, ScreenDrag.held(50f, 300f, 100f), 0f)
        assertEquals(100f, ScreenDrag.held(140f, 300f, 100f), 0f)
        assertEquals(-100f, ScreenDrag.held(-160f, 300f, 100f), 0f)
        // No longer than the screen: in the middle.
        assertEquals(0f, ScreenDrag.held(35f, 60f, 100f), 0f)
    }
}
