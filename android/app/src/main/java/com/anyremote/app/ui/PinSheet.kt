package com.anyremote.app.ui

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.keyframes
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Laptop
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.PairingCode
import com.anyremote.app.core.PinPrompt
import kotlin.math.roundToInt

/// Asks for the pairing code shown on the computer: eight boxes, filled as you type, sent on the
/// eighth character. A wrong code shakes the boxes and says so.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PinSheet(model: AppModel, prompt: PinPrompt) {
    val state = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var raw by remember(prompt.id) { mutableStateOf("") }
    val code = PairingCode.normalize(raw)
    val focus = remember { FocusRequester() }
    val shake = remember { Animatable(0f) }
    val haptic = LocalHapticFeedback.current
    val name = prompt.hostName.ifEmpty { "电脑" }

    LaunchedEffect(prompt.id) {
        focus.requestFocus()
        if (prompt.wrong) {
            haptic.performHapticFeedback(HapticFeedbackType.LongPress)
            shake.animateTo(0f, keyframes {
                durationMillis = 420
                -14f at 60; 12f at 120; -9f at 180; 7f at 240; -4f at 300; 2f at 360
            })
        }
    }
    LaunchedEffect(code) {
        if (code.length == PairingCode.LENGTH) model.submitPin(code, prompt)
    }

    ModalBottomSheet(onDismissRequest = { model.pinPrompt = null }, sheetState = state) {
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            modifier = Modifier.fillMaxWidth().navigationBarsPadding().imePadding().padding(horizontal = 24.dp, vertical = 8.dp),
        ) {
            Surface(shape = CircleShape, color = MaterialTheme.colorScheme.primaryContainer, modifier = Modifier.size(64.dp)) {
                Box(contentAlignment = Alignment.Center) {
                    Icon(Icons.Outlined.Laptop, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(30.dp))
                }
            }
            Spacer(Modifier.height(16.dp))
            Text("输入 $name 上的配对码", style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold, textAlign = TextAlign.Center)
            Spacer(Modifier.height(8.dp))
            Text(
                "在电脑上打开 AnyRemote，「本机被控」页会显示配对码。",
                style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
            )
            Spacer(Modifier.height(28.dp))

            Box(contentAlignment = Alignment.Center) {
                // The field that takes the typing, under the boxes and out of sight.
                BasicTextField(
                    value = raw,
                    onValueChange = { raw = it.take(16) },
                    singleLine = true,
                    textStyle = TextStyle(color = Color.Transparent),
                    cursorBrush = androidx.compose.ui.graphics.SolidColor(Color.Transparent),
                    keyboardOptions = KeyboardOptions(
                        capitalization = KeyboardCapitalization.Characters, autoCorrectEnabled = false,
                        keyboardType = KeyboardType.Ascii, imeAction = ImeAction.Done,
                    ),
                    modifier = Modifier.focusRequester(focus).size(1.dp),
                )
                Row(
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier
                        .offset { IntOffset(shake.value.dp.roundToPx(), 0) }
                        .clickable(interactionSource = remember { MutableInteractionSource() }, indication = null) { focus.requestFocus() },
                ) {
                    for (i in 0 until PairingCode.LENGTH) {
                        if (i == 4) Text("–", color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 2.dp))
                        CodeBox(code.getOrNull(i), active = i == code.length, wrong = prompt.wrong && code.isEmpty())
                    }
                }
            }
            Spacer(Modifier.height(14.dp))
            Text(
                if (prompt.wrong) "配对码不对，或者已经过期。看一眼电脑上现在显示的配对码再试。" else " ",
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error, textAlign = TextAlign.Center,
            )
            Spacer(Modifier.height(20.dp))
            Button(
                onClick = { model.submitPin(code, prompt) },
                enabled = code.length == PairingCode.LENGTH,
                modifier = Modifier.fillMaxWidth().height(50.dp),
            ) { Text("连接") }
            TextButton(onClick = { model.pinPrompt = null }) { Text("取消") }
            Spacer(Modifier.height(8.dp))
        }
    }
}

@Composable
private fun CodeBox(ch: Char?, active: Boolean, wrong: Boolean) {
    val border = when {
        wrong -> MaterialTheme.colorScheme.error
        active -> MaterialTheme.colorScheme.primary
        else -> MaterialTheme.colorScheme.outline
    }
    Box(
        contentAlignment = Alignment.Center,
        modifier = Modifier
            .width(34.dp)
            .height(46.dp)
            .border(if (active || wrong) 2.dp else 1.dp, border, RoundedCornerShape(10.dp)),
    ) {
        Text(ch?.toString() ?: "", fontSize = 22.sp, fontFamily = FontFamily.Monospace, fontWeight = FontWeight.SemiBold)
    }
}

@Suppress("unused")
private fun Float.px() = roundToInt()

/// Waiting for the computer's person to click 允许, with the digits both screens show.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ApprovalSheet(model: AppModel) {
    val c = model.connection
    val state = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    ModalBottomSheet(onDismissRequest = { model.disconnect() }, sheetState = state) {
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            modifier = Modifier.fillMaxWidth().padding(horizontal = 24.dp).navigationBarsPadding().padding(bottom = 16.dp),
        ) {
            Icon(Icons.Outlined.Laptop, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(44.dp))
            Spacer(Modifier.height(14.dp))
            Text(
                "请在${c.host.hostname.ifEmpty { "电脑" }}上点「允许」",
                style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold, textAlign = TextAlign.Center,
            )
            Spacer(Modifier.height(14.dp))
            Text(c.approvalCode, fontSize = 40.sp, fontWeight = FontWeight.Bold, fontFamily = FontFamily.Monospace, letterSpacing = 6.sp)
            Spacer(Modifier.height(10.dp))
            Text(
                "电脑上会显示同样的数字。一样就说明连接没有被人从中间截获。",
                style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
            )
            Spacer(Modifier.height(16.dp))
            CircularProgressIndicator(Modifier.size(24.dp), strokeWidth = 2.5.dp)
            Spacer(Modifier.height(20.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp), modifier = Modifier.fillMaxWidth()) {
                OutlinedButton(onClick = { model.disconnect() }, modifier = Modifier.weight(1f)) { Text("取消") }
                OutlinedButton(onClick = { model.usePairingCode() }, modifier = Modifier.weight(1f)) { Text("改用配对码") }
            }
        }
    }
}
