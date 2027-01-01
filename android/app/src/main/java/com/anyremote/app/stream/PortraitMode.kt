package com.anyremote.app.stream

/// How a landscape computer window fits a portrait phone.
enum class PortraitMode(val title: String, val detail: String) {
    REFLOW("跟随手机", "将远端窗口临时适配为手机屏幕比例，退出时自动还原"),
    FIT_WIDTH("跟随电脑", "保持远端原始比例显示完整画面，支持双指缩放"),

    /// The computer's screen at a size picked (ScreenSize): the whole desktop of a Mac only.
    CUSTOM("自定义", "将远端屏幕临时调整为指定分辨率");

    /// The whole desktop's reflow is the computer's screen itself made phone-shaped.
    fun detail(desktop: Boolean) = if (desktop && this == REFLOW) "将远端屏幕临时适配为手机屏幕比例，退出时自动还原" else detail

    companion object {
        /// The ways any window has.
        val GENERAL = listOf(REFLOW, FIT_WIDTH)

        fun of(raw: String?, fallback: PortraitMode) = entries.firstOrNull { it.name == raw } ?: fallback

        /// How a computer's whole desktop opens: as it last did for that computer (own), phone-shaped (跟随手机)
        /// at first. 等高分栏, which there was up to 0.2.7, left the computer's screen as it was.
        fun desktop(own: String?): PortraitMode = if (own == "COLUMNS") FIT_WIDTH else of(own, REFLOW)
    }
}
