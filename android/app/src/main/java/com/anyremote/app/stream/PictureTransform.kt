package com.anyremote.app.stream

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.unit.IntSize

/** Translation is measured from the centre of the viewport in screen pixels. */
internal data class PictureTransform(val scale: Float = 1f, val offset: Offset = Offset.Zero) {
    // Decide once at touch slop so a slow pan never turns into a remote drag.
    fun panOnSwipe(held: Boolean) = scale > 1.01f && !held

    fun continuePan(view: IntSize, picture: Size, previous: Offset, current: Offset): PictureTransform =
        if (scale > 1.01f) change(view, picture, current, current - previous, 1f) else this

    fun change(view: IntSize, picture: Size, focus: Offset, pan: Offset, zoom: Float, minimum: Float = 1f): PictureTransform {
        if (picture.width <= 0 || picture.height <= 0 || !zoom.isFinite() || zoom <= 0f) return this
        val next = (scale * zoom).coerceIn(minimum, 5f)
        val anchor = focus - Offset(view.width / 2f, view.height / 2f)
        // The point under the previous midpoint stays under the new one, even at a zoom limit.
        val moved = anchor - (anchor - pan - offset) * (next / scale)
        return PictureTransform(next, Offset(
            ScreenDrag.held(moved.x, picture.width * next, view.width.toFloat()),
            ScreenDrag.held(moved.y, picture.height * next, view.height.toFloat()),
        ))
    }

    fun relative(view: IntSize, picture: Size, at: Offset, clamp: Boolean = false): Offset? {
        if (picture.width <= 0 || picture.height <= 0) return null
        val x = (at.x - view.width / 2f - offset.x) / (picture.width * scale) + 0.5f
        val y = (at.y - view.height / 2f - offset.y) / (picture.height * scale) + 0.5f
        if (!clamp && (x !in 0f..1f || y !in 0f..1f)) return null
        return Offset(x.coerceIn(0f, 1f), y.coerceIn(0f, 1f))
    }

    fun screenPoint(view: IntSize, picture: Size, cursor: Offset): Offset = Offset(
        view.width / 2f + offset.x + (cursor.x - 0.5f) * picture.width * scale,
        view.height / 2f + offset.y + (cursor.y - 0.5f) * picture.height * scale,
    )

    fun followCursor(view: IntSize, picture: Size, cursor: Offset, margin: Float): PictureTransform {
        if (view.width <= 0 || view.height <= 0 || scale <= 1.01f) return this
        val p = screenPoint(view, picture, cursor)
        val dx = ScreenDrag.follow(p.x, 0f, view.width.toFloat(), margin)
        val dy = ScreenDrag.follow(p.y, 0f, view.height.toFloat(), margin)
        if (dx == 0f && dy == 0f) return this
        return copy(offset = Offset(
            ScreenDrag.held(offset.x + dx, picture.width * scale, view.width.toFloat()),
            ScreenDrag.held(offset.y + dy, picture.height * scale, view.height.toFloat()),
        ))
    }

    companion object {
        fun fillScale(view: IntSize, picture: Size): Float {
            if (picture.width <= 0 || picture.height <= 0) return 1f
            return maxOf(view.width / picture.width, view.height / picture.height).coerceIn(1f, 5f)
        }

        fun fit(view: IntSize, frame: IntSize): Size {
            if (frame.width <= 0 || frame.height <= 0) return Size.Zero
            val k = minOf(view.width.toFloat() / frame.width, view.height.toFloat() / frame.height)
            return Size(frame.width * k, frame.height * k)
        }
    }
}
