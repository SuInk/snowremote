package com.anyremote.app.core

/// What a computer's ⋯ opens.
enum class ComputerPlace { DESKTOP, WINDOWS, TERMINALS, NEW_TERMINAL, SEND, CHAT, BROWSE, FORWARDS }

/// What is in a computer's ⋯, in order. Connected or not it is the same list, so that a thing is always
/// found in its place: not connected, picking one connects first. The iPhone app's is the same
/// (ComputerMenu.swift).
enum class ComputerMenuItem(val title: String, val place: ComputerPlace? = null) {
    RECONNECT("重新连接"),
    DESKTOP("桌面", ComputerPlace.DESKTOP), WINDOWS("窗口", ComputerPlace.WINDOWS), TERMINALS("终端", ComputerPlace.TERMINALS),
    SEND("传文件", ComputerPlace.SEND), CHAT("会话", ComputerPlace.CHAT), BROWSE("电脑文件", ComputerPlace.BROWSE),
    FORWARDS("端口转发", ComputerPlace.FORWARDS),
    POWER("电源"), WAKE("唤醒"), EDIT("编辑"), GROUP("移到分组…"), DISCONNECT("断开连接"), FORGET("忘记这台电脑");

    companion object {
        /// live: connected, or on the way. failed: the last try to connect. gui: it has a screen.
        fun sections(live: Boolean, failed: Boolean, gui: Boolean, power: Boolean, wakes: Boolean, saved: Boolean): List<List<ComputerMenuItem>> {
            val use = (if (gui) listOf(DESKTOP, WINDOWS) else emptyList()) + listOf(TERMINALS, SEND, CHAT, BROWSE, FORWARDS) +
                // One place for its power: what it can do while on, waking it while off.
                listOfNotNull(if (live && power) POWER else if (!live && wakes) WAKE else null)
            return listOf(
                listOfNotNull(RECONNECT.takeIf { failed && !live }), use, listOf(EDIT, GROUP),
                listOfNotNull(if (live) DISCONNECT else FORGET.takeIf { saved }),
            ).filter { it.isNotEmpty() }
        }
    }
}
