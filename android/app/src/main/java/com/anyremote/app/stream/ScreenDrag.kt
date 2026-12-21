package com.anyremote.app.stream

import kotlin.math.abs

/// What one finger dragged over the picture does. Decided once, as the drag starts, and kept until
/// the finger lifts, so a slanting drag never switches between the two. The iPhone app has the same
/// rules (ScreenDrag.swift).
enum class ScreenDrag {
    MOVE_PICTURE,   // sideways across the part of the picture past the screen's sides
    SCROLL,         // scrolls the computer's window, both ways
    SCROLL_UP_DOWN; // scrolls it up and down only: zoomed in, sideways is the picture's

    companion object {
        /// dx, dy: how far the finger has gone; wide: the picture is wider than the screen;
        /// zoomed: it was pinched larger.
        fun decide(dx: Float, dy: Float, wide: Boolean, zoomed: Boolean): ScreenDrag = when {
            !wide -> SCROLL
            abs(dx) > abs(dy) * 1.2f -> MOVE_PICTURE
            zoomed -> SCROLL_UP_DOWN
            else -> SCROLL
        }

        /// How far off the middle of the screen a side of the picture may be: up to its own edge,
        /// never showing a gap, and not at all when it is no longer than the screen.
        fun held(offset: Float, length: Float, screen: Float): Float {
            val most = maxOf(0f, (length - screen) / 2f)
            return offset.coerceIn(-most, most)
        }
    }
}
