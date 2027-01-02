package com.anyremote.app.stream

import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PhysicalKeysTest {
    private data class HoldEvent(val name: String, val down: Boolean, val repeat: Boolean)
    private data class ShortcutEvent(val name: String, val mods: List<String>)

    @Test
    fun modifierHoldRepeatAndReleaseAll() {
        val state = PhysicalKeyState()
        val holds = mutableListOf<HoldEvent>()
        val shortcuts = mutableListOf<ShortcutEvent>()
        val onHold = { n: String, d: Boolean, r: Boolean -> holds.add(HoldEvent(n, d, r)); Unit }
        val onShort = { n: String, m: List<String> -> shortcuts.add(ShortcutEvent(n, m)); Unit }

        assertTrue(state.handle(Key.CtrlLeft, KeyEventType.KeyDown, typing = false, hasComposingText = false, onHold, onShort))
        assertTrue(state.handle(Key.CtrlLeft, KeyEventType.KeyDown, typing = false, hasComposingText = false, onHold, onShort))
        assertTrue(state.handle(Key.MetaLeft, KeyEventType.KeyDown, typing = false, hasComposingText = false, onHold, onShort))
        assertEquals(listOf("ctrl", "meta"), state.activeModifiers())

        state.releaseAll(onHold)
        assertTrue(state.activeModifiers().isEmpty())
        assertEquals(
            listOf(
                HoldEvent("ctrl", true, false),
                HoldEvent("ctrl", true, true),
                HoldEvent("meta", true, false),
                HoldEvent("ctrl", false, false),
                HoldEvent("meta", false, false),
            ),
            holds,
        )
        assertTrue(shortcuts.isEmpty())
    }

    @Test
    fun ctrlAndShiftComboForwardsShortcutEvenWhileTyping() {
        val state = PhysicalKeyState()
        val holds = mutableListOf<HoldEvent>()
        val shortcuts = mutableListOf<ShortcutEvent>()
        val onHold = { n: String, d: Boolean, r: Boolean -> holds.add(HoldEvent(n, d, r)); Unit }
        val onShort = { n: String, m: List<String> -> shortcuts.add(ShortcutEvent(n, m)); Unit }

        state.handle(Key.CtrlLeft, KeyEventType.KeyDown, typing = true, hasComposingText = false, onHold, onShort)
        state.handle(Key.ShiftLeft, KeyEventType.KeyDown, typing = true, hasComposingText = false, onHold, onShort)
        assertTrue(state.handle(Key.Z, KeyEventType.KeyDown, typing = true, hasComposingText = false, onHold, onShort))
        assertTrue(state.handle(Key.Z, KeyEventType.KeyUp, typing = true, hasComposingText = false, onHold, onShort))

        assertEquals(listOf(ShortcutEvent("z", listOf("ctrl", "shift"))), shortcuts)
    }

    @Test
    fun plainLettersStayWithImeWhileTyping() {
        val state = PhysicalKeyState()
        val holds = mutableListOf<HoldEvent>()
        val shortcuts = mutableListOf<ShortcutEvent>()
        val onHold = { n: String, d: Boolean, r: Boolean -> holds.add(HoldEvent(n, d, r)); Unit }
        val onShort = { n: String, m: List<String> -> shortcuts.add(ShortcutEvent(n, m)); Unit }

        assertFalse(state.handle(Key.A, KeyEventType.KeyDown, typing = true, hasComposingText = false, onHold, onShort))
        assertFalse(state.handle(Key.Enter, KeyEventType.KeyDown, typing = true, hasComposingText = false, onHold, onShort))
        assertFalse(state.handle(Key.Backspace, KeyEventType.KeyDown, typing = true, hasComposingText = false, onHold, onShort))

        // Navigation & function keys bypass IME when not composing.
        assertTrue(state.handle(Key.Escape, KeyEventType.KeyDown, typing = true, hasComposingText = false, onHold, onShort))
        assertTrue(state.handle(Key.Tab, KeyEventType.KeyDown, typing = true, hasComposingText = false, onHold, onShort))
        assertTrue(state.handle(Key.DirectionRight, KeyEventType.KeyDown, typing = true, hasComposingText = false, onHold, onShort))
        // While IME has composing text, Escape and arrows stay with IME for candidate selection.
        assertFalse(state.handle(Key.Escape, KeyEventType.KeyDown, typing = true, hasComposingText = true, onHold, onShort))
        assertFalse(state.handle(Key.DirectionRight, KeyEventType.KeyDown, typing = true, hasComposingText = true, onHold, onShort))
        assertTrue(state.handle(Key.F5, KeyEventType.KeyDown, typing = true, hasComposingText = true, onHold, onShort))

        assertEquals(
            listOf(
                ShortcutEvent("escape", emptyList()),
                ShortcutEvent("tab", emptyList()),
                ShortcutEvent("right", emptyList()),
                ShortcutEvent("f5", emptyList()),
            ),
            shortcuts,
        )
    }

    @Test
    fun notTypingForwardsNavEnterBackspaceSpace() {
        val state = PhysicalKeyState()
        val shortcuts = mutableListOf<ShortcutEvent>()
        val onHold = { _: String, _: Boolean, _: Boolean -> Unit }
        val onShort = { n: String, m: List<String> -> shortcuts.add(ShortcutEvent(n, m)); Unit }

        assertTrue(state.handle(Key.Spacebar, KeyEventType.KeyDown, typing = false, hasComposingText = false, onHold, onShort))
        assertTrue(state.handle(Key.Enter, KeyEventType.KeyDown, typing = false, hasComposingText = false, onHold, onShort))
        assertTrue(state.handle(Key.Backspace, KeyEventType.KeyDown, typing = false, hasComposingText = false, onHold, onShort))
        assertFalse(state.handle(Key.A, KeyEventType.KeyDown, typing = false, hasComposingText = false, onHold, onShort))

        assertEquals(
            listOf(
                ShortcutEvent("space", emptyList()),
                ShortcutEvent("enter", emptyList()),
                ShortcutEvent("backspace", emptyList()),
            ),
            shortcuts,
        )
    }
}
