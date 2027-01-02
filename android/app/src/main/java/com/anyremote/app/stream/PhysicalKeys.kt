package com.anyremote.app.stream

import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType

/// The computer's name for an arrow key; null for any other key.
internal fun arrowName(k: Key): String? = when (k) {
    Key.DirectionLeft -> "left"
    Key.DirectionRight -> "right"
    Key.DirectionUp -> "up"
    Key.DirectionDown -> "down"
    else -> null
}

/// The computer's name for a physical modifier key; null for any other key.
/// Uses "meta" (not "cmd") so Windows/Linux hosts treat it as Win/Super while macOS treats it as Command.
internal fun modifierKeyName(k: Key): String? = when (k) {
    Key.CtrlLeft, Key.CtrlRight -> "ctrl"
    Key.ShiftLeft, Key.ShiftRight -> "shift"
    Key.AltLeft, Key.AltRight -> "alt"
    Key.MetaLeft, Key.MetaRight -> "meta"
    else -> null
}

/// Non-character function/navigation keys that should bypass IME even while the hidden text field is active.
internal fun functionOrNavKeyName(k: Key): String? = when (k) {
    Key.Escape -> "escape"
    Key.Tab -> "tab"
    Key.Delete -> "delete"
    Key.MoveHome -> "home"
    Key.MoveEnd -> "end"
    Key.PageUp -> "pageup"
    Key.PageDown -> "pagedown"
    Key.F1 -> "f1"
    Key.F2 -> "f2"
    Key.F3 -> "f3"
    Key.F4 -> "f4"
    Key.F5 -> "f5"
    Key.F6 -> "f6"
    Key.F7 -> "f7"
    Key.F8 -> "f8"
    Key.F9 -> "f9"
    Key.F10 -> "f10"
    Key.F11 -> "f11"
    Key.F12 -> "f12"
    else -> null
}

/// Full protocol key name for physical keyboard shortcuts (when Ctrl/Alt/Meta is held, or outside IME).
internal fun physicalShortcutKeyName(k: Key): String? =
    functionOrNavKeyName(k) ?: arrowName(k) ?: when (k) {
        Key.Enter, Key.NumPadEnter -> "enter"
        Key.Backspace -> "backspace"
        Key.Spacebar -> "space"
        Key.A -> "a"
        Key.B -> "b"
        Key.C -> "c"
        Key.D -> "d"
        Key.E -> "e"
        Key.F -> "f"
        Key.G -> "g"
        Key.H -> "h"
        Key.I -> "i"
        Key.J -> "j"
        Key.K -> "k"
        Key.L -> "l"
        Key.M -> "m"
        Key.N -> "n"
        Key.O -> "o"
        Key.P -> "p"
        Key.Q -> "q"
        Key.R -> "r"
        Key.S -> "s"
        Key.T -> "t"
        Key.U -> "u"
        Key.V -> "v"
        Key.W -> "w"
        Key.X -> "x"
        Key.Y -> "y"
        Key.Z -> "z"
        Key.Zero -> "0"
        Key.One -> "1"
        Key.Two -> "2"
        Key.Three -> "3"
        Key.Four -> "4"
        Key.Five -> "5"
        Key.Six -> "6"
        Key.Seven -> "7"
        Key.Eight -> "8"
        Key.Nine -> "9"
        Key.Minus -> "minus"
        Key.Equals -> "equal"
        Key.LeftBracket -> "bracketleft"
        Key.RightBracket -> "bracketright"
        Key.Backslash -> "backslash"
        Key.Semicolon -> "semicolon"
        Key.Apostrophe -> "quote"
        Key.Comma -> "comma"
        Key.Period -> "period"
        Key.Slash -> "slash"
        Key.Grave -> "backquote"
        else -> null
    }

/// Tracks held physical keyboard modifiers and routes hardware key events for both StreamScreen and
/// DesktopScreen without breaking soft-keyboard / IME text composition.
internal class PhysicalKeyState {
    private val held = LinkedHashSet<String>()

    fun activeModifiers(): List<String> = held.toList()

    fun hasShortcutModifier(): Boolean = held.any { it != "shift" }

    fun releaseAll(onKeyHold: (name: String, down: Boolean, isRepeat: Boolean) -> Unit) {
        if (held.isEmpty()) return
        val toRelease = held.toList()
        held.clear()
        toRelease.forEach { onKeyHold(it, false, false) }
    }

    fun handle(
        key: Key,
        type: KeyEventType,
        typing: Boolean,
        hasComposingText: Boolean,
        onKeyHold: (name: String, down: Boolean, isRepeat: Boolean) -> Unit,
        onShortcut: (name: String, modifiers: List<String>) -> Unit,
    ): Boolean {
        modifierKeyName(key)?.let { mod ->
            return when (type) {
                KeyEventType.KeyDown -> {
                    val repeat = !held.add(mod)
                    onKeyHold(mod, true, repeat)
                    true
                }
                KeyEventType.KeyUp -> {
                    if (held.remove(mod)) onKeyHold(mod, false, false)
                    true
                }
                else -> false
            }
        }

        val name = when {
            hasShortcutModifier() -> physicalShortcutKeyName(key)
            !typing -> functionOrNavKeyName(key) ?: arrowName(key) ?: when (key) {
                Key.Enter, Key.NumPadEnter -> "enter"
                Key.Backspace -> "backspace"
                Key.Spacebar -> "space"
                else -> null
            }
            !hasComposingText -> functionOrNavKeyName(key) ?: arrowName(key)
            else -> when (key) {
                Key.Delete, Key.MoveHome, Key.MoveEnd, Key.PageUp, Key.PageDown,
                Key.F1, Key.F2, Key.F3, Key.F4, Key.F5, Key.F6,
                Key.F7, Key.F8, Key.F9, Key.F10, Key.F11, Key.F12,
                -> functionOrNavKeyName(key)
                else -> null
            }
        } ?: return false

        return when (type) {
            KeyEventType.KeyDown -> {
                onShortcut(name, activeModifiers())
                true
            }
            KeyEventType.KeyUp -> true
            else -> false
        }
    }
}
