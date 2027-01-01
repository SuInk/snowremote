package com.anyremote.app.ui

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Lock
import androidx.compose.material.icons.filled.LockOpen
import androidx.compose.material3.Icon
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.HostInfo
import com.anyremote.app.core.UnlockStatus
import com.anyremote.app.core.say
import kotlin.math.exp
import kotlin.math.sin

/// How a locked computer moves, the same in all three apps (lock_motion.go, LockMotion.swift): the lock
/// is still while locked, breathes while unlocking, shakes when that fails, and once unlocked opens,
/// stays a moment and fades as the picture clears. Android turns it all off with its own animations.
object LockMotion {
    const val BREATH = 700 // ms out, and again back in
    const val DIMMED = 0.45f
    const val SHAKE = 440
    const val HOLD = 450L
    const val FADE = 260

    /// How far to the side a failure's shake is (dp), [ms] after it: nothing once it is over.
    fun shakeOffset(ms: Float): Float {
        if (ms < 0 || ms >= SHAKE) return 0f
        val t = ms / 1000.0
        return (sin(t * 44) * exp(-t * 6.5) * 12).toFloat()
    }
}

/// Where the computer's lock is.
enum class LockPhase {
    LOCKED, WORKING, OPENED;

    val title: String
        get() = when (this) {
            LOCKED -> say("电脑已锁屏", "Computer is locked")
            WORKING -> say("正在解锁…", "Unlocking…")
            OPENED -> say("电脑已解锁", "Computer is unlocked")
        }

    companion object {
        /// Opened as soon as the computer says so, in its answer or (a moment later) its state: a banner
        /// on its way out never shows its lock closed again.
        fun of(host: HostInfo?, status: UnlockStatus?) = when {
            host != null && (!host.screenLocked || status?.phase == "done") -> OPENED
            status?.phase == "working" -> WORKING
            else -> LOCKED
        }
    }
}

@Composable
fun LockGlyph(phase: LockPhase, modifier: Modifier = Modifier) {
    val opened = phase == LockPhase.OPENED
    val scale by animateFloatAsState(if (opened) 1.15f else 1f, spring(Spring.DampingRatioMediumBouncy, Spring.StiffnessMedium), label = "lock")
    val color by animateColorAsState(if (opened) Color(0xFF30D158) else Color(0xFFFF9F0A), label = "lock color")
    val dim = if (phase == LockPhase.WORKING) {
        rememberInfiniteTransition(label = "breath").animateFloat(
            1f, LockMotion.DIMMED, infiniteRepeatable(tween(LockMotion.BREATH, easing = FastOutSlowInEasing), RepeatMode.Reverse), label = "breath",
        )
    } else {
        null
    }
    Icon(
        if (opened) Icons.Filled.LockOpen else Icons.Filled.Lock, null, tint = color,
        modifier = modifier.graphicsLayer { scaleX = scale; scaleY = scale; alpha = dim?.value ?: 1f },
    )
}

/// Shakes each time [failures] changes.
@Composable
fun Modifier.lockShake(failures: Int): Modifier {
    val at = remember { Animatable(LockMotion.SHAKE.toFloat()) }
    var seen by remember { mutableIntStateOf(failures) }
    LaunchedEffect(failures) {
        if (failures == seen) return@LaunchedEffect
        seen = failures
        at.snapTo(0f)
        at.animateTo(LockMotion.SHAKE.toFloat(), tween(LockMotion.SHAKE, easing = LinearEasing))
    }
    return graphicsLayer { translationX = LockMotion.shakeOffset(at.value).dp.toPx() }
}
