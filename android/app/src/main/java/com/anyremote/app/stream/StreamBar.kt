package com.anyremote.app.stream

/// Something 定制工具栏 orders, hides and adds back. The ids are what the phone keeps; the iPhone app
/// has the same ones and the same rules (StreamBar.swift).
interface EditableItem {
    val id: String
    val title: String
    val note: String?

    /// Not shown until added.
    val startsHidden: Boolean
}

/// A button of the row under a remote screen (StreamScreen). 返回 and 更多 aren't: they always stay.
enum class StreamBarItem(
    override val id: String, override val title: String, override val note: String? = null, override val startsHidden: Boolean = false,
) : EditableItem {
    // In the order the row has until it is edited. Those that start hidden are in 更多 until then,
    // and 快捷键 come with the keyboard too.
    APPS("apps", "应用"),
    DISPLAY("display", "屏幕"),
    MOUSE("mouse", "鼠标", null, true),
    KEYS("keys", "快捷键", null, true),
    SPLIT("split", "分屏", null, true),
    FILES("files", "传文件"),
    SKYDIVE("skydive", "Skydive"),
    MICROPHONE("microphone", "说话"),
    VOICE("voice", "听写"),
    KEYBOARD("keyboard", "键盘"),
    // Not in the row until added.
    ENTER("enter", "回车", null, true),
    RIGHT_CLICK("rightClick", "右键", null, true),
    QUALITY("quality", "画质", null, true),
    PIP("pip", "画中画", null, true),
    SOUND("sound", "声音", null, true),
    NETWORK("network", "网络状态", null, true),
    PRIVACY("privacy", "隐私屏保", null, true),
    HOME("home", "主屏幕", null, true),
    SHARE("share", "分享", null, true);

    val group: BarGroup
        get() = when (this) {
            DISPLAY, QUALITY, PIP -> BarGroup.SCREEN
            APPS, SPLIT, HOME, SHARE -> BarGroup.WINDOW
            MOUSE, RIGHT_CLICK, KEYS, KEYBOARD, VOICE, FILES, SKYDIVE, MICROPHONE, ENTER -> BarGroup.CONTROL
            PRIVACY -> BarGroup.SAFETY
            SOUND, NETWORK -> BarGroup.SOUND_AND_NETWORK
        }
}

/// What 更多 sorts the buttons by.
enum class BarGroup(val title: String) {
    SCREEN("屏幕"), WINDOW("窗口"), CONTROL("操作"), SAFETY("安全"), SOUND_AND_NETWORK("声音网络");

    /// A tile of 更多, with the name of its group over the first one. No item: 定制工具栏.
    data class Cell(val heading: String? = null, val item: StreamBarItem? = null)

    companion object {
        /// 更多's rows of four: a group begins on the row of the one before where all of it fits there.
        fun rows(items: List<StreamBarItem>): List<List<Cell>> {
            val rows = mutableListOf(mutableListOf<Cell>())
            fun add(cells: List<Cell>) {
                if (rows.last().size + minOf(cells.size, 4) > 4) rows += mutableListOf<Cell>()
                cells.forEach {
                    if (rows.last().size == 4) rows += mutableListOf<Cell>()
                    rows.last() += it
                }
            }
            entries.forEach { g -> add(items.filter { it.group == g }.mapIndexed { i, item -> Cell(if (i == 0) g.title else null, item) }) }
            add(listOf(Cell()))
            return rows
        }
    }
}

/// A choice in 屏幕. The iPhone has one more way for the picture to lie: 掌机半屏.
enum class DisplayItem(override val id: String, override val title: String) : EditableItem {
    // How the picture lies on the phone, one of the first two at a time; then the rest of it.
    REFLOW("reflow", "跟随手机"),
    FIT_WIDTH("fitWidth", "跟随电脑"),
    FILL("fill", "铺满"),
    ROOM("room", "大小"),
    TURN("turn", "显示方向"),
    QUALITY("quality", "画质");

    override val note: String? get() = null
    override val startsHidden get() = false

    val mode
        get() = when (this) {
            REFLOW -> PortraitMode.REFLOW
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

    /// Puts some of the shown ones in this order, in the places they have among them: the others, those
    /// with nothing to do on this screen, stay where they are.
    fun rearrange(some: List<T>): EditableLayout<T> {
        val set = some.toSet()
        if (set.size != some.size || !visible.containsAll(set)) return this
        val next = some.iterator()
        return copy(order = order.map { if (it in set) next.next() else it })
    }

    /// Shows one, after all the others.
    fun append(item: T) = copy(order = order - item + item, hidden = hidden - item)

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

object StreamBarLayout {
    /// Not "streamBar", which 0.2.3 kept: its row had 操作 in place of most of these.
    const val KEY = "streamRow"
    fun of(saved: String) = EditableLayout.of(StreamBarItem.entries, saved)
}

object DisplayLayout {
    const val KEY = "streamDisplay"
    fun of(saved: String) = EditableLayout.of(DisplayItem.entries, saved)
}
