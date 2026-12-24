package com.anyremote.app.stream

import kotlin.math.abs

/// A finger slid to move the caret, turned into arrow keys for the computer, as sliding on the
/// iPhone keyboard's space bar is (CaretSlide.swift, the same rules). Android keyboards say nothing
/// of such a slide while the text box is empty, so it's the box itself that is slid on. In dp.
class CaretSlide(private var x: Float, private var y: Float) {
    private var restX = 0f
    private var restY = 0f

    /// The arrow keys for the finger's move to here, in order. What falls short of a step counts
    /// towards the next, so neither a slow slide nor a quick one loses any of its way.
    fun move(toX: Float, toY: Float): List<String> {
        restX += toX - x
        restY += toY - y
        x = toX
        y = toY
        val across = (restX / LETTER).toInt()
        val down = (restY / LINE).toInt()
        restX -= across * LETTER
        restY -= down * LINE
        // A step one way drops what had gathered the other way: a finger sliding along a line
        // always slants a little, and mustn't end up on the next one.
        if (abs(across) > abs(down)) restY = 0f else if (down != 0) restX = 0f
        return List(abs(down)) { if (down < 0) "up" else "down" } + List(abs(across)) { if (across < 0) "left" else "right" }
    }

    companion object {
        /// How far the finger goes for one letter, and for one line.
        const val LETTER = 9f
        const val LINE = 24f
    }
}
