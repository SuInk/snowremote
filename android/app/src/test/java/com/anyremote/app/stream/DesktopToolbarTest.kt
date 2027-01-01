package com.anyremote.app.stream

import com.anyremote.app.ui.DeskTool
import org.junit.Assert.assertEquals
import org.junit.Test

class DesktopToolbarTest {
    @Test fun allToolsRemainReachableAndOrderSurvivesReload() {
        val standard = DeskTool.layout("")
        val empty = standard.visible.fold(standard) { bar, tool -> bar.hide(tool) }
        assertEquals(DeskTool.entries.toList(), DeskTool.layout(empty.saved).hiddenItems)
        val edited = empty.append(DeskTool.KEYBOARD).append(DeskTool.SCREEN).move(DeskTool.SCREEN, -1)
        assertEquals(listOf(DeskTool.SCREEN, DeskTool.KEYBOARD), DeskTool.layout(edited.saved).visible)
        assertEquals(standard, edited.standard)
    }
}
