package com.anyremote.app.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.FeedbackDraft
import com.anyremote.app.core.NO_NETWORK
import com.anyremote.app.core.feedbackContactOk
import com.anyremote.app.core.feedbackText
import com.anyremote.app.core.sendFeedback
import kotlinx.coroutines.launch

private val kinds = listOf("bug" to "问题反馈", "feature" to "功能建议", "other" to "其他")

/// The small way out under a connection that failed or never comes up.
@Composable
internal fun FeedbackLink(text: String = "仍有问题？反馈给我们", modifier: Modifier = Modifier, color: Color = MaterialTheme.colorScheme.onSurfaceVariant, open: () -> Unit) {
    TextButton(onClick = open, modifier = modifier) { Text(text, style = MaterialTheme.typography.bodySmall, color = color) }
}

/// That way out while connecting goes on without end.
@Composable
fun StuckFeedback(model: AppModel, text: String, modifier: Modifier = Modifier, color: Color = MaterialTheme.colorScheme.onSurfaceVariant) {
    var open by remember { mutableStateOf(false) }
    if (open) FeedbackPage(model, message = "一直在连接，连不上电脑。", report = remember { model.connectReport }) { open = false }
    FeedbackLink(text, modifier, color) { open = true }
}

/// 设置 › 反馈, as on the iPhone; or 反馈 about a connection, with its first words and how it went filled in.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun FeedbackPage(model: AppModel, message: String = "", report: String = "", close: () -> Unit) {
    val aboutConnection = message.isNotEmpty()
    val prefs = LocalContext.current.getSharedPreferences("anyremote", android.content.Context.MODE_PRIVATE)
    // One that couldn't be sent waits here; it isn't mixed with one about a connection just now.
    val draft = remember { if (aboutConnection) null else FeedbackDraft.decode(prefs.getString(FeedbackDraft.KEY, null)) }
    var kind by remember { mutableIntStateOf(draft?.kind?.coerceIn(kinds.indices) ?: 0) }
    var message by remember { mutableStateOf(draft?.message ?: message) }
    var contact by remember { mutableStateOf(draft?.contact.orEmpty()) }
    val went = draft?.report ?: report
    var withReport by remember { mutableStateOf(true) }
    var sending by remember { mutableStateOf(false) }
    /// What came of it: "" sent, else why not.
    var result by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val version = appVersion()
    val signedIn = model.account.signedIn
    // Whoever comes from a connection that failed isn't held up for an address: the report says what happened.
    val contactOptional = signedIn || aboutConnection || went.isNotEmpty()
    fun submit() {
        if (!feedbackContactOk(contact, contactOptional)) {
            result = "请填写正确的邮箱，方便我们回复你"
            return
        }
        val token = model.announcements.feedbackToken(model.messageIdentity)
        if (token == null) { result = "无法保存回复凭证，请稍后重试"; return }
        sending = true
        val sent = if (withReport) went else ""
        scope.launch {
            val r = sendFeedback(
                mapOf(
                    "inbox_token" to token,
                    "category" to kinds[kind].first, "message" to feedbackText(message.trim(), sent), "contact" to contact.trim(), "platform" to "android",
                    "version" to version, "device_id" to model.deviceId,
                    "account_id" to if (signedIn) model.account.status?.accountId.orEmpty() else "",
                ),
            ).orEmpty()
            when (r) {
                "" -> prefs.edit().remove(FeedbackDraft.KEY).apply()
                NO_NETWORK -> prefs.edit().putString(FeedbackDraft.KEY, FeedbackDraft(kind, message.trim(), contact, sent).encoded()).apply()
            }
            result = if (r == NO_NETWORK) "现在没有网络。这条反馈已经存在手机里，有网后到「设置 › 反馈」里再点「提交反馈」。" else r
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
                        contact, { contact = it }, label = { Text(if (contactOptional) "联系方式（选填）" else "邮箱（必填）") },
                        placeholder = { Text(if (contactOptional) "邮箱或其他联系方式" else "我们会回复到这个邮箱") }, singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email), modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
                    )
                }
            }
            Note("会附带版本、平台和设备 ID（登录后还有账号 ID）")
        }
        if (went.isNotEmpty()) item {
            Group("") {
                Column(Modifier.padding(16.dp)) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier.fillMaxWidth().toggleable(withReport, role = Role.Switch) { withReport = it },
                    ) {
                        Text("附上这次连接的经过", modifier = Modifier.weight(1f))
                        Switch(checked = withReport, onCheckedChange = null)
                    }
                    if (withReport) Text(went, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(top = 10.dp))
                }
            }
            Note("不含电脑名、地址和屏幕内容")
        }
    }
    result?.let { r ->
        NoticeSheet(if (r.isEmpty()) "感谢你的反馈！回复可在本机消息中心查看。" else "没有提交成功", r) { result = null; if (r.isEmpty()) close() }
    }
}
