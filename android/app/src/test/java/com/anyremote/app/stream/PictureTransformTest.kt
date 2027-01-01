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

    @Test fun fixedVncDesktopFillsPhoneAndKeepsTouchCoordinates() {
        val phone = IntSize(360, 720)
        val fit = PictureTransform.fit(phone, IntSize(1600, 900))
        val scale = PictureTransform.fillScale(phone, fit)
        assertEquals(720f, fit.height * scale, 0.01f)
        val full = PictureTransform(scale)
        assertEquals(Offset(0.5f, 0.5f), full.relative(phone, fit, Offset(180f, 360f)))
        val edge = full.change(phone, fit, Offset.Zero, Offset(2000f, 0f), 1f)
        assertEquals(0f, edge.relative(phone, fit, Offset(0f, 360f), clamp = true)!!.x, 0.001f)
        assertEquals(1f, PictureTransform.fillScale(phone, Size.Zero))
    }

    @Test fun swipePansMagnifiedWideDesktopButHoldingStillDragsRemotely() {
        val portrait = IntSize(400, 800)
        val wide = PictureTransform.fit(portrait, IntSize(1600, 900))
        val zoomed = PictureTransform(2f)
        assertFalse(start.panOnSwipe(held = false))
        assertTrue(zoomed.panOnSwipe(held = false))
        assertFalse(zoomed.panOnSwipe(held = true))
        val left = zoomed.change(portrait, wide, Offset.Zero, Offset(-300f, 30f), 1f)
        assertEquals(Offset(-200f, 0f), left.offset)
        val right = left.change(portrait, wide, Offset.Zero, Offset(450f, 0f), 1f)
        assertEquals(Offset(200f, 0f), right.offset)
    }

    @Test fun remainingFingerMovesOnlyByItsOwnDeltaAfterPinch() {
        val zoomed = PictureTransform(2f, Offset(-75f, 40f))
        val remaining = Offset(800f, 250f)
        assertEquals(zoomed, zoomed.continuePan(view, picture, remaining, remaining))
        val moved = zoomed.continuePan(view, picture, remaining, Offset(760f, 265f))
        assertEquals(Offset(-115f, 55f), moved.offset)
        assertEquals(start, start.continuePan(view, picture, remaining, Offset.Zero))
    }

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
