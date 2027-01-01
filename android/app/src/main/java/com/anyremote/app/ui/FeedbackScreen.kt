package com.anyremote.app.ui

import android.app.Application
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import com.anyremote.app.core.FeedbackAttachment
import com.anyremote.app.core.FeedbackLimit
import com.anyremote.app.core.readFeedbackFiles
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
import androidx.compose.ui.platform.LocalUriHandler
import com.anyremote.app.core.say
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
    if (open) FeedbackPage(model, report = remember { model.connectReport }) { open = false }
    FeedbackLink(text, modifier, color) { open = true }
}

/// A non-null report marks feedback opened from a connection failure.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun FeedbackPage(model: AppModel, report: String? = null, close: () -> Unit) {
    val uri = LocalUriHandler.current
    val aboutConnection = report != null
    val prefs = LocalContext.current.getSharedPreferences("anyremote", android.content.Context.MODE_PRIVATE)
    var draft by remember { mutableStateOf(if (aboutConnection) null else FeedbackDraft.decode(prefs.getString(FeedbackDraft.KEY, null))) }
    var ownsDraft by remember { mutableStateOf(false) }
    var kind by remember { mutableIntStateOf(0) }
    var message by remember { mutableStateOf("") }
    var contact by remember { mutableStateOf("") }
    var went by remember { mutableStateOf(report.orEmpty()) }
    var withReport by remember { mutableStateOf(false) }
    var sending by remember { mutableStateOf(false) }
    /// What came of it: "" sent, else why not.
    var result by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val app = LocalContext.current.applicationContext as Application
    var attachments by remember { mutableStateOf(emptyList<FeedbackAttachment>()) }
    var reading by remember { mutableStateOf(false) }
    val busy = sending || reading
    fun addFiles(uris: List<Uri>) {
        if (uris.isEmpty() || busy) return
        reading = true
        scope.launch {
            try {
                attachments = readFeedbackFiles(app, attachments, uris)
            } catch (_: FeedbackLimit) {
                result = say("最多 5 个附件，共 10 MB", "Up to 5 files, 10 MB total.")
            } catch (_: Exception) {
                result = say("无法读取附件，请选择非空文件", "Couldn’t read the attachment. Choose a non-empty file.")
            } finally {
                reading = false
            }
        }
    }
    val photos = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(5), ::addFiles)
    val files = rememberLauncherForActivityResult(ActivityResultContracts.GetMultipleContents(), ::addFiles)
    val version = appVersion()
    val signedIn = model.account.signedIn
    // Whoever comes from a connection that failed isn't held up for an address: the report says what happened.
    val contactOptional = signedIn || aboutConnection || went.isNotEmpty()
    fun submit() {
        if (!feedbackContactOk(contact, contactOptional)) {
            result = "请输入有效的邮箱地址以便接收回复"
            return
        }
        val token = model.announcements.feedbackToken(model.messageIdentity)
        if (token == null) { result = "无法保存回复凭证，请稍后重试"; return }
        sending = true
        val trail = if (withReport) went.ifEmpty { model.connectReport } else ""
        val sent = if (withReport) "Android API ${android.os.Build.VERSION.SDK_INT}\n$trail" else ""
        val submitted = FeedbackDraft(kind, message.trim(), contact, trail)
        scope.launch {
            val r = sendFeedback(
                mapOf(
                    "inbox_token" to token,
                    "category" to kinds[submitted.kind].first, "message" to feedbackText(submitted.message, sent), "contact" to submitted.contact.trim(), "platform" to "android",
                    "version" to version, "device_id" to model.deviceId,
                    "account_id" to if (signedIn) model.account.status?.accountId.orEmpty() else "",
                ),
                files = attachments,
            ).orEmpty()
            when (r) {
                "" -> {
                    attachments = emptyList()
                    if (ownsDraft) prefs.edit().remove(FeedbackDraft.KEY).apply()
                }
                NO_NETWORK -> {
                    prefs.edit().putString(FeedbackDraft.KEY, submitted.encoded()).apply()
                    draft = null
                    ownsDraft = true
                }
            }
            result = if (r == NO_NETWORK) "当前无网络连接。反馈已保存为本地草稿，恢复网络后可在「设置 › 反馈」中点击「恢复草稿」重新提交。" else r
            if (r == NO_NETWORK && attachments.isNotEmpty()) {
                result = result.orEmpty() + say("恢复草稿后请重新选择附件。", " Reattach files after restoring the draft.")
            }
            sending = false
        }
    }
    SubPage("反馈", close, action = {
        if (busy) CircularProgressIndicator(Modifier.padding(end = 16.dp).size(20.dp), strokeWidth = 2.dp)
        else TextButton(onClick = ::submit, enabled = message.isNotBlank()) { Text("提交反馈", fontWeight = FontWeight.SemiBold) }
    }) {
        item {
            draft?.let { saved ->
                if (message.isEmpty() && contact.isEmpty() && !sending) {
                    TextButton(onClick = {
                        kind = saved.kind.coerceIn(kinds.indices)
                        message = saved.message
                        contact = saved.contact
                        went = saved.report
                        withReport = false
                        ownsDraft = true
                        draft = null
                    }) { Text(say("恢复草稿", "Restore draft")) }
                }
            }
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
            attachments.forEachIndexed { index, file ->
                Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text(file.name, modifier = Modifier.weight(1f), maxLines = 2)
                    Text("${(file.data.size + 1023) / 1024} KB", style = MaterialTheme.typography.bodySmall)
                    TextButton(enabled = !busy, onClick = { attachments = attachments.filterIndexed { i, _ -> i != index } }) {
                        Text(say("移除", "Remove"))
                    }
                }
            }
            if (attachments.size < 5) {
                Row(Modifier.padding(horizontal = 8.dp)) {
                    TextButton(enabled = !busy, onClick = {
                        photos.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
                    }) { Text(say("添加图片", "Add images")) }
                    TextButton(enabled = !busy, onClick = { files.launch("*/*") }) { Text(say("添加文件", "Add files")) }
                }
            }
            Note(say("最多 5 个附件，共 10 MB，请先隐去敏感信息。草稿不保存附件。",
                "Up to 5 files, 10 MB total. Remove sensitive information first. Drafts exclude files."))
            Note("提交时将附带应用版本、系统平台与设备 ID（已登录时含账号 ID）")
        }
        item {
            Group("") {
                Column(Modifier.padding(16.dp)) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier.fillMaxWidth().toggleable(withReport, enabled = !sending, role = Role.Switch) { withReport = it },
                    ) {
                        Text(say("提交诊断日志", "Include diagnostic logs"), modifier = Modifier.weight(1f))
                        Switch(checked = withReport, enabled = !sending, onCheckedChange = null)
                    }
                }
            }
        }
        item {
            TextButton(onClick = { uri.openUri("https://github.com/SuInk/snowremote/issues/new") }) {
                Text(say("在 GitHub 提交公开 Issue", "Open a public issue on GitHub"))
            }
        }
    }
    result?.let { r ->
        NoticeSheet(if (r.isEmpty()) "感谢反馈，后续回复可在本机消息中心查看。" else "提交失败", r) { result = null; if (r.isEmpty()) close() }
    }
}
