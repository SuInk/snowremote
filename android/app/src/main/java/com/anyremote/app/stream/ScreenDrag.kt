package com.anyremote.app.stream

import kotlin.math.abs
import kotlin.math.hypot

/// What one finger dragged over the picture does. Decided once, as the drag starts, and kept until
/// the finger lifts, so a slanting drag never switches between the two. The iPhone app has the same
/// rules (ScreenDrag.swift).
enum class ScreenDrag {
    MOVE_PICTURE,   // sideways across the part of the picture past the screen's sides
    PULL_PICTURE,   // from the top or bottom edge, pulls a vertically overflowing picture back in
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
            return if (most == 0f) 0f else offset.coerceIn(-most, most)
        }

        /// Where a side of the picture `length` long starts in `lo..hi` above the keyboard, starting
        /// from `before` (its start before the keyboard) and moving only as far as needed to keep `tap`
        /// (0–1 along the picture) clear of the edges. Without a tap, stays at `before` (the top, at 1x).
        fun keyboardStart(before: Float, length: Float, lo: Float, hi: Float, tap: Float?, unit: Float = 1f): Float {
            val room = hi - lo
            if (length <= room || room <= 0f) return (lo + hi - length) / 2f
            val start = if (tap == null) {
                before
            } else {
                val bottomMargin = minOf(72f * unit, room * 0.25f)
                val topMargin = minOf(36f * unit, room * 0.15f)
                val y = before + tap * length
                val shift = when {
                    y > hi - bottomMargin -> (hi - bottomMargin) - y
                    y < lo + topMargin -> (lo + topMargin) - y
                    else -> 0f
                }
                before + shift
            }
            return start.coerceIn(hi - length, lo)
        }

        /// Whether a one-finger drag starting at `at` inside `lo..hi` pulls an overflowing picture
        /// back into view (such as pulling a browser's address bar down from above the viewport
        /// while the keyboard is up) instead of scrolling the window's content.
        fun edgePull(
            at: Float, lo: Float, hi: Float,
            along: Float, across: Float,
            startHidden: Boolean, endHidden: Boolean,
            unit: Float = 1f,
        ): Boolean {
            val room = hi - lo
            if (room <= 0f || abs(across) <= abs(along) * 1.2f) return false
            val zone = minOf(56f * unit, room * 0.18f)
            if (across > 0f && startHidden && at <= lo + zone) return true
            if (across < 0f && endHidden && at >= hi - zone) return true
            return false
        }

        /// How far to move the picture along one side of the screen, from lo to hi, so a cursor at
        /// `at` stays `margin` inside it: zoomed in, the picture follows the cursor to the screen's
        /// edges, as a Mac's zoom does.
        fun follow(at: Float, lo: Float, hi: Float, margin: Float): Float {
            val m = minOf(margin, (hi - lo) / 2f)
            return when {
                at < lo + m -> lo + m - at
                at > hi - m -> hi - m - at
                else -> 0f
            }
        }

        /// Where the cursor (0–1 of the picture) goes for a finger's move of d pixels over a picture
        /// shown `shown` pixels long, as on a trackpad: quicker moves go further (speed in dp a
        /// second), and zoomed in it goes slower, to aim at small things.
        fun trackpad(c: Float, d: Float, shown: Float, speed: Float, zoom: Float): Float {
            if (shown <= 0f) return c
            val accel = 1f + minOf(2.5f, speed / 900f)
            val k = 1.3f * accel / maxOf(zoom, 1f)
            return (c + d * k / shown).coerceIn(0f, 1f)
        }
    }
}

/// What two fingers on the picture do, told from how they move from where they came down: together,
/// they pan a magnified picture or scroll at fit size. Apart or closer, they zoom. Two fingers never move quite alike,
/// so scrolling isn't taken for a pinch, nor a pinch for scrolling. Until it is clear nothing moves,
/// and they may still be a tap. The iPhone app has the same rules (ScreenDrag.swift).
internal class TwoFingers {
    enum class Kind { SCROLL, PINCH }

    var kind: Kind? = null
        private set

    /// Which ways a scroll goes: only up and down, or only sideways, when it began nearly so.
    var sideways = true
        private set
    var upDown = true
        private set

    // Only pan the picture if it overflows along the gesture. A trackpad always
    // scrolls at the cursor, even when the picture is magnified.
    fun scrolls(wide: Boolean, tall: Boolean, pointer: Boolean = false): Boolean =
        kind == Kind.SCROLL && (pointer || !(sideways && wide || upDown && tall))

    /// x, y: how far the middle between the fingers has gone, in dp; spread: how much further apart
    /// they are, or closer when negative.
    fun feed(x: Float, y: Float, spread: Float) {
        val far = hypot(x, y)
        val apart = abs(spread)
        when (kind) {
            null -> if (apart >= 12f && apart > far) {
                kind = Kind.PINCH
            } else if (far >= 8f) {
                kind = Kind.SCROLL
                sideways = abs(x) * 2 >= abs(y)
                upDown = abs(y) * 2 >= abs(x)
            }
            Kind.SCROLL -> if (apart >= 36f && apart > far) kind = Kind.PINCH // a pinch that began slanting
            Kind.PINCH -> {}
        }
    }
}

/// The picture area the computer's whole screen is shaped like (跟随手机): the tallest there was at this
/// width. The keyboard, a bar or a second pane take some of the height, which is no new shape for the
/// screen: sent as one, it made the computer's screen nearly square. The iPhone app has the same rules
/// (ScreenDrag.swift).
/// Turned (显示方向), the area is as wide as the phone's is tall.
internal data class DesktopShape(val width: Int = 0, val height: Int = 0, val turned: Boolean = false) {
    /// The shape once the area measures w × h. Even a sliver more counts: it is filled edge to edge.
    /// known: how tall it got at this width before (KnownHeights), so that the computer's screen is the
    /// same each time from the start.
    fun next(w: Int, h: Int, turned: Boolean = false, known: Int = 0): DesktopShape {
        if (w <= 0 || h <= 0) return this
        if (width <= 0 && known > (if (turned) w else h)) return if (turned) DesktopShape(known, h, true) else DesktopShape(w, known)
        val (across, tall) = if (turned) h to w else w to h
        val (wasAcross, wasTall) = if (turned) height to width else width to height
        return if (width <= 0 || turned != this.turned || abs(across - wasAcross) > 2 || tall > wasTall * 1.005f) DesktopShape(w, h, turned) else this
    }
}

/// The tallest picture area there was at each width, kept between runs. For this version of the app
/// only: another may leave the picture less room. The iPhone app has the same (ScreenDrag.swift).
internal class KnownHeights(private val prefs: android.content.SharedPreferences, version: String) {
    private val start = "desktopHeight.$version."

    /// fill: when it goes on under the toolbar (not in 分屏), where it is taller.
    fun height(width: Int, fill: Boolean = false): Int = prefs.getInt(name(width, fill), 0)

    private fun name(width: Int, fill: Boolean) = start + width + if (fill) "f" else ""

    fun keep(shape: DesktopShape, fill: Boolean = false) {
        val (across, tall) = if (shape.turned) shape.height to shape.width else shape.width to shape.height
        if (across <= 0 || height(across, fill) == tall) return
        val edit = prefs.edit()
        prefs.all.keys.filter { it.startsWith("desktopHeight.") && !it.startsWith(start) }.forEach { edit.remove(it) }
        edit.putInt(name(across, fill), tall).apply()
    }
}

/// How much the computer's phone-shaped screen has on it: more makes everything on it smaller. The
/// iPhone app has the same (ScreenDrag.swift).
enum class ScreenRoom(val id: String, val title: String) {
    LARGE("large", "大字"),
    MEDIUM("medium", "适中"),
    WIDE("wide", "更宽");

    /// Single-window logical width in portrait 跟随手机 mode: narrower logical width renders larger text on the phone.
    val windowWidth: Double
        get() = when (this) {
            LARGE -> 420.0
            MEDIUM -> 500.0
            WIDE -> 600.0
        }

    /// Single-window logical height in landscape 跟随手机 mode.
    val windowLandscapeHeight: Double
        get() = when (this) {
            LARGE -> 520.0
            MEDIUM -> 600.0
            WIDE -> 720.0
        }

    /// Minimum text scale floor when an app enforces a wider minimum window width (WideFill).
    val minReadableScale: Float
        get() = when (this) {
            LARGE -> 0.80f
            MEDIUM -> 0.65f
            WIDE -> 0.55f
        }

    /// Target logical window size (points) for single-window 跟随手机 reflow in an oriented viewport.
    fun windowReflow(width: Int, height: Int): Pair<Double, Double> {
        if (width <= 0 || height <= 0) {
            return windowWidth to Math.round(windowWidth * 1.64).toDouble()
        }
        val want = width.toDouble() / height
        return if (want > 1.0) {
            val h = windowLandscapeHeight
            Math.round((h * want).coerceAtMost(1680.0)).toDouble() to h
        } else {
            val w = windowWidth
            val h = Math.round(w / want).toDouble().coerceIn(windowLandscapeHeight, 1360.0)
            w to h
        }
    }

    /// The computer's screen for a picture area of width × height pixels, in points. At 大字 two of its
    /// pixels for each of its points are the phone's own pixels, where that is about 600 points across:
    /// a picture that isn't scaled is as sharp as the phone's own. Other devices get 600.
    fun screen(width: Int, height: Int): Pair<Int, Int> {
        if (width <= 0 || height <= 0) return 0 to 0
        val short = minOf(width, height).toDouble()
        val long = maxOf(width, height).toDouble()
        val native = short / 2
        val base = if (native in 560.0..700.0) native else 600.0
        val across = minOf(
            when (this) {
                LARGE -> base
                MEDIUM -> base * 4 / 3
                WIDE -> base * 5 / 3
            },
            LONGEST * short / long,
        )
        fun even(v: Double) = Math.round(v / 2).toInt() * 2
        val s = even(across)
        val l = minOf(LONGEST.toInt(), even(across * long / short))
        return if (width <= height) s to l else l to s
    }

    companion object {
        /// The longest side the computer makes such a screen (platform.exactScreenMax).
        private const val LONGEST = 1920.0
        fun of(id: String?): ScreenRoom = entries.firstOrNull { it.id == id } ?: LARGE
    }
}

/// 跟随手机 with an app that won't go as narrow as the phone (QQ, for one): the picture
/// fills the screen's height and slides sideways, so that text is as large as in any other app.
/// Showing all of it made text and buttons too small. The iPhone app has the same rules (ScreenDrag.swift).
object WideFill {
    /// The scale that does so, or null when the picture isn't one of these: the phone's own shape, or a
    /// whole monitor. A single window does however wide it is: some can't be sized at all.
    fun scale(width: Float, height: Float, screenWidth: Float, screenHeight: Float, window: Boolean = false): Float? {
        if (width <= 0f || height <= 0f || screenWidth <= 0f || screenHeight <= screenWidth) return null
        val r = (width / height) / (screenWidth / screenHeight)
        return if (r > 1.04f && (window || r <= 2.2f)) screenHeight / height else null
    }

    /// How tall to make a window that stays width points wide, in points: the screen's shape (its size
    /// in dp), but no taller than leaves text readable.
    fun height(width: Float, screenWidth: Float, screenHeight: Float, room: ScreenRoom = ScreenRoom.MEDIUM): Float =
        minOf(width * screenHeight / screenWidth, screenHeight / room.minReadableScale)
}
