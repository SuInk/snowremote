package com.anyremote.app.ui

import androidx.compose.foundation.layout.heightIn
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.AddBox
import androidx.compose.material.icons.outlined.MoreHoriz
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.Manifest
import android.app.Activity
import android.speech.RecognizerIntent
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.selection.toggleable
import androidx.compose.ui.semantics.Role
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.ConnectWay
import com.anyremote.app.core.ListSort
import com.anyremote.app.core.ManualOrder
import com.anyremote.app.core.lists
import com.anyremote.app.core.say
import androidx.lifecycle.compose.LifecycleResumeEffect
import com.anyremote.app.core.SshCommandTarget
import com.anyremote.app.core.SshHost
import com.anyremote.app.core.SshSession
import com.anyremote.app.core.VoiceBar
import com.anyremote.app.core.VoiceController
import com.anyremote.app.core.rememberVoiceController
import com.anyremote.app.term.TerminalKeyBar
import com.anyremote.app.term.TerminalView
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

// region The 服务器 list on 设备

/// Servers reached over SSH, under the computers: tap for a terminal, hold to edit or delete.
internal fun orderedServers(model: AppModel, sort: ListSort, query: String = ""): List<SshHost> = model.lists.sorted(
    model.ssh.hosts.filter { it.matches(query) },
    sort, ManualOrder.SERVERS, false, { it.id }, { it.displayTitle },
)

@Composable
internal fun ServersSection(model: AppModel, query: String = "", sort: ListSort = ListSort.MANUAL, plain: Boolean = false) {
    var editing by remember { mutableStateOf<SshHost?>(null) }
    var deleting by remember { mutableStateOf<SshHost?>(null) }
    val hosts = orderedServers(model, sort, query)

    // Only once a server is added: adding one is in the + menu.
    if (hosts.isEmpty()) return
    Text("服务器", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(start = if (plain) 16.dp else 8.dp, top = 20.dp, bottom = 6.dp))
    run {
        // plain: as the cards of 终端, not those of 电脑.
        Surface(shape = RoundedCornerShape(14.dp), color = if (plain) MaterialTheme.colorScheme.surfaceContainer else MaterialTheme.colorScheme.surfaceContainerHighest.copy(alpha = 0.5f), contentColor = MaterialTheme.colorScheme.onSurface, modifier = Modifier.padding(bottom = 12.dp)) {
            Column {
                hosts.forEachIndexed { i, h ->
                    if (i > 0) HorizontalDivider(Modifier.padding(start = 60.dp), color = MaterialTheme.colorScheme.outlineVariant)
                    ServerRow(h, onOpen = { model.ssh.open(h) }, onEdit = { editing = h }, onDelete = { deleting = h })
                }
            }
        }
    }

    editing?.let { h -> SshHostSheet(model, h) { editing = null } }
    deleting?.let { h ->
        AlertDialog(
            onDismissRequest = { deleting = null },
            title = { Text("删除「${h.label}」？") },
            text = { Text("服务器本身不受影响。") },
            confirmButton = {
                TextButton(onClick = { model.ssh.remove(h); deleting = null }) { Text("删除", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { deleting = null }) { Text("取消") } },
        )
    }
}

/// 附近: computers found without SnowRemote, but with screen sharing or SSH on.
@Composable
internal fun FoundServersSection(model: AppModel) {
    val found = model.foundServers
    if (found.isEmpty()) return
    Text("附近", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(start = 8.dp, top = 20.dp, bottom = 6.dp))
    Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainerHighest.copy(alpha = 0.5f), contentColor = MaterialTheme.colorScheme.onSurface, modifier = Modifier.padding(bottom = 12.dp)) {
        Column {
            found.forEachIndexed { i, s ->
                if (i > 0) HorizontalDivider(Modifier.padding(start = 60.dp), color = MaterialTheme.colorScheme.outlineVariant)
                val screen = s.way == ConnectWay.VNC
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.fillMaxWidth().clickable { model.add(s) }.padding(horizontal = 16.dp, vertical = 8.dp).heightIn(min = 48.dp),
                ) {
                    Icon(if (screen) Icons.Outlined.DesktopWindows else Icons.Outlined.Terminal, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(28.dp))
                    Spacer(Modifier.width(16.dp))
                    Column {
                        Text(s.name, style = MaterialTheme.typography.bodyLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(if (screen) "屏幕共享" else "SSH", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
internal fun ServerRow(h: SshHost, onOpen: () -> Unit, onEdit: () -> Unit, onDelete: () -> Unit, edit: RowEdit? = null) {
    var menu by remember(edit != null) { mutableStateOf(false) }
    Box {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .then(if (edit != null) Modifier.toggleable(edit.ticked, role = Role.Checkbox) { edit.toggle() }
                    else Modifier.tapOrHold(onTap = onOpen, onMenu = { menu = true }))
                .padding(start = 16.dp, end = 4.dp, top = 8.dp, bottom = 8.dp).heightIn(min = 48.dp),
        ) {
            if (edit != null) RowTick(edit) else Icon(if (h.isDesktop) Icons.Outlined.DesktopWindows else Icons.Outlined.Terminal, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(28.dp))
            Spacer(Modifier.width(16.dp))
            Column(Modifier.weight(1f)) {
                Text(h.displayTitle, style = MaterialTheme.typography.bodyLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(
                    h.summaryText,
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1, overflow = TextOverflow.Ellipsis,
                )
            }
            if (edit != null) RowHandle(edit, h.displayTitle) else Box {
                val quiet = MaterialTheme.colorScheme.onSurfaceVariant
                IconButton(onClick = { menu = true }) { Icon(Icons.Outlined.MoreHoriz, say("${h.displayTitle} 的更多操作", "More options for ${h.displayTitle}"), tint = quiet) }
                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                    DropdownMenuItem(
                        text = { Text(if (h.isDesktop) "桌面" else "新建终端") },
                        leadingIcon = { Icon(if (h.isDesktop) Icons.Outlined.DesktopWindows else Icons.Outlined.AddBox, null, tint = quiet) },
                        onClick = { menu = false; onOpen() },
                    )
                    DropdownMenuItem(text = { Text("编辑") }, leadingIcon = { Icon(Icons.Outlined.Edit, null, tint = quiet) }, onClick = { menu = false; onEdit() })
                    HorizontalDivider()
                    val red = MaterialTheme.colorScheme.error
                    DropdownMenuItem(text = { Text("删除", color = red) }, leadingIcon = { Icon(Icons.Outlined.Delete, null, tint = red) }, onClick = { menu = false; onDelete() })
                }
            }
        }
    }
}

// endregion

// region Adding and editing a server

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun SshHostSheet(model: AppModel, editing: SshHost?, allowSnowRemote: Boolean = false, showNearby: Boolean = true, title: String? = null, saved: (SshHost) -> Unit = {}, close: () -> Unit) {
    val isNew = editing?.id.isNullOrEmpty()
    val state = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val scope = rememberCoroutineScope()
    var name by remember { mutableStateOf(editing?.name.orEmpty()) }
    var addr by remember { mutableStateOf(editing?.addr.orEmpty()) }
    var kind by remember { mutableStateOf(if (allowSnowRemote && isNew) "snowremote" else (editing?.kind ?: "ssh")) }
    fun defaultPort(k: String) = when (k) { "vnc" -> 5900; "rdp" -> 3389; else -> 22 }
    var port by remember { mutableStateOf((editing?.port?.takeIf { it > 0 } ?: defaultPort(kind)).toString()) }
    var user by remember { mutableStateOf(editing?.user.orEmpty()) }
    var useKey by remember { mutableStateOf(editing?.usesKey ?: true) }
    var error by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var triedSnowRemote by remember { mutableStateOf(false) }
    var keyFile by remember { mutableStateOf("") }
    val c = model.connection
    val snowRemoteConnecting = kind == "snowremote" && triedSnowRemote && c.connecting
    LaunchedEffect(triedSnowRemote, c.phase, kind) {
        if (kind == "snowremote" && triedSnowRemote && c.connected) close()
    }

    /// Fills the form from an ssh command, or user@host:port, in the address.
    fun takeCommand() {
        if (kind != "ssh") return
        val t = SshCommandTarget.parse(addr)
        error = t.message.ifEmpty { null }
        if (!t.ok) return
        addr = t.addr
        if (t.port > 0) port = t.port.toString()
        if (t.user.isNotEmpty()) user = t.user
        keyFile = t.keyFile
        if (keyFile.isNotEmpty()) useKey = true
    }

    fun submit() {
        if (busy || snowRemoteConnecting) return
        error = null
        if (kind == "snowremote") {
            error = model.connectTo(addr, name)
            triedSnowRemote = (error == null)
            return
        }
        takeCommand() // typed rather than pasted
        if (error != null) return
        val p = port.trim().ifEmpty { defaultPort(kind).toString() }.toIntOrNull()
        if (p == null || p !in 1..65535) { error = "端口号须为 1–65535 之间的整数"; return }
        busy = true
        error = null
        scope.launch {
            var kept: SshHost? = null
            val err = model.ssh.save(
                SshHost(id = editing?.id.orEmpty(), name = name.trim(), addr = addr.trim(), port = p, user = user.trim(), auth = if (useKey && kind == "ssh") "key" else "password", kind = kind),
            ) { kept = it }
            busy = false
            if (err == null) { close(); kept?.let(saved) } else error = err
        }
    }

    ModalBottomSheet(onDismissRequest = close, sheetState = state) {
        Column(
            Modifier
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 24.dp)
                .imePadding()
                .navigationBarsPadding()
                .padding(bottom = 16.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                Text(title ?: if (isNew) (if (allowSnowRemote) "手动添加" else "添加电脑") else "编辑", style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
                if (busy || snowRemoteConnecting) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                else TextButton(onClick = { submit() }, enabled = addr.isNotBlank() && (kind == "snowremote" || kind == "vnc" || user.isNotBlank())) {
                    Text(if (kind == "snowremote") "连接" else if (isNew) "添加" else "保存", fontWeight = FontWeight.SemiBold)
                }
            }
            if (isNew && !allowSnowRemote && showNearby) {
                val nearbyComputers = model.computers.second
                val foundServers = model.foundServers
                if (nearbyComputers.isNotEmpty() || foundServers.isNotEmpty()) {
                    Text("局域网发现", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(top = 8.dp, bottom = 6.dp))
                    Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainerHighest.copy(alpha = 0.5f), modifier = Modifier.fillMaxWidth().padding(bottom = 14.dp)) {
                        Column {
                            nearbyComputers.forEachIndexed { i, c ->
                                if (i > 0) HorizontalDivider(Modifier.padding(start = 56.dp), color = MaterialTheme.colorScheme.outlineVariant)
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    modifier = Modifier.fillMaxWidth().clickable { close(); model.switchTo(c) }.padding(horizontal = 14.dp, vertical = 10.dp),
                                ) {
                                    Icon(Icons.Outlined.DesktopWindows, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(24.dp))
                                    Spacer(Modifier.width(12.dp))
                                    Column(Modifier.weight(1f)) {
                                        Text(c.name, style = MaterialTheme.typography.bodyLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                        Text("SnowRemote · ${c.reachText}", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                    }
                                    Text("连接", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.primary)
                                }
                            }
                            foundServers.forEachIndexed { i, s ->
                                if (nearbyComputers.isNotEmpty() || i > 0) HorizontalDivider(Modifier.padding(start = 56.dp), color = MaterialTheme.colorScheme.outlineVariant)
                                val screen = s.way == ConnectWay.VNC
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    modifier = Modifier.fillMaxWidth().clickable { close(); model.add(s) }.padding(horizontal = 14.dp, vertical = 10.dp),
                                ) {
                                    Icon(if (screen) Icons.Outlined.DesktopWindows else Icons.Outlined.Terminal, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(24.dp))
                                    Spacer(Modifier.width(12.dp))
                                    Column(Modifier.weight(1f)) {
                                        Text(s.name, style = MaterialTheme.typography.bodyLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                        Text(if (screen) "屏幕共享 · VNC" else "SSH", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                    }
                                    Text("添加", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.primary)
                                }
                            }
                        }
                    }
                }
            }
            Text(
                when (kind) {
                    "snowremote" -> "输入已打开 SnowRemote 的电脑 IP 或域名（支持局域网、系统 Tailscale 100.x、MagicDNS 等）。"
                    "vnc" -> "连接 macOS「屏幕共享」或 Linux / 树莓派 VNC 远程桌面。"
                    "rdp" -> "连接 Windows 远程桌面（默认端口 3389）。"
                    else -> "无需在服务端安装 SnowRemote，开启 SSH 服务即可连接。"
                },
                style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Spacer(Modifier.height(12.dp))
            val kinds = if (allowSnowRemote && isNew) {
                listOf("snowremote" to "SnowRemote", "ssh" to "SSH", "vnc" to "VNC", "rdp" to "RDP")
            } else {
                listOf("ssh" to "SSH", "vnc" to "VNC", "rdp" to "RDP")
            }
            SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth()) {
                kinds.forEachIndexed { i, (k, label) ->
                    SegmentedButton(
                        selected = kind == k,
                        onClick = {
                            if (k != "snowremote" && (port.trim() == defaultPort(kind).toString() || port.isBlank())) port = defaultPort(k).toString()
                            kind = k
                            error = null
                            triedSnowRemote = false
                        },
                        shape = SegmentedButtonDefaults.itemShape(i, kinds.size),
                    ) { Text(label) }
                }
            }
            Spacer(Modifier.height(12.dp))
            Row(Modifier.fillMaxWidth()) {
                OutlinedTextField(
                    addr, {
                        val pasted = it.length > addr.length + 3
                        addr = it
                        error = null
                        triedSnowRemote = false
                        if (pasted) takeCommand()
                    }, label = { Text("地址") }, singleLine = true, modifier = Modifier.weight(1f),
                    placeholder = { Text(if (kind == "snowremote") "100.101.102.103 或 192.168.1.20" else "192.168.1.20 或 example.com") },
                    keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false, keyboardType = KeyboardType.Uri, imeAction = ImeAction.Next),
                )
                if (kind != "snowremote") {
                    Spacer(Modifier.width(8.dp))
                    OutlinedTextField(
                        port, { port = it.filter(Char::isDigit).take(5) }, label = { Text("端口") }, singleLine = true, modifier = Modifier.width(96.dp),
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number, imeAction = ImeAction.Next),
                    )
                }
            }
            if (kind != "snowremote") {
                Spacer(Modifier.height(8.dp))
                OutlinedTextField(
                    user, { user = it }, label = { Text(if (kind == "vnc") "用户名（连接 Mac 时必填，其他选填）" else "用户名") }, singleLine = true, modifier = Modifier.fillMaxWidth(),
                    keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false, keyboardType = KeyboardType.Ascii, imeAction = ImeAction.Next),
                )
            }
            Spacer(Modifier.height(8.dp))
            OutlinedTextField(
                name, { name = it }, label = { Text("名称（选填）") }, singleLine = true, modifier = Modifier.fillMaxWidth(),
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
            )
            if (kind == "snowremote") {
                Spacer(Modifier.height(8.dp))
                val snowFailed = triedSnowRemote && c.phase == com.anyremote.app.core.ConnectionState.PHASE_FAILED
                when {
                    snowFailed -> AddressConnectionFailure(model)
                    snowRemoteConnecting && c.approvalCode.isNotEmpty() -> Text("核对两端连接码 ${c.approvalCode}，在电脑上点「允许」。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    snowRemoteConnecting -> Text("正在连接电脑…", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    else -> Text("连接成功后会自动记住该电脑。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            } else if (kind == "ssh" && (editing == null || keyFile.isNotEmpty())) {
                Spacer(Modifier.height(8.dp))
                Text(
                    if (keyFile.isNotEmpty()) "该命令使用密钥 $keyFile 登录，请先在「凭证」中导入此密钥。" else "可以直接粘贴整条 ssh 命令",
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            if (kind == "vnc" || kind == "rdp") {
                Spacer(Modifier.height(12.dp))
                Text("密码在连接时输入", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            } else if (kind == "ssh") {
            Spacer(Modifier.height(16.dp))
            Text("登录方式", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Spacer(Modifier.height(6.dp))
            SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth()) {
                SegmentedButton(selected = useKey, onClick = { useKey = true }, shape = SegmentedButtonDefaults.itemShape(0, 2)) { Text("本机密钥") }
                SegmentedButton(selected = !useKey, onClick = { useKey = false }, shape = SegmentedButtonDefaults.itemShape(1, 2)) { Text("密码") }
            }
            Spacer(Modifier.height(12.dp))
            if (useKey) {
                PublicKeyBlock(model)
            } else {
                Text("连接时输入密码，可选择保存在本机。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            }
            error?.let {
                Spacer(Modifier.height(8.dp))
                Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium)
            }
        }
    }
}

/// This phone's public key, to put in the server's authorized_keys, with a copy button.
@Composable
internal fun PublicKeyBlock(model: AppModel) {
    val context = LocalContext.current
    var key by remember { mutableStateOf<String?>(null) }
    var copied by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { key = model.ssh.publicKey() }
    LaunchedEffect(copied) { if (copied) { delay(2000); copied = false } }

    Text("将此公钥添加到服务器的 ~/.ssh/authorized_keys 中", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    Spacer(Modifier.height(6.dp))
    Surface(shape = RoundedCornerShape(10.dp), color = MaterialTheme.colorScheme.surfaceContainerHighest, modifier = Modifier.fillMaxWidth()) {
        Box(Modifier.padding(12.dp)) {
            val k = key
            when {
                k == null -> CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                k.isEmpty() -> Text("无法生成本机密钥", color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
                else -> SelectionContainer {
                    Text(k, fontFamily = FontFamily.Monospace, style = MaterialTheme.typography.bodySmall)
                }
            }
        }
    }
    Spacer(Modifier.height(6.dp))
    OutlinedButton(
        onClick = {
            val k = key ?: return@OutlinedButton
            if (k.isEmpty()) return@OutlinedButton
            val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
            cm.setPrimaryClip(ClipData.newPlainText("SSH 公钥", k))
            copied = true
        },
        enabled = !key.isNullOrEmpty(),
    ) { Text(if (copied) "已复制" else "复制") }
}

// endregion

// region The SSH terminal

/// A server's terminal, full screen on black. Leaving it ends the SSH connection.
@Composable
fun SshTerminalScreen(model: AppModel, s: SshSession) {
    BackHandler { model.ssh.close() }
    // The terminal's input view takes the keyboard; put it away when leaving.
    val hostView = androidx.compose.ui.platform.LocalView.current
    androidx.compose.runtime.DisposableEffect(Unit) {
        onDispose {
            val imm = hostView.context.getSystemService(android.view.inputmethod.InputMethodManager::class.java)
            imm?.hideSoftInputFromWindow(hostView.windowToken, 0)
        }
    }
    var showKey by remember { mutableStateOf(false) }
    LifecycleResumeEffect(s) {
        s.wake()
        onPauseOrDispose {}
    }
    val h = s.host
    val voice = rememberVoiceController()
    val context = LocalContext.current
    val sshSpeechLauncher = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { res ->
        val words = if (res.resultCode == Activity.RESULT_OK) {
            res.data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()
        } else null
        voice.onActivitySpeechResult(words, VoiceController.Target.Ssh, model.core)
    }
    val sshMicPermLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted && !voice.start(VoiceController.Target.Ssh)) {
            runCatching { sshSpeechLauncher.launch(VoiceController.recognizerIntent(context)) }
        }
    }

    LaunchedEffect(s.phase) {
        if (s.phase == SshSession.Phase.CONNECTED) s.terminal.showKeyboard()
    }

    // Nothing under it sets a light-on-dark text colour, so say it here.
    androidx.compose.runtime.CompositionLocalProvider(androidx.compose.material3.LocalContentColor provides Color.White) {
    Column(Modifier.fillMaxSize().background(Color.Black).statusBarsPadding().navigationBarsPadding().imePadding()) {
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(end = 12.dp, top = 2.dp, bottom = 2.dp)) {
            IconButton(onClick = { model.ssh.close() }) { Icon(Icons.AutoMirrored.Filled.ArrowBack, "返回") }
            Column(Modifier.weight(1f)) {
                Text(h.displayTitle, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                val sub = when (s.phase) {
                    SshSession.Phase.WAITING, SshSession.Phase.CONNECTING, SshSession.Phase.RECONNECTING -> h.summaryText
                    SshSession.Phase.CONNECTED -> h.summaryText
                    SshSession.Phase.CLOSED -> "连接已断开"
                    SshSession.Phase.FAILED -> "连接失败"
                }
                Text(sub, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            if (s.phase == SshSession.Phase.CONNECTED) {
                if (voice.canDictate) IconButton(onClick = {
                    if (voice.hasMicPermission()) {
                        if (!voice.start(VoiceController.Target.Ssh)) {
                            runCatching { sshSpeechLauncher.launch(VoiceController.recognizerIntent(context)) }
                        }
                    } else {
                        sshMicPermLauncher.launch(Manifest.permission.RECORD_AUDIO)
                    }
                }) {
                    Icon(Icons.Filled.Mic, say("听写", "Dictate"))
                }
                Box(Modifier.size(7.dp).background(Color(0xFF30D158), RoundedCornerShape(50)))
            }
        }

        if (model.active && s.phase == SshSession.Phase.CONNECTED) {
            var usage by remember(s) { mutableStateOf("") }
            LaunchedEffect(s) {
                while (true) {
                    usage = s.stats().summary()
                    delay(3000)
                }
            }
            if (usage.isNotEmpty()) Text(
                usage, style = MaterialTheme.typography.labelSmall, color = Color.LightGray, maxLines = 1,
                modifier = Modifier.fillMaxWidth().background(Color(0xFF1A1A1A))
                    .horizontalScroll(rememberScrollState()).padding(horizontal = 12.dp, vertical = 6.dp),
            )
        }
        Box(Modifier.weight(1f).fillMaxWidth()) {
            TerminalView(s.terminal, Modifier.fillMaxSize(), hold = !voice.isIdle) { c, r -> s.sized(c, r) }
            when (s.phase) {
                SshSession.Phase.WAITING, SshSession.Phase.CONNECTING -> if (s.ask == null) {
                    CircularProgressIndicator(Modifier.align(Alignment.Center))
                }
                SshSession.Phase.RECONNECTING -> Notice(
                    Modifier.align(Alignment.BottomCenter), null, null,
                ) {
                    CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                    Spacer(Modifier.width(16.dp))
                    Button(onClick = { s.wake() }) { Text("立即重连") }
                    Spacer(Modifier.width(8.dp))
                    OutlinedButton(onClick = { s.stopReconnecting() }) { Text("停止") }
                }
                SshSession.Phase.CLOSED -> Notice(
                    Modifier.align(Alignment.BottomCenter), "连接已断开", s.failure,
                ) { Button(onClick = { s.connect() }) { Text("重新连接") } }
                SshSession.Phase.FAILED -> Notice(
                    Modifier.align(Alignment.Center), "无法连接 ${h.displayTitle}", s.failure,
                ) {
                    Button(onClick = { s.connect() }) { Text("重试") }
                    if (h.usesKey) {
                        Spacer(Modifier.width(8.dp))
                        OutlinedButton(onClick = { showKey = true }) { Text("查看本机公钥") }
                    }
                }
                SshSession.Phase.CONNECTED -> Unit
            }
        }
        if (s.phase == SshSession.Phase.CONNECTED) {
            if (!voice.isIdle) {
                VoiceBar(
                    voice = voice,
                    target = VoiceController.Target.Ssh,
                    core = model.core,
                    showIdleButton = false,
                )
            }
            TerminalKeyBar(s.terminal)
        }
    }
    }

    when (val a = s.ask) {
        is SshSession.Ask.Password -> PasswordDialog(a.message, onCancel = { model.ssh.close() }) { pw, rem -> s.withPassword(pw, rem) }
        is SshSession.Ask.UnknownHost -> AlertDialog(
            onDismissRequest = {},
            title = { Text("核对服务器指纹") },
            text = {
                Column {
                    Text(a.message)
                    Spacer(Modifier.height(12.dp))
                    Fingerprint(a.fingerprint)
                    Spacer(Modifier.height(8.dp))
                    Text("可以在服务器上运行 ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub 对照。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            },
            confirmButton = { TextButton(onClick = { s.trust(a.fingerprint) }) { Text("信任并连接") } },
            dismissButton = { TextButton(onClick = { model.ssh.close() }) { Text("取消") } },
        )
        is SshSession.Ask.HostChanged -> AlertDialog(
            onDismissRequest = {},
            icon = { Icon(Icons.Outlined.WarningAmber, null, tint = MaterialTheme.colorScheme.error) },
            title = { Text("服务器指纹已变更") },
            text = {
                Column {
                    Text(a.message)
                    Spacer(Modifier.height(12.dp))
                    Text("当前指纹", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Spacer(Modifier.height(4.dp))
                    Fingerprint(a.fingerprint)
                }
            },
            confirmButton = {
                TextButton(onClick = { s.forgetKeyAndRetry() }) { Text("忘记旧指纹并重新连接", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { model.ssh.close() }) { Text("取消") } },
        )
        null -> Unit
    }

    if (showKey) {
        AlertDialog(
            onDismissRequest = { showKey = false },
            title = { Text("本机公钥") },
            text = { Column { PublicKeyBlock(model) } },
            confirmButton = { TextButton(onClick = { showKey = false }) { Text("好") } },
        )
    }
}

@Composable
private fun Notice(modifier: Modifier, title: String?, message: String?, actions: @Composable () -> Unit) {
    Surface(shape = RoundedCornerShape(16.dp), color = MaterialTheme.colorScheme.surfaceContainerHighest, modifier = modifier.padding(20.dp)) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.padding(20.dp)) {
            if (title != null) Text(title, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold, textAlign = TextAlign.Center)
            if (!message.isNullOrEmpty()) {
                Spacer(Modifier.height(6.dp))
                Text(message, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center, style = MaterialTheme.typography.bodyMedium)
            }
            if (title != null) Spacer(Modifier.height(14.dp))
            Row(horizontalArrangement = Arrangement.Center, verticalAlignment = Alignment.CenterVertically) { actions() }
        }
    }
}

@Composable
private fun Fingerprint(fp: String) {
    Surface(shape = RoundedCornerShape(8.dp), color = MaterialTheme.colorScheme.surfaceContainerHighest, modifier = Modifier.fillMaxWidth()) {
        SelectionContainer {
            Text(fp, fontFamily = FontFamily.Monospace, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(10.dp))
        }
    }
}

@Composable
private fun PasswordDialog(message: String, onCancel: () -> Unit, onSubmit: (String, Boolean) -> Unit) {
    var pw by remember { mutableStateOf("") }
    AlertDialog(
        onDismissRequest = {},
        title = { Text("输入密码") },
        text = {
            Column {
                Text(message)
                Spacer(Modifier.height(12.dp))
                OutlinedTextField(
                    pw, { pw = it }, label = { Text("密码") }, singleLine = true, modifier = Modifier.fillMaxWidth(),
                    visualTransformation = PasswordVisualTransformation(),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Go),
                    keyboardActions = KeyboardActions(onGo = { if (pw.isNotEmpty()) onSubmit(pw, false) }),
                )
                Spacer(Modifier.height(6.dp))
                Text("密码仅保存在本机", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        },
        confirmButton = {
            Row {
                TextButton(onClick = { onSubmit(pw, false) }, enabled = pw.isNotEmpty()) { Text("连接") }
                TextButton(onClick = { onSubmit(pw, true) }, enabled = pw.isNotEmpty()) { Text("连接并记住") }
            }
        },
        dismissButton = { TextButton(onClick = onCancel) { Text("取消") } },
    )
}

// endregion
