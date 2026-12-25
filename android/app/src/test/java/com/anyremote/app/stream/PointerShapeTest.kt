package com.anyremote.app.stream

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PointerShapeTest {
    @Test fun readsTheComputersPointer() {
        val (s, png) = PointerShape.parse("""{"png":"AQID","width":9,"height":18.5,"hot_x":4,"hot_y":9,"later":1}""")!!
        assertEquals(9f, s.width)
        assertEquals(18.5f, s.height)
        assertEquals(4f, s.hotX)
        assertEquals(9f, s.hotY)
        assertArrayEquals(byteArrayOf(1, 2, 3), png)
    }

    @Test fun noPictureLeavesTheArrow() {
        assertNull(PointerShape.parse("""{"width":0,"height":0,"hot_x":0,"hot_y":0}"""))
        assertNull(PointerShape.parse("""{"png":"!","width":9,"height":9}"""))
        assertNull(PointerShape.parse("nonsense"))
    }
}
