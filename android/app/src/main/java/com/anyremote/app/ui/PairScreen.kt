package com.anyremote.app.ui

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import kotlinx.coroutines.delay
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.matchingDigits
import androidx.compose.ui.graphics.Color

internal val PairGreen = Color(0xFF0A9B70)

@Composable
fun PairScreen(model: AppModel, close: () -> Unit) {
    val group = model.group
    val state = group.state
    val active = state?.phase in listOf("starting", "code", "request", "waiting")
    var input by remember { mutableStateOf("") }
    DisposableEffect(group) {
        onDispose { group.command("dismiss") }
    }
    Surface(Modifier.fillMaxSize()) {
        Column(
            Modifier.safeDrawingPadding().imePadding().verticalScroll(rememberScrollState()).padding(24.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            TextButton(onClick = close, modifier = Modifier.align(Alignment.End)) { Text(if (active) "取消匹配" else "完成") }
            Text("关联设备", style = MaterialTheme.typography.headlineMedium)
            if (state?.phase == "paired") {
                Text("已关联", style = MaterialTheme.typography.headlineSmall, color = MaterialTheme.colorScheme.primary)
                Text("回到「电脑」列表，点选要控制的电脑。首次连接会显示新的连接码，两边一致时，在电脑上点「允许」。")
                Text("以后换网络也能从列表连接，不用重新匹配。", color = MaterialTheme.colorScheme.onSurfaceVariant)
            } else if (state?.phase == "starting") {
                CircularProgressIndicator()
                Text("正在连接…")
            } else if (state?.phase == "waiting") {
                Text("等待对方确认", style = MaterialTheme.typography.titleLarge)
                Text("在显示匹配码的设备上核对下方编号，再点「允许关联」。")
                Text("本机编号  " + model.deviceId, style = MaterialTheme.typography.labelLarge)
            } else if (state != null && state.request.isNotEmpty()) {
                Text("核对名称和设备编号，只允许你正在操作的设备加入。")
                Text("允许「${state.name}」加入设备组？")
                Text(state.request, style = MaterialTheme.typography.labelLarge)
                Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    OutlinedButton(onClick = { group.command("deny", state.request) }) { Text("拒绝") }
                    Button(onClick = { group.command("approve", state.request) }) { Text("允许关联") }
                }
            } else if (state != null && state.code.isNotEmpty()) {
                Text("在另一台设备打开「关联设备」，输入下方数字。保持本页打开，回来确认申请。")

                var now by remember { mutableLongStateOf(System.currentTimeMillis() / 1000) }
                LaunchedEffect(state.expires) {
                    while (now < state.expires) { delay(1000); now = System.currentTimeMillis() / 1000 }
                }
                val left = (state.expires - now).coerceAtLeast(0)
                if (left > 0) Text(state.code.chunked(3).joinToString(" "), style = MaterialTheme.typography.displaySmall)
                Text(if (left == 0L) "已过期，请重新生成" else "一次有效，剩余 %d:%02d".format(left / 60, left % 60))
                OutlinedButton(onClick = { group.command("create") }) { Text("重新生成") }
            } else {
                Text("在另一台手机的「设置」→「我的设备」点「查看匹配码」，或在电脑上点「关联设备」→「生成匹配码」。输入后，在出码设备上确认。")
                OutlinedTextField(
                    value = input, onValueChange = { input = matchingDigits(it) },
                    label = { Text("输入对方的 6 位匹配码") }, singleLine = true,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                )
                Button(
                    enabled = input.length == 6,
                    onClick = { group.command("join", input); input = "" },
                    colors = ButtonDefaults.buttonColors(containerColor = PairGreen, contentColor = Color.White),
                    modifier = Modifier.fillMaxWidth().height(52.dp),
                ) { Text("关联设备") }
                if (!state?.message.isNullOrBlank()) Text(state!!.message, color = MaterialTheme.colorScheme.error)
                HorizontalDivider()
                Text("也可以让另一台设备输入本机的匹配码。匹配码 5 分钟内有效，仅可使用一次。", color = MaterialTheme.colorScheme.onSurfaceVariant)
                OutlinedButton(onClick = { group.command("create") }) { Text("查看本机匹配码") }
            }
        }
    }
}
