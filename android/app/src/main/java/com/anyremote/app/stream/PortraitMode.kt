package com.anyremote.app.stream

/// How a landscape computer window fits a portrait phone.
enum class PortraitMode(val title: String, val detail: String) {
    REFLOW("跟随手机", "把电脑上的窗口变成手机屏幕的形状，退出时自动还原"),
    FIT_WIDTH("跟随电脑", "竖着看全貌，双指放大看细节");

    /// The whole desktop's reflow is the computer's screen itself made phone-shaped.
    fun detail(desktop: Boolean) = if (desktop && this == REFLOW) "电脑屏幕临时变成手机的形状，看得更大，退出时自动还原" else detail

    companion object {
        fun of(raw: String?, fallback: PortraitMode) = entries.firstOrNull { it.name == raw } ?: fallback

        /// How a computer's whole desktop opens: as it last did for that computer (own), phone-shaped (跟随手机)
        /// at first. 等高分栏, which there was up to 0.2.7, left the computer's screen as it was.
        fun desktop(own: String?): PortraitMode = if (own == "COLUMNS") FIT_WIDTH else of(own, REFLOW)
    }
}
