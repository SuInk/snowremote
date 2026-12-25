package com.anyremote.app.stream

import org.junit.Assert.assertEquals
import org.junit.Test

class CaretPadTest {
    private val n = CaretPad.blank.length

    @Test fun aSlideIsArrowKeys() {
        assertEquals(listOf("left", "left"), CaretPad.keys(n, 200, n, 198))
        assertEquals(listOf("right"), CaretPad.keys(n, 200, n, 201))
        assertEquals(emptyList<String>(), CaretPad.keys(n, 200, n, 200))
    }

    @Test fun aTapInTheBoxIsNot() = assertEquals(emptyList<String>(), CaretPad.keys(n, 200, n, n))

    @Test fun deletingIsOneBackspace() {
        assertEquals(listOf("backspace"), CaretPad.keys(n, 200, n - 1, 199))
        assertEquals(listOf("backspace"), CaretPad.keys(n, 200, n - 200, 0))
    }

    @Test fun whatIsTypedComesOutAlone() {
        val s = CaretPad.blank.substring(0, 200) + "你好" + CaretPad.blank.substring(200)
        assertEquals("你好", CaretPad.strip(s))
        assertEquals(200, CaretPad.held(s, 3))
        assertEquals(201, CaretPad.held(s, 201))
        assertEquals(202, CaretPad.held(s, 390))
    }
}
