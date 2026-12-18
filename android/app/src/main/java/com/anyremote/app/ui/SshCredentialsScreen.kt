package com.anyremote.app.ui

import androidx.compose.material3.Switch
import com.anyremote.app.core.UnlockModel
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CenterAlignedTopAppBar
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.anyremote.app.core.AppModel
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json
import mobilecore.Core
import java.text.DateFormat
import java.util.Date

// 设置 › SSH 凭证: what this phone signs in to servers with — its own key, keys added from
// elsewhere, remembered passwords, and servers whose fingerprints it trusts (as on the iPhone).

@Serializable
private data class SshKeyInfo(
    val id: String = "",
    val name: String = "",
    val type: String = "",
    val fingerprint: String = "",
    @SerialName("public_key") val publicKey: String = "",
    val added: Long = 0,
) {
    val isDevice: Boolean get() = id == "device"
}

@Serializable
private data class SshSavedPassword(val id: String = "", val label: String = "", val target: String = "")

@Serializable
private data class SshKnownServer(val server: String = "", val fingerprint: String = "")

private val credJson = Json { ignoreUnknownKeys = true }

private fun <T> decodeList(s: String, ser: kotlinx.serialization.KSerializer<T>): List<T> =
    runCatching { credJson.decodeFromString(ListSerializer(ser), s) }.getOrDefault(emptyList())

/// The row in 设置 that opens the credentials page.
@Composable
fun SshCredentialsEntry(model: AppModel) {
    var open by remember { mutableStateOf(false) }
    Group("") { Row2("凭证", "›", onClick = { open = true }) }
    Text(
        "电脑的登录密码（用来解锁），以及 SSH 的密钥、记住的密码和信任的服务器。",
        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 20.dp),
    )
    if (open) {
        Dialog(onDismissRequest = { open = false }, properties = DialogProperties(usePlatformDefaultWidth = false)) {
            SshCredentialsScreen(model) { open = false }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SshCredentialsScreen(model: AppModel, onClose: () -> Unit) {
    val core = model.core
    var keys by remember { mutableStateOf<List<SshKeyInfo>>(emptyList()) }
    var passwords by remember { mutableStateOf<List<SshSavedPassword>>(emptyList()) }
    var known by remember { mutableStateOf<List<SshKnownServer>>(emptyList()) }
    var version by remember { mutableStateOf(0) }
    var adding by remember { mutableStateOf(false) }
    var removing by remember { mutableStateOf<SshKeyInfo?>(null) }
    var detail by remember { mutableStateOf<SshKeyInfo?>(null) }
    fun load() { version++ }

    LaunchedEffect(version) {
        val c = core ?: return@LaunchedEffect
        withContext(Dispatchers.IO) {
            keys = decodeList(c.sshKeysJSON(), SshKeyInfo.serializer())
            passwords = decodeList(c.sshPasswordsJSON(), SshSavedPassword.serializer())
            known = decodeList(c.sshKnownJSON(), SshKnownServer.serializer())
        }
    }

    BackHandler { if (detail != null) detail = null else onClose() }

    Scaffold(topBar = {
        CenterAlignedTopAppBar(
            title = { Text(detail?.name ?: "凭证", maxLines = 1, overflow = TextOverflow.Ellipsis) },
            navigationIcon = { TextButton(onClick = { if (detail != null) detail = null else onClose() }) { Text("返回") } },
        )
    }) { inner ->
        val pad = PaddingValues(start = 16.dp, end = 16.dp, top = inner.calculateTopPadding() + 8.dp, bottom = 24.dp)
        val d = detail
        if (d != null) {
            LazyColumn(contentPadding = pad) { item { KeyDetail(d) } }
            return@Scaffold
        }
        LazyColumn(contentPadding = pad, modifier = Modifier.fillMaxSize()) {
            item { UnlockPasswordsGroup(model) { onClose() } }
            item {
                Group("密钥") {
                    keys.forEachIndexed { i, k ->
                        if (i > 0) Divider()
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier.fillMaxWidth().clickable { detail = k }.padding(start = 16.dp, end = 4.dp, top = 10.dp, bottom = 10.dp),
                        ) {
                            Column(Modifier.weight(1f)) {
                                Text(if (k.isDevice) "${k.name}（本机）" else k.name)
                                Text(
                                    "${k.type.replace("ssh-", "")} · ${k.fingerprint}",
                                    fontFamily = FontFamily.Monospace, style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis,
                                )
                            }
                            if (!k.isDevice) TextButton(onClick = { removing = k }) { Text("删除", color = MaterialTheme.colorScheme.error) }
                        }
                    }
                    if (keys.isNotEmpty()) Divider()
                    Row2("添加密钥", "＋", color = MaterialTheme.colorScheme.primary, onClick = { adding = true })
                }
                Footer("连接用密钥登录的服务器时，这些密钥都会试一遍。把这台手机的公钥加到服务器的 ~/.ssh/authorized_keys，或添加服务器已经认的私钥。")
            }
            item {
                Group("记住的密码") {
                    if (passwords.isEmpty()) Row2("没有记住的密码", "", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    passwords.forEachIndexed { i, p ->
                        if (i > 0) Divider()
                        ForgetRow(p.label, p.target, mono = false) { core?.setSSHPassword(p.id, ""); load() }
                    }
                }
                Footer("输入密码时选「连接并记住」，下次就不用再输。密码只存在这台手机上，点「忘记」可以删掉。")
            }
            item {
                Group("信任的服务器") {
                    if (known.isEmpty()) Row2("还没有信任的服务器", "", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    known.forEachIndexed { i, s ->
                        if (i > 0) Divider()
                        ForgetRow(s.server, s.fingerprint, mono = true) { core?.forgetSSHKnown(s.server); load() }
                    }
                }
                Footer("第一次连接时核对过指纹的服务器。忘记后，下次连接会重新让你核对。")
            }
        }
    }

    removing?.let { k ->
        AlertDialog(
            onDismissRequest = { removing = null },
            title = { Text("删除密钥「${k.name}」？") },
            text = { Text("只从这台手机上删除，原来的密钥文件不受影响。") },
            confirmButton = { TextButton(onClick = { core?.removeSSHKey(k.id); removing = null; load() }) { Text("删除密钥", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { removing = null }) { Text("取消") } },
        )
    }
    if (adding) AddKeyDialog(core, onDone = { adding = false; load() })
}

@Composable
private fun Footer(text: String) = Text(
    text, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
    modifier = Modifier.padding(start = 16.dp, end = 16.dp, top = 0.dp, bottom = 20.dp).padding(top = 0.dp),
)

@Composable
private fun ForgetRow(title: String, sub: String, mono: Boolean, onForget: () -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(start = 16.dp, end = 4.dp, top = 10.dp, bottom = 10.dp)) {
        Column(Modifier.weight(1f)) {
            Text(title)
            Text(
                sub, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                fontFamily = if (mono) FontFamily.Monospace else null, maxLines = 1, overflow = TextOverflow.Ellipsis,
            )
        }
        TextButton(onClick = onForget) { Text("忘记", color = MaterialTheme.colorScheme.error) }
    }
}

/// A key's public half and fingerprint, to copy.
@Composable
private fun KeyDetail(k: SshKeyInfo) {
    val context = LocalContext.current
    var copied by remember { mutableStateOf(false) }
    Group("公钥") {
        Column(Modifier.padding(12.dp)) {
            SelectionContainer { Text(k.publicKey, fontFamily = FontFamily.Monospace, style = MaterialTheme.typography.bodySmall) }
            Spacer(Modifier.height(8.dp))
            OutlinedButton(onClick = {
                val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                cm.setPrimaryClip(ClipData.newPlainText("SSH 公钥", k.publicKey))
                copied = true
            }) { Text(if (copied) "已复制" else "复制") }
        }
    }
    Footer("把这一行加到服务器的 ~/.ssh/authorized_keys 里，就能用这把密钥登录。")
    Group("详情") {
        Row2("类型", k.type)
        Divider()
        Column(Modifier.padding(horizontal = 16.dp, vertical = 12.dp)) {
            Text("指纹")
            SelectionContainer { Text(k.fingerprint, fontFamily = FontFamily.Monospace, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant) }
        }
        if (k.added > 0) {
            Divider()
            Row2("添加于", DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT).format(Date(k.added * 1000)))
        }
    }
}

/// Adding a private key: pasted or from a file, with its passphrase if it has one.
@Composable
private fun AddKeyDialog(core: Core?, onDone: () -> Unit) {
    val context = LocalContext.current
    var name by remember { mutableStateOf("") }
    var text by remember { mutableStateOf("") }
    var passphrase by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        val s = runCatching { context.contentResolver.openInputStream(uri)?.use { it.readBytes().toString(Charsets.UTF_8) } }.getOrNull()
        if (s == null) error = "读不了这个文件" else {
            text = s
            if (name.isEmpty()) name = uri.lastPathSegment?.substringAfterLast('/') ?: ""
        }
    }
    AlertDialog(
        onDismissRequest = {},
        title = { Text("添加密钥") },
        text = {
            Column {
                OutlinedTextField(name, { name = it }, label = { Text("名字（可不填）") }, singleLine = true, modifier = Modifier.fillMaxWidth())
                Spacer(Modifier.height(8.dp))
                OutlinedTextField(
                    text, { text = it }, label = { Text("私钥") }, textStyle = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                    modifier = Modifier.fillMaxWidth().heightIn(min = 120.dp, max = 200.dp),
                )
                Text("以 -----BEGIN 开头的整段内容，比如电脑上的 ~/.ssh/id_ed25519。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Row {
                    TextButton(onClick = {
                        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                        cm.primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.coerceToText(context)?.let { text = it.toString() }
                    }) { Text("粘贴") }
                    TextButton(onClick = { picker.launch(arrayOf("*/*")) }) { Text("从文件导入") }
                }
                OutlinedTextField(
                    passphrase, { passphrase = it }, label = { Text("密钥的密码（没有就不填）") }, singleLine = true,
                    visualTransformation = PasswordVisualTransformation(), modifier = Modifier.fillMaxWidth(),
                )
                error?.let { Spacer(Modifier.height(6.dp)); Text(it, color = MaterialTheme.colorScheme.error) }
            }
        },
        confirmButton = {
            TextButton(enabled = text.isNotBlank(), onClick = {
                val c = core ?: run { error = "核心未启动"; return@TextButton }
                try { c.addSSHKey(name, text, passphrase); onDone() } catch (e: Exception) { error = e.message ?: "添加失败" }
            }) { Text("添加") }
        },
        dismissButton = { TextButton(onClick = onDone) { Text("取消") } },
    )
}

/// 凭证 › 电脑登录密码: every computer this phone knows, saved or not. A password is saved while connected
/// to that computer (it keeps the password sealed, this phone only the key); taking one away or turning
/// auto-unlock on and off works any time.
@Composable
private fun UnlockPasswordsGroup(model: AppModel, closeCredentials: () -> Unit) {
    val u = model.unlock
    var version by remember { mutableStateOf(0) }
    val entries = remember(version, u.settings) { u.entries() }
    var open by remember { mutableStateOf<UnlockModel.Entry?>(null) }
    Group("电脑登录密码") {
        if (entries.isEmpty()) Row2("还没有连接过电脑", "", color = MaterialTheme.colorScheme.onSurfaceVariant)
        entries.forEachIndexed { i, e ->
            if (i > 0) Divider()
            Row2(e.name, if (e.saved) "已保存" else "未保存", onClick = { open = e })
        }
    }
    Footer("电脑锁屏时，手机用它帮电脑解锁。密码加密存在电脑上，这台手机只留打开它的钥匙。")
    val e = open ?: return
    val here = model.connection.connected && model.connection.host.hostId == e.hostId
    AlertDialog(
        onDismissRequest = { open = null },
        title = { Text(e.name) },
        text = {
            Column {
                Text(if (e.saved) "密码已保存" else "密码未保存")
                if (!here) {
                    Spacer(Modifier.height(8.dp))
                    Text("连上这台电脑后才能保存或修改密码：密码要交给电脑加密保管。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                if (e.saved) {
                    Spacer(Modifier.height(8.dp))
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text("锁屏时自动解锁", modifier = Modifier.weight(1f))
                        Switch(checked = e.auto, onCheckedChange = { u.setAuto(e.hostId, it); version++; open = e.copy(auto = it) })
                    }
                    TextButton(onClick = { u.forget(e.hostId); version++; open = null }) { Text("删除保存的密码", color = MaterialTheme.colorScheme.error) }
                }
            }
        },
        confirmButton = {
            if (here && u.settings.canUnlock) {
                TextButton(onClick = { open = null; closeCredentials(); u.sheet = true }) { Text(if (e.saved) "修改密码" else "保存密码") }
            }
        },
        dismissButton = { TextButton(onClick = { open = null }) { Text("完成") } },
    )
}
