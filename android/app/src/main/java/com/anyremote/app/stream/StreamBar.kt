package com.anyremote.app.stream

/// A button of the row under a remote screen (StreamScreen). 返回 isn't one: it always stays.
/// The names are what the phone keeps; the iPhone app has the same rules (StreamBar.swift).
enum class StreamBarItem(val id: String, val title: String, val note: String? = null, val startsHidden: Boolean = true) {
    // In the order the row has until it is edited.
    APPS("apps", "切换", startsHidden = false),
    ACTIONS("actions", "操作", "一直都在，编辑布局在里面", startsHidden = false),
    FILES("files", "传文件", startsHidden = false),
    KEYBOARD("keyboard", "键盘", startsHidden = false),
    // Not in the row until added: all but the last few are in 操作 too.
    MOUSE("mouse", "鼠标", "看整个桌面时才有"),
    VOICE("voice", "说话", "电脑支持时才有"),
    SPLIT("split", "分屏"),
    DISPLAY("display", "显示方式"),
    QUALITY("quality", "画质"),
    SOUND("sound", "声音"),
    PRIVACY("privacy", "隐私屏保", "看整个桌面时才有"),
    HOME("home", "主屏幕", "看单个窗口时才有"),
    SHARE("share", "分享", "看单个窗口时才有"),
    KEYS("keys", "快捷键"),
    PASTE("paste", "粘贴", "把手机剪贴板粘贴到电脑"),
    ENTER("enter", "回车"),
    RIGHT_CLICK("rightClick", "右键", "看整个桌面、用鼠标模式时才有");

    /// 操作 has 编辑布局 in it: hidden, there would be no way back.
    val stays get() = this == ACTIONS

    companion object {
        fun of(id: String) = entries.firstOrNull { it.id == id }
    }
}

/// Which buttons the row has, in what order: every known button once, hidden ones keeping their
/// place among the others so that they come back to it.
data class StreamBarLayout(val order: List<StreamBarItem>, val hidden: Set<StreamBarItem>) {
    val visible get() = order.filter { it !in hidden }
    val hiddenItems get() = order.filter { it in hidden }

    /// Puts the shown buttons in this order.
    fun arrange(shown: List<StreamBarItem>): StreamBarLayout {
        if (shown.size != visible.size || shown.toSet() != visible.toSet()) return this
        val next = shown.iterator()
        return copy(order = order.map { if (it in hidden) it else next.next() })
    }

    /// Moves a shown button by one place, over hidden ones: -1 forward, 1 back.
    fun move(item: StreamBarItem, step: Int): StreamBarLayout {
        val shown = visible.toMutableList()
        val i = shown.indexOf(item)
        if (i < 0 || i + step !in shown.indices) return this
        shown[i] = shown[i + step].also { shown[i + step] = item }
        return arrange(shown)
    }

    fun hide(item: StreamBarItem) = if (item.stays) this else copy(hidden = hidden + item)
    fun show(item: StreamBarItem) = copy(hidden = hidden - item)

    /// "apps,-split,keys": the order, hidden ones marked with a minus. Empty while it is as it comes.
    val saved: String
        get() = if (this == STANDARD) "" else order.joinToString(",") { (if (it in hidden) "-" else "") + it.id }

    companion object {
        const val KEY = "streamBar"
        val STANDARD = StreamBarLayout(StreamBarItem.entries.toList(), StreamBarItem.entries.filter { it.startsHidden }.toSet())

        /// Reads it back. A button added to the app since then comes after the one it follows as
        /// the row comes, shown unless it starts hidden; one the app no longer has is left out.
        fun of(saved: String): StreamBarLayout {
            val order = mutableListOf<StreamBarItem>()
            val hidden = mutableSetOf<StreamBarItem>()
            for (part in saved.split(",")) {
                val item = StreamBarItem.of(part.removePrefix("-")) ?: continue
                if (item in order) continue
                order += item
                if (part.startsWith("-") && !item.stays) hidden += item
            }
            val all = StreamBarItem.entries
            all.forEachIndexed { i, item ->
                if (item in order) return@forEachIndexed
                order.add(if (i > 0) order.indexOf(all[i - 1]) + 1 else 0, item)
                if (item.startsHidden) hidden += item
            }
            return StreamBarLayout(order, hidden)
        }
    }
}
