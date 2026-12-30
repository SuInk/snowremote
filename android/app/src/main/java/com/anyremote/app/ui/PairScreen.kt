package com.anyremote.app.ui

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.matchingDigits
import kotlinx.coroutines.delay

internal val PairGreen = Color(0xFF0A9B70)

@Composable
fun PairScreen(model: AppModel, close: () -> Unit) {
    val group = model.group
    val state = group.state
    val active = state?.phase in listOf("starting", "code", "request", "waiting")
    var input by remember { mutableStateOf("") }
    var edited by remember { mutableStateOf(false) }
    var showHelp by remember { mutableStateOf(false) }
    var copiedSite by remember { mutableStateOf(false) }
    val ctx = LocalContext.current
    val uri = LocalUriHandler.current

    LaunchedEffect(state?.message) { edited = false }
    LaunchedEffect(copiedSite) {
        if (copiedSite) {
            delay(1500)
            copiedSite = false
        }
    }
    DisposableEffect(group) {
        onDispose { group.command("dismiss") }
    }

    Surface(Modifier.fillMaxSize()) {
        Column(
            Modifier.safeDrawingPadding().imePadding().verticalScroll(rememberScrollState()).padding(horizontal = 24.dp, vertical = 16.dp),
            verticalArrangement = Arrangement.spacedBy(18.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            TextButton(onClick = close, modifier = Modifier.align(Alignment.End)) {
                Text(if (active) "取消匹配" else "关闭")
            }

            if (state?.phase == "paired") {
                Icon(Icons.Filled.CheckCircle, null, tint = PairGreen, modifier = Modifier.size(44.dp))
                Text("已关联", style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.SemiBold)
                Text(
                    "回到「电脑」列表选择要控制的电脑即可直接连接。\n以后换网络也能从列表连接，不用重新匹配。",
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                )
                Button(
                    onClick = close,
                    shape = RoundedCornerShape(999.dp),
                    modifier = Modifier.fillMaxWidth().height(46.dp),
                ) { Text("完成", fontWeight = FontWeight.SemiBold) }
            } else if (state?.phase == "waiting") {
                Text("等待对方确认", style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
                Text(
                    "在显示匹配码的设备上核对下方编号，再点「允许关联」。",
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                )
                Surface(shape = RoundedCornerShape(16.dp), color = MaterialTheme.colorScheme.surfaceContainer, modifier = Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                        Text("本机编号", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        Spacer(Modifier.height(4.dp))
                        Text(model.deviceId, style = MaterialTheme.typography.bodyMedium)
                    }
                }
                FilledTonalButton(onClick = close, shape = RoundedCornerShape(999.dp), modifier = Modifier.fillMaxWidth().height(44.dp)) {
                    Text("取消匹配")
                }
            } else if (state != null && state.request.isNotEmpty()) {
                Text("允许加入设备组？", style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
                Text(
                    "核对名称和设备编号，只允许你正在操作的设备加入。",
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                )
                Surface(shape = RoundedCornerShape(16.dp), color = MaterialTheme.colorScheme.surfaceContainer, modifier = Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                        Text(state.name.ifEmpty { "设备" }, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
                        Spacer(Modifier.height(4.dp))
                        Text(state.request, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
                Button(onClick = { group.command("approve", state.request) }, shape = RoundedCornerShape(999.dp), modifier = Modifier.fillMaxWidth().height(46.dp)) {
                    Text("允许关联")
                }
                OutlinedButton(onClick = { group.command("deny", state.request) }, shape = RoundedCornerShape(999.dp), modifier = Modifier.fillMaxWidth().height(44.dp)) {
                    Text("拒绝", color = MaterialTheme.colorScheme.error)
                }
            } else {
                val showingOwn = (state != null && state.code.length == 6) || (state?.phase == "starting" && input.isEmpty())
                Surface(
                    shape = RoundedCornerShape(10.dp),
                    color = MaterialTheme.colorScheme.surfaceContainerHigh,
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Row(Modifier.padding(3.dp)) {
                        listOf("输入匹配码" to false, "查看本机匹配码" to true).forEach { (label, ownTab) ->
                            val selected = showingOwn == ownTab
                            Surface(
                                shape = RoundedCornerShape(8.dp),
                                color = if (selected) MaterialTheme.colorScheme.surface else Color.Transparent,
                                shadowElevation = if (selected) 1.dp else 0.dp,
                                modifier = Modifier.weight(1f).clickable {
                                    if (ownTab && !showingOwn) {
                                        input = ""
                                        group.command("create")
                                    } else if (!ownTab && showingOwn) {
                                        group.command("dismiss")
                                    }
                                },
                            ) {
                                Text(
                                    label,
                                    style = MaterialTheme.typography.labelLarge,
                                    fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                                    textAlign = TextAlign.Center,
                                    modifier = Modifier.padding(vertical = 8.dp),
                                )
                            }
                        }
                    }
                }

                if (state?.phase == "starting" && input.isEmpty()) {
                    Spacer(Modifier.height(24.dp))
                    CircularProgressIndicator()
                    Text("正在生成匹配码…", color = MaterialTheme.colorScheme.onSurfaceVariant)
                } else if (state != null && state.code.length == 6) {
                    var now by remember { mutableLongStateOf(System.currentTimeMillis() / 1000) }
                    LaunchedEffect(state.expires) {
                        while (now < state.expires) {
                            delay(1000)
                            now = System.currentTimeMillis() / 1000
                        }
                    }
                    val left = (state.expires - now).coerceAtLeast(0)
                    Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text("本机匹配码", style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
                        Text(
                            if (left > 0) "仅可使用一次 · %d:%02d 后过期".format(left / 60, left % 60) else "匹配码已失效",
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    if (left > 0) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            state.code.take(6).forEach { ch ->
                                Surface(
                                    modifier = Modifier.weight(1f).height(58.dp),
                                    shape = RoundedCornerShape(13.dp),
                                    color = MaterialTheme.colorScheme.surfaceContainer,
                                    border = BorderStroke(0.5.dp, MaterialTheme.colorScheme.outlineVariant),
                                ) {
                                    Box(contentAlignment = Alignment.Center) {
                                        Text(
                                            ch.toString(),
                                            fontSize = 28.sp,
                                            fontWeight = FontWeight.SemiBold,
                                            color = MaterialTheme.colorScheme.primary,
                                        )
                                    }
                                }
                            }
                        }
                        Text(
                            "在另一台设备的「关联设备」中输入上方匹配码即可完成关联",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            textAlign = TextAlign.Center,
                        )
                        Text(
                            "重新生成",
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.clickable { group.command("create") },
                        )
                    } else {
                        Surface(shape = RoundedCornerShape(16.dp), color = MaterialTheme.colorScheme.surfaceContainer, modifier = Modifier.fillMaxWidth()) {
                            Text("匹配码已过期，请重新生成", modifier = Modifier.padding(16.dp), textAlign = TextAlign.Center, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        Button(onClick = { group.command("create") }, shape = RoundedCornerShape(999.dp), modifier = Modifier.fillMaxWidth().height(46.dp)) {
                            Text("重新生成", fontWeight = FontWeight.SemiBold)
                        }
                    }
                } else {
                    val sending = state?.phase == "starting"
                    val focusRequester = remember { FocusRequester() }
                    var focused by remember { mutableStateOf(false) }
                    var lastAutoSubmitted by remember { mutableStateOf("") }
                    LaunchedEffect(Unit) { runCatching { focusRequester.requestFocus() } }

                    Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text("请输入另一台设备的匹配码", style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold, textAlign = TextAlign.Center)
                        Text(
                            "在另一台设备的「关联设备」或「设备互联」中查看",
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            textAlign = TextAlign.Center,
                        )
                    }

                    BasicTextField(
                        value = input,
                        onValueChange = { raw ->
                            if (!sending) {
                                val clean = matchingDigits(raw)
                                input = clean
                                if (clean.length < 6) {
                                    lastAutoSubmitted = ""
                                    edited = true
                                } else if (clean.length == 6 && clean != lastAutoSubmitted) {
                                    lastAutoSubmitted = clean
                                    edited = false
                                    group.command("join", clean)
                                }
                            }
                        },
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth().focusRequester(focusRequester).onFocusChanged { focused = it.isFocused },
                        decorationBox = {
                            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                for (i in 0 until 6) {
                                    val isActive = focused && (i == input.length || (input.length == 6 && i == 5))
                                    Surface(
                                        modifier = Modifier.weight(1f).height(56.dp),
                                        shape = RoundedCornerShape(12.dp),
                                        color = MaterialTheme.colorScheme.surfaceContainer,
                                        border = BorderStroke(
                                            if (isActive) 2.dp else 1.dp,
                                            if (isActive) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.outlineVariant,
                                        ),
                                    ) {
                                        Box(contentAlignment = Alignment.Center) {
                                            Text(
                                                if (i < input.length) input[i].toString() else "",
                                                fontSize = 26.sp,
                                                fontWeight = FontWeight.SemiBold,
                                            )
                                        }
                                    }
                                }
                            }
                        },
                    )

                    val errMsg = when {
                        state?.phase == "offline" -> "暂时无法使用匹配码，请稍后重试。同一 Wi-Fi 下仍可直接连接。"
                        !sending && !edited && !state?.message.isNullOrBlank() -> state?.message
                        else -> null
                    }
                    if (sending) {
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                            CircularProgressIndicator(modifier = Modifier.size(14.dp), strokeWidth = 2.dp)
                            Text("正在关联…", color = MaterialTheme.colorScheme.primary, style = MaterialTheme.typography.bodySmall, fontWeight = FontWeight.Medium)
                        }
                    } else if (errMsg != null) {
                        Text(errMsg, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, textAlign = TextAlign.Center)
                    }

                    Row(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
                        Text(
                            "如何找到匹配码",
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            textDecoration = TextDecoration.Underline,
                            modifier = Modifier.clickable { showHelp = !showHelp },
                        )
                        if (input.isNotEmpty() && !sending) {
                            Text("·", color = MaterialTheme.colorScheme.outline)
                            Text(
                                "清空重输",
                                style = MaterialTheme.typography.bodyMedium,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.clickable {
                                    input = ""
                                    lastAutoSubmitted = ""
                                    edited = true
                                },
                            )
                        }
                    }

                    if (showHelp) {
                        Surface(shape = RoundedCornerShape(16.dp), color = MaterialTheme.colorScheme.surfaceContainer, modifier = Modifier.fillMaxWidth()) {
                            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                Text("电脑端：打开「设备互联」→ 本机旁「查看匹配码」", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                Text("手机端：「设置 → 设备互联」→ 本机旁「查看匹配码」", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                                    Text("还没安装？访问 ", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                    Text(
                                        "snowremote.com",
                                        style = MaterialTheme.typography.bodySmall,
                                        fontWeight = FontWeight.SemiBold,
                                        color = MaterialTheme.colorScheme.primary,
                                        modifier = Modifier.clickable { uri.openUri("https://snowremote.com") },
                                    )
                                    Text(" 下载", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                    Spacer(Modifier.weight(1f))
                                    Text(
                                        if (copiedSite) "已复制" else "复制",
                                        style = MaterialTheme.typography.bodySmall,
                                        fontWeight = FontWeight.Medium,
                                        color = MaterialTheme.colorScheme.primary,
                                        modifier = Modifier.clickable {
                                            val cm = ctx.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
                                            cm?.setPrimaryClip(ClipData.newPlainText("URL", "https://snowremote.com"))
                                            copiedSite = true
                                        },
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
