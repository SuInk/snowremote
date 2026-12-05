package com.anyremote.app.stream

/// How a landscape computer window fits a portrait phone.
enum class PortraitMode(val title: String, val detail: String) {
    REFLOW("竖屏重排", "把电脑上的窗口调成手机比例，退出时自动还原"),
    COLUMNS("等高分栏", "铺满高度，左右滑动看窗口的不同部分"),
    FIT_WIDTH("宽度占满", "竖着看全貌，双指放大看细节");

    companion object {
        fun of(raw: String?, fallback: PortraitMode) = entries.firstOrNull { it.name == raw } ?: fallback
    }
}
