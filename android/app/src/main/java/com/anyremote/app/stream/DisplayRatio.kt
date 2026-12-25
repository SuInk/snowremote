package com.anyremote.app.stream

import kotlin.math.roundToLong

/// 画面比例: a shape for the computer's screen, or for one window of it, while the phone watches: a
/// common one, at a size text is easy to read at, or a size typed in. Kept as its size in points,
/// "1280x720". The iPhone app has the same ones (DisplayRatio.swift).
data class DisplayRatio(val title: String, val size: String) {
    companion object {
        val all = listOf(
            DisplayRatio("16:9", "1280x720"),
            DisplayRatio("16:10", "1280x800"),
            DisplayRatio("4:3", "1024x768"),
            DisplayRatio("3:2", "1200x800"),
            DisplayRatio("21:9", "1680x720"),
            DisplayRatio("1:1", "900x900"),
            DisplayRatio("3:4", "768x1024"),
            DisplayRatio("9:16", "720x1280"),
        )

        /// What a side can be: the Mac's virtual screen goes no further (platform.exactScreenMax).
        val sides = 640L..1920L

        fun parse(s: String?): Pair<Long, Long>? =
            s?.split("x")?.mapNotNull { it.toLongOrNull() }?.takeIf { it.size == 2 && it[0] > 0 && it[1] > 0 }?.let { it[0] to it[1] }

        fun isCustom(s: String?) = parse(s) != null && all.none { it.size == s }

        /// "16:9", a size of the user's own as "1440×900", or 原来的.
        fun name(s: String?): String {
            val (w, h) = parse(s) ?: return "原来的"
            return all.firstOrNull { it.size == s }?.title ?: "$w×$h"
        }

        /// The size typed in, "1500x1000", null when it can't be had. Even sides, as the computer makes them.
        fun typed(width: String, height: String): String? {
            val w = width.toLongOrNull()?.takeIf { it in sides } ?: return null
            val h = height.toLongOrNull()?.takeIf { it in sides } ?: return null
            return "${w / 2 * 2}x${h / 2 * 2}"
        }

        /// The size for a window on a screen this big: smaller in the same shape where it wouldn't fit
        /// (the menu bar and the Dock need some of the height).
        fun window(s: String?, screenWidth: Double, screenHeight: Double): Pair<Double, Double>? {
            val (w, h) = parse(s) ?: return null
            val k = if (screenWidth > 0 && screenHeight > 120) minOf(1.0, screenWidth / w, (screenHeight - 100) / h) else 1.0
            return (w * k).roundToLong().toDouble() to (h * k).roundToLong().toDouble()
        }
    }
}
