package com.anyremote.app.stream

import kotlin.math.exp
import kotlin.math.hypot

/// Scroll amounts go to the computer in whole points; what is left over waits for the next one, so
/// a slow drag still scrolls. The iPhone app has the same rules (ScrollMotion.swift).
class ScrollRest {
    private var x = 0f
    private var y = 0f

    /// Adds (dx, dy) and takes out the whole points there are.
    fun take(dx: Float, dy: Float): Pair<Int, Int> {
        x += dx
        y += dy
        val sx = Math.round(x)
        val sy = Math.round(y)
        x -= sx
        y -= sy
        return sx to sy
    }
}

/// A scroll going on after the finger let go, slowing down as on a phone.
class ScrollFling private constructor(private var vx: Float, private var vy: Float) {
    /// How far it goes in the next dt seconds; null once it has come to a stop.
    fun step(dt: Float): Pair<Float, Float>? {
        if (hypot(vx, vy) <= END) return null
        val left = exp(-maxOf(0f, dt) / SLOWDOWN)
        val d = vx * SLOWDOWN * (1 - left) to vy * SLOWDOWN * (1 - left)
        vx *= left
        vy *= left
        return d
    }

    companion object {
        private const val SLOWEST = 150f // points a second: let go slower than this, it stays where it is
        private const val FASTEST = 8000f
        private const val SLOWDOWN = 0.333f // seconds for the speed to fall to about a third
        private const val END = 20f

        /// vx, vy: how fast the finger scrolled, in the window's points a second. Null if too slowly.
        fun of(vx: Float, vy: Float): ScrollFling? {
            val v = hypot(vx, vy)
            if (!v.isFinite() || v < SLOWEST) return null
            val k = minOf(1f, FASTEST / v)
            return ScrollFling(vx * k, vy * k)
        }
    }
}
