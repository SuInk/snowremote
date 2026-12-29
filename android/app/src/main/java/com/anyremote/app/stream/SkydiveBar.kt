package com.anyremote.app.stream

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.GraphicEq
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@Composable
internal fun SkydiveBar(model: AppModel, askMic: () -> Unit, close: () -> Unit) {
    val scope = rememberCoroutineScope()
    val focus = LocalFocusManager.current
    var draft by remember { mutableStateOf("") }
    var notice by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf("") }
    val stopColor = Color(0xFFCE3232)

    fun run(action: String) {
        val core = model.core ?: run { notice = "还没有连接电脑"; return }
        val text = if (action == "send") draft else ""
        busy = action
        notice = when (action) {
            "open" -> "正在唤起…"
            "stop" -> "正在停止…"
            else -> "正在发送…"
        }
        scope.launch {
            try {
                withContext(Dispatchers.IO) { core.skydive(action, text) }
                if (action == "send" && draft == text) draft = ""
                if (busy != action) return@launch
                notice = when (action) {
                    "open" -> "原音需在 Mac 选择 AnyRemote Mic"
                    "stop" -> "已请求停止，请确认桌面"
                    else -> "已发送"
                }
            } catch (e: Exception) {
                if (busy != action) return@launch
                notice = e.localizedMessage ?: "请查看 Mac 上的 Skydive"
            }
            busy = ""
        }
    }

    LaunchedEffect(Unit) { run("open") }
    BackHandler { close() }

    Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        IconButton(onClick = close) { Icon(Icons.Filled.Close, "收起 Skydive 控制栏，任务继续", tint = Color.White) }
        TextButton(enabled = busy.isEmpty(), onClick = { run("open") }) { Text("Skydive", color = Color.White) }
        Text(notice, Modifier.weight(1f), color = Color.White, style = MaterialTheme.typography.bodySmall, maxLines = 3)
        Button(
            onClick = { focus.clearFocus(); run("stop") },
            enabled = busy != "stop",
            colors = ButtonDefaults.buttonColors(containerColor = stopColor, contentColor = Color.White),
        ) { Text("停止") }
    }
    Row(
        Modifier.fillMaxWidth().padding(start = 12.dp, end = 12.dp, bottom = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically,
    ) {
        OutlinedTextField(
            value = draft, onValueChange = { draft = it }, enabled = busy != "send",
            placeholder = { Text("给 Skydive 的指令", maxLines = 1) }, maxLines = 3,
            modifier = Modifier.weight(1f),
            colors = OutlinedTextFieldDefaults.colors(
                focusedTextColor = Color.White, unfocusedTextColor = Color.White,
                focusedPlaceholderColor = Color.LightGray, unfocusedPlaceholderColor = Color.LightGray,
            ),
        )
        Button(
            onClick = { focus.clearFocus(); run("send") },
            enabled = busy.isEmpty() && draft.isNotBlank(),
        ) { Text("发送") }
    }
}
