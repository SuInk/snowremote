package com.anyremote.app.ui

import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.indication
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.PressInteraction
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import kotlinx.coroutines.withTimeoutOrNull

/// Tap or hold, on one row: a tap is the row's; held still and let go, its menu. A move before the hold
/// scrolls or pulls the page as usual, and so does a move after the hold began: the menu never takes
/// the touch away from the list.
@Composable
internal fun Modifier.tapOrHold(
    onTap: () -> Unit,
    onMenu: () -> Unit,
    enabled: Boolean = true,
    onClickLabel: String? = null,
    onLift: () -> Unit = {},
): Modifier {
    if (!enabled) return this
    val interaction = remember { MutableInteractionSource() }
    val tap by rememberUpdatedState(onTap)
    val menu by rememberUpdatedState(onMenu)
    val lift by rememberUpdatedState(onLift)
    val label by rememberUpdatedState(onClickLabel)
    val indication = LocalIndication.current
    return this
        .semantics {
            role = Role.Button
            onClick(label = label) {
                tap()
                true
            }
        }
        .indication(interaction, indication)
        .pointerInput(Unit) {
            val slop = viewConfiguration.touchSlop
            awaitEachGesture {
                val down = awaitFirstDown(requireUnconsumed = false)
                if (down.isConsumed) return@awaitEachGesture // on a button of the row: its own
                val press = PressInteraction.Press(down.position)
                interaction.tryEmit(press)
                var outcome = ""
                withTimeoutOrNull(viewConfiguration.longPressTimeoutMillis) {
                    while (outcome.isEmpty()) {
                        val ev = awaitPointerEvent()
                        val ch = ev.changes.firstOrNull { it.id == down.id } ?: break
                        when {
                            !ch.pressed -> outcome = if (ch.isConsumed) "scroll" else "tap"
                            (ch.position - down.position).getDistance() > slop || ch.isConsumed -> outcome = "scroll"
                        }
                    }
                }
                when (outcome) {
                    "tap" -> {
                        interaction.tryEmit(PressInteraction.Release(press))
                        tap()
                    }
                    "scroll" -> interaction.tryEmit(PressInteraction.Cancel(press))
                    else -> { // held
                        lift()
                        var moved = false
                        while (true) {
                            val ev = awaitPointerEvent()
                            val ch = ev.changes.firstOrNull { it.id == down.id } ?: break
                            if (!ch.pressed) break
                            if ((ch.position - down.position).getDistance() > slop || ch.isConsumed) moved = true
                        }
                        if (moved) {
                            interaction.tryEmit(PressInteraction.Cancel(press))
                        } else {
                            interaction.tryEmit(PressInteraction.Release(press))
                            menu()
                        }
                    }
                }
            }
        }
}
