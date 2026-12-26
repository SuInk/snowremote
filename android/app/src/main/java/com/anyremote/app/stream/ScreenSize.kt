package com.anyremote.app.stream

/// 自定义: the size, in points, that the computer's screen has while the phone watches it. Kept as
/// "1440x900". The iPhone app has the same (ScreenSize.swift).
data class ScreenSize(val width: Int, val height: Int) {
    val saved get() = "${width}x$height"
    val title get() = "$width × $height"

    companion object {
        val COMMON = listOf(ScreenSize(1280, 800), ScreenSize(1440, 900), ScreenSize(1600, 1000), ScreenSize(1920, 1080), ScreenSize(1024, 768))
        val STANDARD = COMMON[1]

        /// What a side can be (platform.ExactScreenSize).
        val SIDES = 560..1920

        /// The size typed in, null when it can't be had. Even sides, as the computer makes them.
        fun typed(width: String, height: String): ScreenSize? {
            val w = width.toIntOrNull()?.takeIf { it in SIDES } ?: return null
            val h = height.toIntOrNull()?.takeIf { it in SIDES } ?: return null
            return ScreenSize(w and 1.inv(), h and 1.inv())
        }

        fun of(saved: String?): ScreenSize = saved.orEmpty().split("x").let { if (it.size == 2) typed(it[0], it[1]) else null } ?: STANDARD
    }
}
