package com.anyremote.app.stream

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

// The same cases as the iPhone app's ScrollMotionTests.swift.
class ScrollMotionTest {
    @Test
    fun aSlowDragStillScrolls() {
        val rest = ScrollRest()
        var got = 0
        repeat(60) { got += rest.take(0f, 0.25f).second }
        assertEquals(15f, got.toFloat(), 0.5f)
        repeat(60) { got += rest.take(0f, -0.25f).second }
        assertEquals(0f, got.toFloat(), 0.5f)
    }

    @Test
    fun aFlingSlowsDownAndStops() {
        val fling = ScrollFling.of(0f, -1500f)!!
        var gone = 0f
        var last = Float.NEGATIVE_INFINITY
        var steps = 0
        while (true) {
            val (dx, dy) = fling.step(1f / 60) ?: break
            assertEquals(0f, dx, 0f)
            assertTrue(dy > last) // up the screen, less each time
            last = dy
            gone += dy
            assertTrue(++steps < 200)
        }
        assertEquals(-500f, gone, 15f)
    }

    @Test
    fun theSameDistanceAtAnyFrameRate() {
        fun run(hz: Float): Float {
            val f = ScrollFling.of(1000f, 0f)!!
            var sum = 0f
            while (true) sum += (f.step(1 / hz) ?: break).first
            return sum
        }
        assertEquals(run(60f), run(120f), 5f)
    }

    @Test
    fun letGoAtRestStays() {
        assertNull(ScrollFling.of(0f, 0f))
        assertNull(ScrollFling.of(100f, 50f))
    }
}
