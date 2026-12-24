package com.anyremote.app.stream

/// Something 编辑布局 orders, hides and adds back. The ids are what the phone keeps; the iPhone app
/// has the same ones and the same rules (StreamBar.swift).
interface EditableItem {
    val id: String
    val title: String
    val note: String?

    /// Not shown until added.
    val startsHidden: Boolean
}

/// A button of the row under a remote screen (StreamScreen). 返回 isn't one: it always stays.
enum class StreamBarItem(
    override val id: String, override val title: String, override val note: String? = null, override val startsHidden: Boolean = false,
) : EditableItem {
    // In the order the row has until it is edited. Those that start hidden among them are then
    // elsewhere: 分屏 in 切换, 鼠标 in 显示, and 快捷键 come with the keyboard.
    APPS("apps", "切换"),
    DISPLAY("display", "显示"),
    MOUSE("mouse", "鼠标", "不单独放时在「显示」里", true),
    KEYS("keys", "快捷键", "不单独放时，打字时就在键盘上方", true),
    SPLIT("split", "分屏", "不单独放时在「切换」里", true),
    FILES("files", "传文件"),
    SKYDIVE("skydive", "Skydive", "看装有 Skydive 的 Mac 桌面时才有"),
    VOICE("voice", "说话", "电脑支持时才有"),
    KEYBOARD("keyboard", "键盘"),
    // Not in the row until added.
    PASTE("paste", "粘贴", "把手机剪贴板粘贴到电脑", true),
    ENTER("enter", "回车", null, true),
    RIGHT_CLICK("rightClick", "右键", "看整个桌面时才有", true),
    QUALITY("quality", "画质", null, true),
    SOUND("sound", "声音", null, true),
    PRIVACY("privacy", "隐私屏保", "看整个桌面时才有", true),
    HOME("home", "主屏幕", "看单个窗口时才有", true),
    SHARE("share", "分享", "看单个窗口时才有", true),
}

/// A choice in 显示. The iPhone has two more ways for the picture to lie: 掌机半屏 and 90° 满屏.
enum class DisplayItem(override val id: String, override val title: String, val kind: Kind, override val note: String? = null) : EditableItem {
    REFLOW("reflow", "跟随手机", Kind.SHAPE),
    COLUMNS("columns", "等高分栏", Kind.SHAPE),
    FIT_WIDTH("fitWidth", "宽度占满", Kind.SHAPE),
    QUALITY("quality", "画质", Kind.QUALITY),
    SOUND("sound", "声音", Kind.TOGGLE),
    PRIVACY("privacy", "隐私屏保", Kind.TOGGLE, "看整个桌面时才有"),
    NETWORK("network", "网络状态", Kind.TOGGLE),
    HOME("home", "主屏幕", Kind.WINDOW, "看单个窗口时才有"),
    SHARE("share", "分享", Kind.WINDOW, "看单个窗口时才有");

    /// How the picture lies on the phone, one at a time; its quality; what is on or off; what is
    /// done with the window. A line in the menu where one ends and the next begins.
    enum class Kind { SHAPE, QUALITY, TOGGLE, WINDOW }

    override val startsHidden get() = false

    val mode
        get() = when (this) {
            REFLOW -> PortraitMode.REFLOW
            COLUMNS -> PortraitMode.COLUMNS
            FIT_WIDTH -> PortraitMode.FIT_WIDTH
            else -> null
        }
}

/// Which there are, in what order: every known one (all) once, hidden ones keeping their place among
/// the others so that they come back to it.
data class EditableLayout<T : EditableItem>(val all: List<T>, val order: List<T>, val hidden: Set<T>) {
    val visible get() = order.filter { it !in hidden }
    val hiddenItems get() = order.filter { it in hidden }

    /// As it comes.
    val standard get() = EditableLayout(all, all, all.filter { it.startsHidden }.toSet())

    /// Puts the shown ones in this order.
    fun arrange(shown: List<T>): EditableLayout<T> {
        if (shown.size != visible.size || shown.toSet() != visible.toSet()) return this
        val next = shown.iterator()
        return copy(order = order.map { if (it in hidden) it else next.next() })
    }

    /// Moves a shown one by one place, over hidden ones: -1 forward, 1 back.
    fun move(item: T, step: Int): EditableLayout<T> {
        val shown = visible.toMutableList()
        val i = shown.indexOf(item)
        if (i < 0 || i + step !in shown.indices) return this
        shown[i] = shown[i + step].also { shown[i + step] = item }
        return arrange(shown)
    }

    fun hide(item: T) = copy(hidden = hidden + item)
    fun show(item: T) = copy(hidden = hidden - item)

    /// "apps,-split,keys": the order, hidden ones marked with a minus. Empty while it is as it comes.
    val saved: String
        get() = if (this == standard) "" else order.joinToString(",") { (if (it in hidden) "-" else "") + it.id }

    companion object {
        /// Reads it back. One added to the app since then comes after the one it follows as they
        /// come, shown unless it starts hidden; one the app no longer has is left out.
        fun <T : EditableItem> of(all: List<T>, saved: String): EditableLayout<T> {
            val order = mutableListOf<T>()
            val hidden = mutableSetOf<T>()
            for (part in saved.split(",")) {
                val item = all.firstOrNull { it.id == part.removePrefix("-") } ?: continue
                if (item in order) continue
                order += item
                if (part.startsWith("-")) hidden += item
            }
            all.forEachIndexed { i, item ->
                if (item in order) return@forEachIndexed
                order.add(if (i > 0) order.indexOf(all[i - 1]) + 1 else 0, item)
                if (item.startsHidden) hidden += item
            }
            return EditableLayout(all, order, hidden)
        }
    }
}

/// 大按钮: the row under a remote screen with wider buttons and larger names, in as many lines as they
/// take. The same rules as the iPhone app's (StreamBar.swift).
object BigBar {
    const val KEY = "streamBigButtons"
    /// Until it is turned off.
    const val STANDARD = true
    const val NOTE = "底部的按钮更大，放不下就排成两行"

    /// The least width of a button, and how tall a line is, in dp.
    const val CELL = 56f // six in a line, as the row comes, on a phone 360 wide
    const val LINE = 60f

    /// How many buttons go in a line: as even as can be, so that the last isn't left with one.
    fun columns(count: Int, width: Float): Int {
        val fit = maxOf(1, (width / CELL).toInt())
        val lines = maxOf(1, (count + fit - 1) / fit)
        return maxOf(1, (count + lines - 1) / lines)
    }
}

object StreamBarLayout {
    /// Not "streamBar", which 0.2.3 kept: its row had 操作 in place of most of these.
    const val KEY = "streamRow"
    fun of(saved: String) = EditableLayout.of(StreamBarItem.entries, saved)
}

object DisplayLayout {
    const val KEY = "streamDisplay"
    fun of(saved: String) = EditableLayout.of(DisplayItem.entries, saved)
}
