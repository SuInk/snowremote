package com.anyremote.app.stream

import androidx.compose.ui.geometry.Offset
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import kotlin.math.hypot

/// The same cases as the iPhone app's JoystickTests.swift.
class JoystickTest {
    @Test fun joystickScrollsAtCursorEvenWhenZoomed() {
        val two = TwoFingers()
        two.feed(0f, -20f, 0f)
        assertTrue(two.scrolls(wide = true, tall = true, pointer = ControlMode.JOYSTICK.scrollsAtCursor))
        assertFalse(two.scrolls(wide = true, tall = true, pointer = ControlMode.TOUCH.scrollsAtCursor))
        two.feed(0f, -20f, 80f)
        assertFalse(two.scrolls(wide = true, tall = true, pointer = ControlMode.JOYSTICK.scrollsAtCursor))
    }

    @Test fun dualAndSingleStickLayoutCapabilities() {
        assertTrue(JoystickAction.DUAL.hasLeftStick)
        assertTrue(JoystickAction.DUAL.hasRightStick)
        assertFalse(JoystickAction.DUAL.usesTrackpadScreen)

        assertFalse(JoystickAction.MOUSE.hasLeftStick)
        assertTrue(JoystickAction.MOUSE.hasRightStick)
        assertFalse(JoystickAction.MOUSE.usesTrackpadScreen)

        assertTrue(JoystickAction.WASD.hasLeftStick)
        assertFalse(JoystickAction.WASD.hasRightStick)
        assertTrue(JoystickAction.WASD.usesTrackpadScreen)

        assertTrue(JoystickAction.ARROWS.hasLeftStick)
        assertFalse(JoystickAction.ARROWS.hasRightStick)
        assertTrue(JoystickAction.ARROWS.usesTrackpadScreen)

        assertEquals(LeftStickKeys.ARROWS, LeftStickKeys.WASD.next)
        assertEquals(JoystickAction.WASD, LeftStickKeys.WASD.asAction)
    }

    @Test fun deflectionAndFreeOriginClampWithinRadius() {
        assertEquals(Offset.Zero, JoystickMath.deflection(0f, 0f, 32f))
        val half = JoystickMath.deflection(16f, 0f, 32f)
        assertEquals(0.5f, half.x, 0.001f)
        assertEquals(0f, half.y, 0.001f)

        val far = JoystickMath.deflection(90f, 120f, 32f)
        assertEquals(1f, hypot(far.x, far.y), 0.001f)
        assertEquals(0.6f, far.x, 0.001f)
        assertEquals(0.8f, far.y, 0.001f)

        val shift = JoystickMath.clampOriginOffset(30f, 40f, 15f)
        assertEquals(15f, hypot(shift.x, shift.y), 0.001f)
    }

    @Test fun cursorStepHonorsDeadzoneAspectSpeedAndZoom() {
        val start = Offset(0.5f, 0.5f)
        assertEquals(start, JoystickMath.stepCursor(start, Offset(0.05f, -0.05f), 0.05f))

        val aspect = 16f / 9f
        val moved = JoystickMath.stepCursor(start, Offset(0.7f, 0.7f), 0.05f, aspect = aspect)
        val pxX = (moved.x - start.x) * 1920f
        val pxY = (moved.y - start.y) * 1080f
        assertTrue(pxX > 0f)
        assertEquals(pxX, pxY, 0.05f)

        val zoomed = JoystickMath.stepCursor(start, Offset(1f, 0f), 0.05f, zoom = 2f)
        val normal = JoystickMath.stepCursor(start, Offset(1f, 0f), 0.05f, zoom = 1f)
        val fast = JoystickMath.stepCursor(start, Offset(1f, 0f), 0.05f, speed = JoystickSpeed.FAST.multiplier)
        assertEquals((zoomed.x - start.x) * 2f, normal.x - start.x, 0.0005f)
        assertTrue(fast.x - start.x > normal.x - start.x)

        val edge = JoystickMath.stepCursor(Offset(0.99f, 0.01f), Offset(1f, -1f), 0.1f)
        assertEquals(1f, edge.x, 0.0001f)
        assertEquals(0f, edge.y, 0.0001f)
    }

    @Test fun eightWayKeysWithHysteresisAndCleanRelease() {
        val keys = JoystickKeys()

        val idle = keys.update(Offset(0f, -0.15f), JoystickAction.WASD)
        assertEquals(emptyList<String>(), idle.first)
        assertEquals(emptyList<String>(), idle.second)

        val up = keys.update(Offset(0f, -0.8f), JoystickAction.WASD)
        assertEquals(listOf("w"), up.first)
        assertEquals(emptyList<String>(), up.second)
        assertEquals(listOf("w"), keys.held)

        val upRight = keys.update(Offset(0.65f, -0.65f), JoystickAction.WASD)
        assertEquals(listOf("d"), upRight.first)
        assertEquals(emptyList<String>(), upRight.second)
        assertEquals(listOf("w", "d"), keys.held)

        // Slight wobble inside angular hysteresis stays on W+D.
        val steady = keys.update(Offset(0.36f, -0.90f), JoystickAction.WASD)
        assertEquals(emptyList<String>(), steady.first)
        assertEquals(emptyList<String>(), steady.second)
        assertEquals(listOf("w", "d"), keys.held)

        // Radial hysteresis keeps W held at r = 0.20 (>= RELEASE_RADIUS 0.16).
        val softHold = keys.update(Offset(0f, -0.20f), JoystickAction.WASD)
        assertEquals(listOf("d"), softHold.second)
        assertEquals(listOf("w"), keys.held)

        // Switching to ARROWS releases W and presses up.
        val arrows = keys.update(Offset(0f, -0.8f), JoystickAction.ARROWS)
        assertEquals(listOf("w"), arrows.second)
        assertEquals(listOf("up"), arrows.first)
        assertEquals(listOf("up"), keys.held)

        assertEquals(listOf("up"), keys.releaseAll())
        assertEquals(emptyList<String>(), keys.held)
        assertEquals(emptyList<String>(), keys.releaseAll())
    }

    @Test fun clampedCenterKeepsOverlayInsideMargins() {
        val topLeft = JoystickMath.clampedCenter(-1f, -1f, 400f, 700f, 140f, 170f, 10f)
        assertEquals(80f, topLeft.x, 0.001f)
        assertEquals(95f, topLeft.y, 0.001f)

        val bottomRight = JoystickMath.clampedCenter(2f, 2f, 400f, 700f, 140f, 170f, 10f)
        assertEquals(320f, bottomRight.x, 0.001f)
        assertEquals(605f, bottomRight.y, 0.001f)
    }
}
