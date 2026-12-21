package com.anyremote.app.stream

/// How a landscape computer window fits a portrait phone.
enum class PortraitMode(val title: String, val detail: String) {
    REFLOW("竖屏重排", "把电脑上的窗口调成手机比例，退出时自动还原"),
    COLUMNS("等高分栏", "铺满高度，左右滑动看窗口的不同部分"),
    FIT_WIDTH("宽度占满", "竖着看全貌，双指放大看细节");

    /// The whole desktop's reflow is the computer's screen itself made phone-shaped.
    fun title(desktop: Boolean) = if (desktop && this == REFLOW) "手机比例" else title
    fun detail(desktop: Boolean) = if (desktop && this == REFLOW) "电脑屏幕临时变成手机的形状，看得更大，退出时自动还原" else detail

    companion object {
        fun of(raw: String?, fallback: PortraitMode) = entries.firstOrNull { it.name == raw } ?: fallback

        /// How a computer's whole desktop opens: its own way (编辑), else the last one used. The screen
        /// as it is unless asked: that shows at once, a phone-shaped one (手机比例) takes seconds.
        /// Phone-shaped kept from when it was the default doesn't count.
        fun desktop(own: String?, last: String?): PortraitMode =
            entries.firstOrNull { it.name == own } ?: of(last, FIT_WIDTH).takeIf { it != REFLOW } ?: FIT_WIDTH
    }
}
