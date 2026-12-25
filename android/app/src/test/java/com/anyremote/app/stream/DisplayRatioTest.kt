package com.anyremote.app.stream

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

// The same cases as the iPhone app's DisplayRatioTests.swift.
class DisplayRatioTest {
    @Test fun eachIsOfItsShapeAndCanBeMade() = DisplayRatio.all.forEach { r ->
        val (w, h) = DisplayRatio.parse(r.size)!!
        val (a, b) = r.title.split(":").map { it.toDouble() }
        assertEquals(r.title, a / b, w.toDouble() / h, 0.01)
        assertEquals(r.size, DisplayRatio.typed("$w", "$h"))
    }

    @Test fun names() {
        assertEquals("原来的", DisplayRatio.name(null))
        assertEquals("16:9", DisplayRatio.name("1280x720"))
        assertEquals("1440×900", DisplayRatio.name("1440x900"))
        assertTrue(DisplayRatio.isCustom("1440x900"))
        assertFalse(DisplayRatio.isCustom("1280x720"))
        assertFalse(DisplayRatio.isCustom("native"))
    }

    @Test fun typed() {
        assertEquals("1500x1000", DisplayRatio.typed("1501", "1001"))
        assertNull(DisplayRatio.typed("300", "900"))
        assertNull(DisplayRatio.typed("", "900"))
    }

    @Test fun aWindowKeepsTheShapeOnASmallerScreen() {
        val (w, h) = DisplayRatio.window("720x1280", 1440.0, 900.0)!!
        assertEquals(800.0, h, 0.0)
        assertEquals(9.0 / 16, w / h, 0.01)
        assertEquals(1280.0 to 720.0, DisplayRatio.window("1280x720", 1920.0, 1080.0))
    }
}
