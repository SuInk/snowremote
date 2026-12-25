package com.anyremote.app.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.feedbackContactOk
import com.anyremote.app.core.sendFeedback
import kotlinx.coroutines.launch

private val kinds = listOf("bug" to "问题反馈", "feature" to "功能建议", "other" to "其他")

/// 设置 › 反馈, as on the iPhone.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun FeedbackPage(model: AppModel, close: () -> Unit) {
    var kind by remember { mutableIntStateOf(0) }
    var message by remember { mutableStateOf("") }
    var contact by remember { mutableStateOf("") }
    var sending by remember { mutableStateOf(false) }
    /// What came of it: "" sent, else why not.
    var result by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val version = appVersion()
    val signedIn = model.account.signedIn
    fun submit() {
        if (!feedbackContactOk(contact, signedIn)) {
            result = "请填写正确的邮箱，方便我们回复你"
            return
        }
        sending = true
        scope.launch {
            result = sendFeedback(
                mapOf(
                    "category" to kinds[kind].first, "message" to message.trim(), "contact" to contact.trim(), "platform" to "android",
                    "version" to version, "device_id" to model.deviceId,
                    "account_id" to if (signedIn) model.account.status?.accountId.orEmpty() else "",
                ),
            ).orEmpty()
            sending = false
        }
    }
    SubPage("反馈", close, action = {
        if (sending) CircularProgressIndicator(Modifier.padding(end = 16.dp).size(20.dp), strokeWidth = 2.dp)
        else TextButton(onClick = ::submit, enabled = message.isNotBlank()) { Text("提交反馈", fontWeight = FontWeight.SemiBold) }
    }) {
        item {
            SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(bottom = 16.dp)) {
                kinds.forEachIndexed { i, k ->
                    SegmentedButton(selected = kind == i, onClick = { kind = i }, shape = SegmentedButtonDefaults.itemShape(i, kinds.size)) { Text(k.second) }
                }
            }
        }
        item {
            Group("") {
                Column(Modifier.padding(16.dp)) {
                    OutlinedTextField(message, { message = it }, label = { Text("反馈内容") }, modifier = Modifier.fillMaxWidth().heightIn(min = 140.dp))
                    OutlinedTextField(
                        contact, { contact = it }, label = { Text(if (signedIn) "联系方式（选填）" else "邮箱（必填）") },
                        placeholder = { Text(if (signedIn) "邮箱或其他联系方式" else "我们会回复到这个邮箱") }, singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email), modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
                    )
                }
            }
            Note("会附带版本、平台和设备 ID（登录后还有账号 ID），方便我们找到问题。")
        }
    }
    result?.let { r ->
        val done = { result = null; if (r.isEmpty()) close() }
        AlertDialog(
            onDismissRequest = done,
            title = { Text(if (r.isEmpty()) "感谢你的反馈！" else "没有提交成功") },
            text = if (r.isEmpty()) null else { { Text(r) } },
            confirmButton = { TextButton(onClick = done) { Text("好的") } },
        )
    }
}
