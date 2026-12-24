package com.anyremote.app.stream

import org.junit.Assert.assertEquals
import org.junit.Test

// The same cases as the iPhone app's CaretSlideTests.swift.
class CaretSlideTest {
    /// The keys for a slide from the origin through these points.
    private fun keys(points: List<Pair<Float, Float>>): List<String> {
        val slide = CaretSlide(0f, 0f)
        return points.flatMap { (x, y) -> slide.move(x, y) }
    }

    @Test
    fun aSlowSlideAndAQuickOneGoAsFar() {
        val slow = keys((1..90).map { it.toFloat() to 0f })
        assertEquals(List(10) { "right" }, slow)
        assertEquals(slow, keys(listOf(90f to 0f)))
        assertEquals(List(5) { "left" }, keys(listOf(-45f to 0f)))
    }

    @Test
    fun upAndDownByLines() {
        assertEquals(listOf("up", "up"), keys(listOf(0f to -50f)))
        assertEquals(listOf("down", "down"), keys((1..50).map { 0f to it.toFloat() }))
    }

    @Test
    fun aSlantingSlideStaysOnItsLine() {
        assertEquals(setOf("right"), keys((1..200).map { it.toFloat() to it * 0.3f }).toSet())
        assertEquals(setOf("down"), keys((1..200).map { it * 0.2f to it.toFloat() }).toSet())
    }

    @Test
    fun aShakingFingerMovesNothing() {
        assertEquals(emptyList<String>(), keys(listOf(4f to 3f, -4f to -3f, 5f to 8f)))
    }
}
