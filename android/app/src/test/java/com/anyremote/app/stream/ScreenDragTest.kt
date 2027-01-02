package com.anyremote.app.stream

import com.anyremote.app.stream.ScreenDrag.MOVE_PICTURE
import com.anyremote.app.stream.ScreenDrag.SCROLL
import com.anyremote.app.stream.ScreenDrag.SCROLL_UP_DOWN
import org.junit.Assert.assertEquals
import org.junit.Test

/// The same cases as the iPhone app's ScreenDragTests.swift.
class ScreenDragTest {
    @Test fun twoFingerScrollUsesGestureAxisAndTrackpadIgnoresZoom() {
        for (dy in listOf(-20f, 20f)) {
            val two = TwoFingers()
            two.feed(2f, dy, 0f)
            assertEquals(true, two.scrolls(wide = true, tall = false))
            assertEquals(false, two.scrolls(wide = true, tall = true))
            assertEquals(true, two.scrolls(wide = true, tall = true, pointer = true))
            two.feed(2f, dy, 80f)
            assertEquals(false, two.scrolls(wide = true, tall = true, pointer = true))
        }
        val horizontal = TwoFingers()
        horizontal.feed(20f, 0f, 0f)
        assertEquals(false, horizontal.scrolls(wide = true, tall = false))
        assertEquals(true, horizontal.scrolls(wide = false, tall = true))
    }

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

    @Test fun theCursorStaysInsideTheScreen() {
        assertEquals(0f, ScreenDrag.follow(200f, 0f, 400f, 36f))
        assertEquals(-10f, ScreenDrag.follow(374f, 0f, 400f, 36f))
        assertEquals(16f, ScreenDrag.follow(20f, 0f, 400f, 36f))
        // A screen narrower than two margins: the cursor is kept in its middle.
        assertEquals(10f, ScreenDrag.follow(10f, 0f, 40f, 36f))
    }

    @Test fun theCursorMovesLikeATrackpad() {
        assertEquals(0.5f + 1.3f * 100f / 1000f, ScreenDrag.trackpad(0.5f, 100f, 1000f, 0f, 1f), 1e-5f)
        // Quick moves go further; zoomed in, slower.
        assert(ScreenDrag.trackpad(0.5f, 100f, 1000f, 1800f, 1f) > ScreenDrag.trackpad(0.5f, 100f, 1000f, 0f, 1f))
        assertEquals(0.5f + 1.3f * 100f / 1000f / 2f, ScreenDrag.trackpad(0.5f, 100f, 1000f, 0f, 2f), 1e-5f)
        // Never off the picture.
        assertEquals(1f, ScreenDrag.trackpad(0.9f, 900f, 1000f, 0f, 1f))
        assertEquals(0f, ScreenDrag.trackpad(0.1f, -900f, 1000f, 0f, 1f))
    }

    @Test fun anAppWiderThanThePhoneFillsItsHeight() {
        assertEquals(null, WideFill.scale(1200f, 2400f, 390f, 780f)) // the phone's shape
        assertEquals(780f / 2400f, WideFill.scale(1640f, 2400f, 390f, 780f)!!, 1e-6f)
        assertEquals(null, WideFill.scale(1920f, 1080f, 390f, 780f)) // a monitor
        assertEquals(null, WideFill.scale(1640f, 600f, 780f, 390f)) // turned
        // One window that can't be sized (UU远程) is as readable as the others.
        assertEquals(780f / 1360f, WideFill.scale(1840f, 1360f, 390f, 780f, window = true)!!, 1e-6f)
        assertEquals(null, WideFill.scale(1200f, 2400f, 390f, 780f, window = true))
    }

    @Test fun twoFingersScrollOrPinchButNotBoth() {
        var two = TwoFingers()
        two.feed(3f, -5f, 6f)
        assertEquals(null, two.kind) // shaky fingers, still a tap
        two.feed(2f, -20f, 9f)
        assertEquals(TwoFingers.Kind.SCROLL, two.kind)
        assertEquals(false, two.sideways) // straight up: doesn't drift sideways
        two.feed(30f, -160f, 60f) // the fingers drift apart on a long scroll
        assertEquals(TwoFingers.Kind.SCROLL, two.kind)

        two = TwoFingers()
        two.feed(6f, 1f, 13f) // one finger stays, the other goes
        assertEquals(TwoFingers.Kind.PINCH, two.kind)

        two = TwoFingers()
        two.feed(7f, 6f, 8f)
        assertEquals(listOf(true, true), listOf(two.sideways, two.upDown)) // slanting: both ways
        two.feed(9f, 9f, -40f) // it was a pinch after all
        assertEquals(TwoFingers.Kind.PINCH, two.kind)
    }

    @Test fun lessHeightIsNoNewShapeForTheComputersScreen() {
        val whole = DesktopShape().next(1080, 1900)
        assertEquals(DesktopShape(1080, 1900), whole)
        assertEquals(whole, whole.next(1080, 1030)) // the keyboard, or a second pane
        assertEquals(whole, whole.next(0, 0))
        assertEquals(DesktopShape(1080, 1960), whole.next(1080, 1960)) // a bar went
        assertEquals(DesktopShape(2200, 900), whole.next(2200, 900)) // the phone turned
        // 显示方向 横: the same space, laid out turned; the keyboard takes some of its width.
        val turned = whole.next(1900, 1080, turned = true)
        assertEquals(DesktopShape(1900, 1080, true), turned)
        assertEquals(turned, turned.next(1030, 1080, turned = true))
        assertEquals(whole, turned.next(1080, 1900))
        // Known from before: the whole from the start, and nothing changes after.
        assertEquals(whole, DesktopShape().next(1080, 1030, known = 1900))
        assertEquals(whole, whole.next(1080, 1900, known = 1900))
        assertEquals(turned, DesktopShape().next(1030, 1080, turned = true, known = 1900))
    }

    @Test fun aWideWindowGetsNoTallerThanReadable() {
        assertEquals(1200f, WideFill.height(820f, 390f, 780f), 0.1f)
        assertEquals(1025f, WideFill.height(820f, 768f, 960f), 0.1f) // a tablet: all of it
    }

    @Test fun theComputersScreenHasThePhonesPixels() {
        // 1200 pixels across: two of the computer's to a point. The iPhone app's cases, in pixels.
        assertEquals(600 to 1200, ScreenRoom.LARGE.screen(1200, 2400))
        assertEquals(590 to 1190, ScreenRoom.LARGE.screen(1179, 2379))
        assertEquals(1190 to 590, ScreenRoom.LARGE.screen(2379, 1179))
        assertEquals(786 to 1586, ScreenRoom.MEDIUM.screen(1179, 2379))
        assertEquals(952 to 1920, ScreenRoom.WIDE.screen(1179, 2379)) // as tall as it can be, in the same shape
        assertEquals(600 to 1200, ScreenRoom.LARGE.screen(1080, 2160)) // too few for that
        assertEquals(0 to 0, ScreenRoom.LARGE.screen(0, 0))
        assertEquals(ScreenRoom.LARGE, ScreenRoom.of(null))
    }

    @Test fun keyboardStartKeepsTopAddressBarUnlessBottomInputNeedsRoom() {
        // 730dp portrait browser in 380dp space above the keyboard.
        assertEquals(0f, ScreenDrag.keyboardStart(0f, 730f, 0f, 380f, null), 0.01f)
        assertEquals(0f, ScreenDrag.keyboardStart(0f, 730f, 0f, 380f, 0.06f), 0.01f) // address bar
        assertEquals(0f, ScreenDrag.keyboardStart(0f, 730f, 0f, 380f, 0.40f), 0.01f) // upper-half search box
        assertEquals(308f - 401.5f, ScreenDrag.keyboardStart(0f, 730f, 0f, 380f, 0.55f), 0.01f)
        assertEquals(-350f, ScreenDrag.keyboardStart(0f, 730f, 0f, 380f, 0.95f), 0.01f)
        // Scaled by pixel density (3x): 2190px picture in 1140px space.
        assertEquals(0f, ScreenDrag.keyboardStart(0f, 2190f, 0f, 1140f, 0.40f, unit = 3f), 0.01f)
        assertEquals((308f - 401.5f) * 3f, ScreenDrag.keyboardStart(0f, 2190f, 0f, 1140f, 0.55f, unit = 3f), 0.05f)
    }

    @Test fun edgePullBringsHiddenTopAddressBarBackWithoutStealingPageScroll() {
        assertEquals(true, ScreenDrag.edgePull(24f, 0f, 380f, 2f, 20f, startHidden = true, endHidden = false))
        assertEquals(false, ScreenDrag.edgePull(180f, 0f, 380f, 2f, 20f, startHidden = true, endHidden = false))
        assertEquals(false, ScreenDrag.edgePull(24f, 0f, 380f, 2f, 20f, startHidden = false, endHidden = true))
        assertEquals(true, ScreenDrag.edgePull(360f, 0f, 380f, 2f, -20f, startHidden = false, endHidden = true))
        // 3x pixel coordinates: 56dp top zone = 168px.
        assertEquals(true, ScreenDrag.edgePull(150f, 0f, 1140f, 6f, 60f, startHidden = true, endHidden = false, unit = 3f))
        assertEquals(false, ScreenDrag.edgePull(220f, 0f, 1140f, 6f, 60f, startHidden = true, endHidden = false, unit = 3f))
    }
}
