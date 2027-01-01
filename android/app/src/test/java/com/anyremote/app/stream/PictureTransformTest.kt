package com.anyremote.app.stream

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.unit.IntSize
import org.junit.Assert.*
import org.junit.Test

class PictureTransformTest {
    private val view = IntSize(1000, 800)
    private val picture = PictureTransform.fit(view, IntSize(1600, 1280))
    private val start = PictureTransform()

    @Test fun zoomStaysUnderBothFingers() {
        val focus = Offset(300f, 500f)
        val pan = Offset(40f, -20f)
        val next = start.change(view, picture, focus, pan, 2f)
        val before = start.relative(view, picture, focus - pan)!!
        val after = next.relative(view, picture, focus)!!
        assertEquals(before.x, after.x, 0.0001f)
        assertEquals(before.y, after.y, 0.0001f)
    }

    @Test fun movingZoomedDesktopStopsAtEachEdge() {
        val t = PictureTransform(2f).change(view, picture, Offset.Zero, Offset(2000f, -2000f), 1f)
        assertEquals(Offset(500f, -400f), t.offset)
        assertEquals(Offset(0f, 1f), t.relative(view, picture, Offset(0f, 800f)))
        assertEquals(start, t.change(view, picture, Offset.Zero, Offset.Zero, 0.2f))
    }

    @Test fun fittedPictureRejectsTapsInBlackBarsButClampsDrags() {
        val wide = PictureTransform.fit(view, IntSize(2000, 1000))
        assertEquals(Size(1000f, 500f), wide)
        assertNull(start.relative(view, wide, Offset(250f, 10f)))
        assertEquals(Offset(0.25f, 0f), start.relative(view, wide, Offset(250f, 10f), clamp = true))
        assertNull(start.relative(view, Size.Zero, Offset.Zero))
    }

    @Test fun limitsMatchDesktopAndWideWindowModes() {
        val center = Offset(500f, 400f)
        assertEquals(5f, start.change(view, picture, center, Offset.Zero, 7f).scale, 0f)
        assertEquals(0.5f, start.change(view, Size(2000f,800f), center, Offset.Zero, 0.1f, 0.5f).scale, 0f)
        assertEquals(start, start.change(view, picture, center, Offset.Zero, Float.NaN))
    }
}
