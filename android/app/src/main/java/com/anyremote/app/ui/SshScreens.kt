package com.anyremote.app.ui

import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.filled.Bolt
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.outlined.AddBox
import androidx.compose.material.icons.outlined.AutoAwesome
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.Equalizer
import androidx.compose.material.icons.outlined.GridView
import androidx.compose.material.icons.outlined.Key
import androidx.compose.material.icons.outlined.Keyboard
import androidx.compose.material.icons.outlined.KeyboardHide
import androidx.compose.material.icons.outlined.Link
import androidx.compose.material.icons.outlined.MoreHoriz
import androidx.compose.material.icons.outlined.PushPin
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.ui.draw.clip
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.sp
import com.anyremote.app.core.SshSnippet
import com.anyremote.app.core.SshSnippets
import com.anyremote.app.core.SshStats
import com.anyremote.app.stream.BarButton
import com.anyremote.app.stream.Panel
import com.anyremote.app.stream.PanelHeading
import com.anyremote.app.stream.PanelRow
import com.anyremote.app.stream.PanelTile
import com.anyremote.app.term.TermBgColor
import com.anyremote.app.term.TermChromeColor
import com.anyremote.app.term.TerminalFont
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.Manifest
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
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
import androidx.compose.material.icons.filled.ArrowDropDown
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
internal fun SshHostSheet(model: AppModel, editing: SshHost?, allowSnowRemote: Boolean = false, showNearby: Boolean = true, title: String? = null, connectOnSave: Boolean = false, close: () -> Unit) {
    val isNew = editing?.id.isNullOrEmpty()
    val state = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val scope = rememberCoroutineScope()
    var name by remember { mutableStateOf(editing?.name.orEmpty()) }
    var addr by remember { mutableStateOf(editing?.addr.orEmpty()) }
    var kind by remember { mutableStateOf(if (allowSnowRemote && isNew) "snowremote" else (editing?.kind ?: "ssh")) }
    fun defaultPort(k: String) = when (k) { "vnc" -> 5900; "rdp" -> 3389; else -> 22 }
    var port by remember { mutableStateOf((editing?.port?.takeIf { it > 0 } ?: defaultPort(kind)).toString()) }
    var user by remember { mutableStateOf(editing?.user.orEmpty()) }
    var auth by remember { mutableStateOf(if (isNew) "password" else editing?.auth ?: "password") }
    var privateKey by remember(kind, auth) { mutableStateOf("") }
    var passphrase by remember(kind, auth) { mutableStateOf("") }
    var password by remember(kind, auth) { mutableStateOf("") }
    var rememberPassword by remember { mutableStateOf(true) }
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
        if (keyFile.isNotEmpty()) auth = "private"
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
        val login = if (kind == "ssh") auth else "password"
        val secret = if (login == "password") password else ""
        val pem = if (login == "private") privateKey else ""
        val phrase = if (login == "private") passphrase else ""
        val persist = rememberPassword
        busy = true
        error = null
        scope.launch {
            var kept: SshHost? = null
            val err = model.ssh.save(
                SshHost(id = editing?.id.orEmpty(), name = name.trim(), addr = addr.trim(), port = p, user = user.trim(), auth = login, kind = kind),
                pem, phrase,
            ) { kept = it }
            busy = false
            if (err == null) {
                password = ""
                privateKey = ""
                passphrase = ""
                close()
                if (connectOnSave || secret.isNotEmpty() || pem.isNotEmpty()) kept?.let { model.ssh.open(it, secret, persist) }
            } else error = err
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
                Text(title ?: if (isNew) (if (allowSnowRemote) say("手动添加", "Add manually") else say("添加电脑", "Add computer")) else say("编辑", "Edit"), style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
                if (busy || snowRemoteConnecting) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                else TextButton(onClick = { submit() }, enabled = addr.isNotBlank() && (kind == "snowremote" || kind == "vnc" || user.isNotBlank())) {
                    Text(if (kind == "snowremote") say("连接", "Connect") else if (password.isNotEmpty() || privateKey.isNotEmpty()) say("保存并连接", "Save & connect") else if (isNew) say("添加", "Add") else say("保存", "Save"), fontWeight = FontWeight.SemiBold)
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
                    "vnc" -> say("连接 macOS「屏幕共享」或 Linux / 树莓派 VNC 远程桌面。", "Connect to macOS Screen Sharing or a VNC server.")
                    "rdp" -> say("连接 Windows 远程桌面（默认端口 3389）。", "Connect to Windows Remote Desktop (default port 3389).")
                    else -> say("无需在服务端安装 SnowRemote，开启 SSH 服务即可连接。", "Enable SSH on the remote computer to connect.")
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
            if (kind == "ssh") {
                var expanded by remember { mutableStateOf(false) }
                val options = mapOf(
                    "key" to say("本机密钥", "Local key"),
                    "password" to say("密码", "Password"),
                    "private" to say("私钥", "Private key"),
                )
                Row(
                    Modifier.fillMaxWidth().clickable { expanded = true }.heightIn(min = 48.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(say("认证方式", "Authentication"), modifier = Modifier.weight(1f))
                    Box {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(options[auth].orEmpty(), color = MaterialTheme.colorScheme.primary)
                            Icon(Icons.Filled.ArrowDropDown, null, tint = MaterialTheme.colorScheme.primary)
                        }
                        DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
                            options.forEach { (mode, label) ->
                                DropdownMenuItem(text = { Text(label) }, onClick = {
                                    auth = mode
                                    error = null
                                    expanded = false
                                })
                            }
                        }
                    }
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
                    }, label = { Text(say("地址", "Address")) }, singleLine = true, modifier = Modifier.weight(1f),
                    placeholder = { Text(if (kind == "snowremote") "100.101.102.103 或 192.168.1.20" else say("192.168.1.20 或 example.com", "192.168.1.20 or example.com")) },
                    keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false, keyboardType = KeyboardType.Uri, imeAction = ImeAction.Next),
                )
                if (kind != "snowremote") {
                    Spacer(Modifier.width(8.dp))
                    OutlinedTextField(
                        port, { port = it.filter(Char::isDigit).take(5) }, label = { Text(say("端口", "Port")) }, singleLine = true, modifier = Modifier.width(96.dp),
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number, imeAction = ImeAction.Next),
                    )
                }
            }
            if (kind != "snowremote") {
                Spacer(Modifier.height(8.dp))
                OutlinedTextField(
                    user, { user = it }, label = { Text(if (kind == "vnc") say("用户名（连接 Mac 时必填，其他选填）", "Username (required for Mac)") else say("用户名", "Username")) }, singleLine = true, modifier = Modifier.fillMaxWidth(),
                    keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false, keyboardType = KeyboardType.Ascii, imeAction = ImeAction.Next),
                )
                if (kind == "ssh") {
                    if (keyFile.isNotEmpty() || isNew) {
                        Spacer(Modifier.height(6.dp))
                        Text(
                            if (keyFile.isNotEmpty() && auth == "private" && privateKey.isEmpty()) say("请导入命令指定的私钥 $keyFile。", "Import the specified private key $keyFile.")
                            else say("可直接粘贴 SSH 命令", "You can paste an SSH command here."),
                            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    Spacer(Modifier.height(16.dp))
                    Text(
                        when (auth) {
                            "key" -> say("本机公钥", "Local public key")
                            "private" -> say("私钥", "Private key")
                            else -> say("登录密码", "Login password")
                        },
                        style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                if (kind == "ssh" && auth == "key") {
                    PublicKeyBlock(model, compact = true)
                } else if (kind == "ssh" && auth == "private") {
                    val existing = editing?.auth == "private" && editing.addr == addr.trim() &&
                        editing.user == user.trim() && editing.port == (port.toIntOrNull() ?: 22)
                    ServerPrivateKeyFields(privateKey.isNotEmpty(), existing, passphrase, { passphrase = it }) { text, message ->
                        privateKey = text
                        passphrase = ""
                        error = message
                    }
                } else {
                    Spacer(Modifier.height(8.dp))
                    OutlinedTextField(
                        password, { password = it }, label = { Text(say("密码", "Password")) },
                        placeholder = { Text(say("可在连接时输入", "Can enter when connecting")) },
                        singleLine = true, modifier = Modifier.fillMaxWidth(),
                        visualTransformation = PasswordVisualTransformation(),
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Next),
                    )
                    RememberPassword(rememberPassword) { rememberPassword = it }
                    if (kind == "ssh") {
                        Text(
                            if (rememberPassword) say("登录成功后在本机保存密码。", "Saved on this device after sign-in.")
                            else say("本次输入的密码不会保存。", "This password won’t be saved."),
                            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }
            Spacer(Modifier.height(8.dp))
            OutlinedTextField(
                name, { name = it }, label = { Text(say("名称（选填）", "Name (optional)")) }, singleLine = true, modifier = Modifier.fillMaxWidth(),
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
            }
            error?.let {
                Spacer(Modifier.height(8.dp))
                Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium)
            }
        }
    }
}

@Composable
private fun ServerPrivateKeyFields(
    supplied: Boolean, existing: Boolean, passphrase: String, setPassphrase: (String) -> Unit,
    accept: (String, String?) -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    fun receive(text: String?) {
        if (text == null || text.length > 65536 || !text.trimStart().startsWith("-----BEGIN ")) {
            accept("", say("请提供完整的 OpenSSH 或 PEM 私钥（最多 64 KB）。", "Choose an OpenSSH or PEM private key up to 64 KB."))
        } else accept(text, null)
    }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) scope.launch {
            val text = withContext(Dispatchers.IO) {
                runCatching {
                    context.contentResolver.openInputStream(uri)?.use { input ->
                        val bytes = ByteArray(65537)
                        var n = 0
                        while (n < bytes.size) {
                            val count = input.read(bytes, n, bytes.size - n)
                            if (count <= 0) break
                            n += count
                        }
                        if (n <= 65536) String(bytes, 0, n, Charsets.UTF_8) else null
                    }
                }.getOrNull()
            }
            receive(text)
        }
    }
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
        TextButton(onClick = {
            val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
            receive(cm.primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.text?.toString())
        }) { Text(say("粘贴私钥", "Paste key")) }
        TextButton(onClick = { picker.launch(arrayOf("*/*")) }) { Text(say("从文件导入", "Import file")) }
    }
    if (supplied) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Text(say("已填写私钥", "Key supplied"), Modifier.weight(1f))
            TextButton(onClick = { accept("", null) }) { Text(say("清除", "Clear")) }
        }
    }
    OutlinedTextField(
        passphrase, setPassphrase, label = { Text(say("私钥口令（选填）", "Passphrase (optional)")) },
        enabled = supplied, singleLine = true, modifier = Modifier.fillMaxWidth(),
        visualTransformation = PasswordVisualTransformation(),
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Next),
    )
    Spacer(Modifier.height(6.dp))
    Text(
        if (existing && !supplied) say("留空保留此服务器的私钥。", "Leave empty to keep the saved private key.")
        else say("支持 OpenSSH 和 PEM。私钥在本机加密保存，仅用于此服务器。", "OpenSSH or PEM. Encrypted on this device for this server only."),
        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
}

/// This phone's public key, to put in the server's authorized_keys, with a copy button.
@Composable
internal fun PublicKeyBlock(model: AppModel, compact: Boolean = false) {
    val context = LocalContext.current
    var key by remember { mutableStateOf<String?>(null) }
    var copied by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { key = model.ssh.publicKey() }
    LaunchedEffect(copied) { if (copied) { delay(2000); copied = false } }

    val hint = say("将公钥添加到服务器的 ~/.ssh/authorized_keys", "Add this key to ~/.ssh/authorized_keys on the server.")
    fun copyKey() {
        val k = key?.takeIf { it.isNotEmpty() } ?: return
        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        cm.setPrimaryClip(ClipData.newPlainText("SSH public key", k))
        copied = true
    }
    if (compact) {
        val k = key
        when {
            k == null -> CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
            k.isEmpty() -> Text(say("无法生成本机密钥", "Could not generate key"), color = MaterialTheme.colorScheme.error)
            else -> {
                val type = k.substringBefore(' ')
                val data = k.substringAfter(' ').substringBefore(' ')
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Text(type.removePrefix("ssh-").uppercase(), modifier = Modifier.weight(1f))
                    TextButton(onClick = ::copyKey) {
                        Text(if (copied) say("已复制", "Copied") else say("复制公钥", "Copy public key"))
                    }
                }
                Text("$type " + if (data.length > 22) data.take(14) + "…" + data.takeLast(8) else data,
                    fontFamily = FontFamily.Monospace, style = MaterialTheme.typography.bodySmall)
            }
        }
        Spacer(Modifier.height(6.dp))
        Text(hint, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        return
    }
    Text(hint, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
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
        onClick = ::copyKey,
        enabled = !key.isNullOrEmpty(),
    ) { Text(if (copied) "已复制" else "复制") }
}

// endregion

// region The SSH terminal

private enum class SshBottomPanel { MORE, QUICK, STATS, SERVERS }

private fun sshMeterColor(f: Float): Color = when {
    f >= 0.9f -> Color(0xFFFF453A)
    f >= 0.75f -> Color(0xFFFF9F0A)
    else -> Color(0xFF32D74B)
}

/// A server's terminal, full screen on cohesive dark chrome: compact top header, optional live
/// stats strip, SnowRemote capsule bottom dock when browsing, and unified SSH key bar when typing.
@Composable
fun SshTerminalScreen(model: AppModel, s: SshSession) {
    val context = LocalContext.current
    val prefs = remember(context) { context.getSharedPreferences("anyremote_ui", Context.MODE_PRIVATE) }
    var showStatsStrip by remember { mutableStateOf(prefs.getBoolean("sshShowStatsStrip", true)) }
    var snippetsRaw by remember { mutableStateOf(prefs.getString(SshSnippets.KEY, "").orEmpty()) }
    val snippets = remember(snippetsRaw) { SshSnippets.decode(snippetsRaw) }
    fun saveStatsStrip(on: Boolean) {
        showStatsStrip = on
        prefs.edit().putBoolean("sshShowStatsStrip", on).apply()
    }
    fun saveSnippets(nextRaw: String) {
        snippetsRaw = nextRaw
        prefs.edit().putString(SshSnippets.KEY, nextRaw).apply()
    }

    var panel by remember { mutableStateOf<SshBottomPanel?>(null) }
    var addingSnippet by remember { mutableStateOf(false) }
    var showKey by remember { mutableStateOf(false) }
    var topMenu by remember { mutableStateOf(false) }
    var serverDropdown by remember { mutableStateOf(false) }
    var keyQuickMenu by remember { mutableStateOf(false) }
    var copiedAddr by remember { mutableStateOf(false) }
    LaunchedEffect(copiedAddr) { if (copiedAddr) { delay(1500); copiedAddr = false } }

    val typing = WindowInsets.ime.getBottom(LocalDensity.current) > 0
    LaunchedEffect(typing) { if (typing) panel = null }
    LaunchedEffect(s) { panel = null }

    BackHandler {
        if (panel != null) panel = null else model.ssh.close()
    }
    // The terminal's input view takes the keyboard; put it away when leaving.
    val hostView = androidx.compose.ui.platform.LocalView.current
    androidx.compose.runtime.DisposableEffect(Unit) {
        onDispose {
            val imm = hostView.context.getSystemService(android.view.inputmethod.InputMethodManager::class.java)
            imm?.hideSoftInputFromWindow(hostView.windowToken, 0)
        }
    }
    LifecycleResumeEffect(s) {
        s.wake()
        onPauseOrDispose {}
    }
    val h = s.host
    val sshServers = remember(model.ssh.hosts) { model.ssh.hosts.filter { !it.isDesktop } }
    val voice = rememberVoiceController()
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
    fun startDictation() {
        panel = null
        if (voice.hasMicPermission()) {
            if (!voice.start(VoiceController.Target.Ssh)) {
                runCatching { sshSpeechLauncher.launch(VoiceController.recognizerIntent(context)) }
            }
        } else {
            sshMicPermLauncher.launch(Manifest.permission.RECORD_AUDIO)
        }
    }

    LaunchedEffect(s.phase) {
        if (s.phase == SshSession.Phase.CONNECTED) s.terminal.showKeyboard()
    }

    var stats by remember(s) { mutableStateOf<SshStats?>(null) }
    if (model.active && s.phase == SshSession.Phase.CONNECTED) {
        LaunchedEffect(s) {
            while (true) {
                stats = s.stats()
                delay(3000)
            }
        }
    }

    val live = s.phase == SshSession.Phase.CONNECTED || s.phase == SshSession.Phase.RECONNECTING
    val dotColor = when (s.phase) {
        SshSession.Phase.CONNECTED -> Color(0xFF30D158)
        SshSession.Phase.WAITING, SshSession.Phase.CONNECTING, SshSession.Phase.RECONNECTING -> Color(0xFFFF9F0A)
        SshSession.Phase.CLOSED, SshSession.Phase.FAILED -> Color(0xFFFF453A)
    }
    val subtitle = when (s.phase) {
        SshSession.Phase.WAITING, SshSession.Phase.CONNECTING -> say("正在连接…", "Connecting…")
        SshSession.Phase.RECONNECTING -> say("正在重连（第 ${maxOf(1, s.attempt)} 次）…", "Reconnecting (#${maxOf(1, s.attempt)})…")
        SshSession.Phase.CONNECTED -> h.target.ifEmpty { h.summaryText }
        SshSession.Phase.CLOSED -> say("连接已断开", "Disconnected")
        SshSession.Phase.FAILED -> say("连接失败", "Connection failed")
    }

    fun copyHostAddress() {
        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        cm.setPrimaryClip(ClipData.newPlainText("SSH", h.target.ifEmpty { h.addr }))
        copiedAddr = true
    }

    androidx.compose.runtime.CompositionLocalProvider(androidx.compose.material3.LocalContentColor provides Color.White) {
        Column(
            Modifier
                .fillMaxSize()
                .background(TermBgColor)
                .statusBarsPadding()
                .navigationBarsPadding()
                .imePadding(),
        ) {
            // Compact Top Bar
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(48.dp)
                    .padding(horizontal = 4.dp),
            ) {
                IconButton(onClick = { model.ssh.close() }) {
                    Icon(Icons.AutoMirrored.Filled.ArrowBack, say("返回", "Back"))
                }

                Box(Modifier.weight(1f)) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier
                            .clip(RoundedCornerShape(10.dp))
                            .background(Color.White.copy(alpha = if (sshServers.size > 1) 0.06f else 0f))
                            .then(
                                if (sshServers.size > 1) Modifier.clickable {
                                    if (typing) serverDropdown = true
                                    else panel = if (panel == SshBottomPanel.SERVERS) null else SshBottomPanel.SERVERS
                                } else Modifier,
                            )
                            .padding(horizontal = 10.dp, vertical = 4.dp),
                    ) {
                        Box(Modifier.size(7.dp).background(dotColor, CircleShape))
                        Spacer(Modifier.width(8.dp))
                        Column(Modifier.weight(1f, fill = false)) {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Text(
                                    h.displayTitle,
                                    fontSize = 14.sp,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                if (sshServers.size > 1) {
                                    Spacer(Modifier.width(3.dp))
                                    Icon(Icons.Filled.KeyboardArrowDown, null, tint = Color.White.copy(alpha = 0.55f), modifier = Modifier.size(15.dp))
                                }
                            }
                            Text(
                                subtitle,
                                fontSize = 11.sp,
                                color = Color.White.copy(alpha = 0.58f),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                    DropdownMenu(expanded = serverDropdown, onDismissRequest = { serverDropdown = false }) {
                        sshServers.forEach { other ->
                            DropdownMenuItem(
                                text = { Text(other.displayTitle) },
                                trailingIcon = { if (other.id == h.id) Icon(Icons.Filled.Check, null) },
                                onClick = {
                                    serverDropdown = false
                                    if (other.id != h.id) model.ssh.open(other)
                                },
                            )
                        }
                    }
                }

                val liveSt = stats?.takeIf { s.phase == SshSession.Phase.CONNECTED && it.hasLiveMetrics }
                if (liveSt != null && (!showStatsStrip || typing)) {
                    val cpuFrac = liveSt.cpuFraction ?: 0f
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                        modifier = Modifier
                            .clip(CircleShape)
                            .background(Color.White.copy(alpha = 0.09f))
                            .clickable {
                                if (typing) saveStatsStrip(!showStatsStrip)
                                else panel = if (panel == SshBottomPanel.STATS) null else SshBottomPanel.STATS
                            }
                            .padding(horizontal = 9.dp, vertical = 5.dp),
                    ) {
                        Box(Modifier.size(6.dp).background(sshMeterColor(cpuFrac), CircleShape))
                        Text(
                            liveSt.cpuFraction?.let { "${(it * 100).toInt()}%" } ?: "—",
                            fontSize = 11.sp,
                            fontWeight = FontWeight.SemiBold,
                            fontFamily = FontFamily.Monospace,
                        )
                    }
                }

                Box {
                    IconButton(onClick = { topMenu = true }) {
                        Icon(Icons.Outlined.MoreHoriz, say("SSH 选项", "SSH options"))
                    }
                    DropdownMenu(expanded = topMenu, onDismissRequest = { topMenu = false }) {
                        DropdownMenuItem(
                            text = { Text(say("粘贴", "Paste")) },
                            leadingIcon = { Icon(Icons.Outlined.ContentPaste, null) },
                            enabled = s.phase == SshSession.Phase.CONNECTED,
                            onClick = { topMenu = false; s.terminal.paste(context) },
                        )
                        DropdownMenuItem(
                            text = { Text(say("清屏 (^L)", "Clear (^L)")) },
                            leadingIcon = { Icon(Icons.Outlined.AutoAwesome, null) },
                            enabled = s.phase == SshSession.Phase.CONNECTED,
                            onClick = { topMenu = false; s.terminal.key("\u000c") },
                        )
                        DropdownMenuItem(
                            text = { Text(say("顶部状态条", "Top status strip")) },
                            leadingIcon = { Icon(Icons.Outlined.Equalizer, null) },
                            trailingIcon = { if (showStatsStrip) Icon(Icons.Filled.Check, null) },
                            onClick = { topMenu = false; saveStatsStrip(!showStatsStrip) },
                        )
                        DropdownMenuItem(
                            text = { Text(say("复制服务器地址", "Copy host address")) },
                            leadingIcon = { Icon(Icons.Outlined.Link, null) },
                            onClick = { topMenu = false; copyHostAddress() },
                        )
                        DropdownMenuItem(
                            text = { Text(say("查看本机公钥", "Device public key")) },
                            leadingIcon = { Icon(Icons.Outlined.Key, null) },
                            onClick = { topMenu = false; showKey = true },
                        )
                        DropdownMenuItem(
                            text = { Text(say("重新连接", "Reconnect")) },
                            leadingIcon = { Icon(Icons.Outlined.Refresh, null) },
                            onClick = { topMenu = false; s.connect() },
                        )
                        HorizontalDivider()
                        val red = MaterialTheme.colorScheme.error
                        DropdownMenuItem(
                            text = { Text(say("断开并退出", "Disconnect"), color = red) },
                            leadingIcon = { Icon(Icons.Filled.Close, null, tint = red) },
                            onClick = { topMenu = false; model.ssh.close() },
                        )
                    }
                }
            }
            Box(Modifier.fillMaxWidth().height(0.5.dp).background(Color.White.copy(alpha = 0.08f)))

            // Non-intrusive Live Server Telemetry Strip (shown only when Linux/macOS metrics exist)
            val stripStats = stats?.takeIf { showStatsStrip && s.phase == SshSession.Phase.CONNECTED && it.hasLiveMetrics }
            if (stripStats != null) {
                SshStatsStrip(stripStats) {
                    if (typing) s.terminal.hideKeyboard()
                    panel = if (panel == SshBottomPanel.STATS) null else SshBottomPanel.STATS
                }
            }

            // Full-bleed Terminal + Floating Panels + State Overlays
            Box(Modifier.weight(1f).fillMaxWidth()) {
                TerminalView(
                    s.terminal,
                    Modifier.fillMaxSize(),
                    hold = typing || !voice.isIdle || panel != null,
                ) { c, r -> s.sized(c, r) }

                when (val a = s.ask) {
                    is SshSession.Ask.Password -> InScreenPasswordPrompt(
                        message = a.message,
                        initialRemember = s.rememberPw,
                        onCancel = { model.ssh.close() },
                        onSubmit = { pw, rem -> s.withPassword(pw, rem) },
                    )
                    is SshSession.Ask.UnknownHost -> InScreenHostKeyPrompt(
                        changed = false,
                        fingerprint = a.fingerprint,
                        message = a.message,
                        onConfirm = { s.trust(a.fingerprint) },
                        onCancel = { model.ssh.close() },
                    )
                    is SshSession.Ask.HostChanged -> InScreenHostKeyPrompt(
                        changed = true,
                        fingerprint = a.fingerprint,
                        message = a.message,
                        onConfirm = { s.forgetKeyAndRetry() },
                        onCancel = { model.ssh.close() },
                    )
                    null -> when (s.phase) {
                        SshSession.Phase.WAITING, SshSession.Phase.CONNECTING -> {
                            CircularProgressIndicator(Modifier.align(Alignment.Center))
                        }
                        SshSession.Phase.RECONNECTING -> Notice(
                            Modifier.align(Alignment.BottomCenter), null, null,
                        ) {
                            CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                            Spacer(Modifier.width(16.dp))
                            Button(onClick = { s.wake() }) { Text(say("立即重连", "Reconnect Now")) }
                            Spacer(Modifier.width(8.dp))
                            OutlinedButton(onClick = { s.stopReconnecting() }) { Text(say("停止", "Stop")) }
                        }
                        SshSession.Phase.CLOSED -> Notice(
                            Modifier.align(Alignment.BottomCenter), say("连接已断开", "Disconnected"), s.failure,
                        ) { Button(onClick = { s.connect() }) { Text(say("重新连接", "Reconnect")) } }
                        SshSession.Phase.FAILED -> Notice(
                            Modifier.align(Alignment.Center), say("无法连接 ${h.displayTitle}", "Cannot connect to ${h.displayTitle}"), s.failure,
                        ) {
                            Button(onClick = { s.connect() }) { Text(say("重试", "Retry")) }
                            if (h.usesKey) {
                                Spacer(Modifier.width(8.dp))
                                OutlinedButton(onClick = { showKey = true }) { Text(say("查看本机公钥", "Device Public Key")) }
                            }
                        }
                        SshSession.Phase.CONNECTED -> Unit
                    }
                }

                if (panel != null) {
                    Box(
                        Modifier
                            .fillMaxSize()
                            .background(Color.Black.copy(alpha = 0.32f))
                            .pointerInput(Unit) { detectTapGestures { panel = null } },
                    )
                }

                val panelPlace = Modifier.align(Alignment.BottomCenter).padding(bottom = 8.dp)
                when (panel) {
                    SshBottomPanel.MORE -> SshMorePanel(
                        session = s,
                        hasMultipleServers = sshServers.size > 1,
                        showStatsStrip = showStatsStrip,
                        copiedAddr = copiedAddr,
                        modifier = panelPlace,
                        onPaste = { panel = null; s.terminal.paste(context) },
                        onSwitchServer = { panel = SshBottomPanel.SERVERS },
                        onClear = { panel = null; s.terminal.key("\u000c") },
                        onReconnect = { panel = null; s.connect() },
                        onToggleStrip = { saveStatsStrip(!showStatsStrip) },
                        onShowKey = { panel = null; showKey = true },
                        onCopyHost = ::copyHostAddress,
                    )
                    SshBottomPanel.QUICK -> SshQuickPanel(
                        session = s,
                        snippets = snippets,
                        modifier = panelPlace,
                        onAddSnippet = { addingSnippet = true },
                        onRunSnippet = { cmd, exec ->
                            panel = null
                            s.runSnippet(cmd, execute = exec)
                            if (!exec) s.terminal.showKeyboard()
                        },
                        onDeleteSnippet = { id -> saveSnippets(SshSnippets.remove(id, snippetsRaw)) },
                        onClose = { panel = null },
                    )
                    SshBottomPanel.STATS -> SshStatsDetailPanel(
                        stats = stats,
                        showTopStrip = showStatsStrip,
                        modifier = panelPlace,
                        onToggleStrip = { saveStatsStrip(!showStatsStrip) },
                        onClose = { panel = null },
                    )
                    SshBottomPanel.SERVERS -> SshServersPanel(
                        servers = sshServers,
                        currentId = h.id,
                        modifier = panelPlace,
                        onSelect = { next ->
                            panel = null
                            if (next.id != h.id) model.ssh.open(next)
                        },
                        onClose = { panel = null },
                    )
                    null -> Unit
                }
            }

            // Two-Mode Bottom Bar: VoiceBar -> KeyBar (while typing) -> SnowRemote Capsule Dock (while browsing)
            if (s.phase == SshSession.Phase.CONNECTED && !voice.isIdle) {
                VoiceBar(
                    voice = voice,
                    target = VoiceController.Target.Ssh,
                    core = model.core,
                    showIdleButton = false,
                )
            } else if (live) {
                if (typing) {
                    TerminalKeyBar(s.terminal) {
                        Box {
                            IconButton(onClick = { keyQuickMenu = true }, modifier = Modifier.size(38.dp)) {
                                Icon(Icons.Filled.Bolt, say("快捷命令与粘贴", "Quick commands & paste"), modifier = Modifier.size(18.dp))
                            }
                            DropdownMenu(expanded = keyQuickMenu, onDismissRequest = { keyQuickMenu = false }) {
                                DropdownMenuItem(
                                    text = { Text(say("粘贴剪贴板", "Paste")) },
                                    leadingIcon = { Icon(Icons.Outlined.ContentPaste, null) },
                                    onClick = { keyQuickMenu = false; s.terminal.paste(context) },
                                )
                                if (snippets.isNotEmpty()) {
                                    HorizontalDivider()
                                    snippets.forEach { item ->
                                        DropdownMenuItem(
                                            text = { Text(item.title) },
                                            onClick = { keyQuickMenu = false; s.runSnippet(item.command, execute = true) },
                                        )
                                    }
                                }
                                HorizontalDivider()
                                DropdownMenuItem(
                                    text = { Text(say("添加快捷命令…", "New quick command…")) },
                                    leadingIcon = { Icon(Icons.Filled.Add, null) },
                                    onClick = { keyQuickMenu = false; addingSnippet = true },
                                )
                            }
                        }
                        if (voice.canDictate) {
                            IconButton(onClick = ::startDictation, modifier = Modifier.size(38.dp)) {
                                Icon(Icons.Filled.Mic, say("听写", "Dictate"), modifier = Modifier.size(18.dp))
                            }
                        }
                        IconButton(onClick = { s.terminal.hideKeyboard() }, modifier = Modifier.size(38.dp)) {
                            Icon(Icons.Outlined.KeyboardHide, say("收起键盘", "Hide keyboard"), modifier = Modifier.size(19.dp))
                        }
                    }
                } else {
                    Surface(
                        shape = CircleShape,
                        color = Color(0xFF1C1C1F),
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 8.dp, vertical = 6.dp),
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(58.dp)
                                .padding(horizontal = 6.dp),
                        ) {
                            BarButton(Icons.AutoMirrored.Filled.ArrowBack, say("返回", "Back")) {
                                model.ssh.close()
                            }
                            BarButton(Icons.Outlined.GridView, say("更多", "More"), on = panel == SshBottomPanel.MORE) {
                                panel = if (panel == SshBottomPanel.MORE) null else SshBottomPanel.MORE
                            }
                            BarButton(Icons.Outlined.Terminal, say("快捷", "Quick"), on = panel == SshBottomPanel.QUICK) {
                                panel = if (panel == SshBottomPanel.QUICK) null else SshBottomPanel.QUICK
                            }
                            BarButton(Icons.Outlined.Equalizer, say("状态", "Stats"), on = panel == SshBottomPanel.STATS) {
                                panel = if (panel == SshBottomPanel.STATS) null else SshBottomPanel.STATS
                            }
                            if (voice.canDictate) {
                                BarButton(Icons.Filled.Mic, say("听写", "Dictate")) {
                                    startDictation()
                                }
                            }
                            BarButton(Icons.Outlined.Keyboard, say("键盘", "Keyboard")) {
                                panel = null
                                s.terminal.showKeyboard()
                            }
                        }
                    }
                }
            }
        }
    }

    if (addingSnippet) {
        var snipTitle by remember { mutableStateOf("") }
        var snipCmd by remember { mutableStateOf("") }
        AlertDialog(
            onDismissRequest = { addingSnippet = false },
            title = { Text(say("添加快捷命令", "New Quick Command")) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    OutlinedTextField(
                        snipTitle, { snipTitle = it },
                        label = { Text(say("名称（选填）", "Label (optional)")) },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    OutlinedTextField(
                        snipCmd, { snipCmd = it },
                        label = { Text(say("命令", "Command")) },
                        placeholder = { Text("docker compose ps") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                        keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false),
                    )
                }
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        saveSnippets(SshSnippets.add(snipTitle, snipCmd, snippetsRaw))
                        addingSnippet = false
                    },
                    enabled = snipCmd.isNotBlank(),
                ) { Text(say("保存", "Save")) }
            },
            dismissButton = {
                TextButton(onClick = { addingSnippet = false }) { Text(say("取消", "Cancel")) }
            },
        )
    }

    if (showKey) {
        val keyScope = rememberCoroutineScope()
        var installingKey by remember { mutableStateOf(false) }
        var installResult by remember { mutableStateOf<com.anyremote.app.core.SshInstallKeyResult?>(null) }
        AlertDialog(
            onDismissRequest = { showKey = false },
            title = { Text(say("本机公钥", "Device Public Key")) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    PublicKeyBlock(model)
                    if (s.phase == SshSession.Phase.CONNECTED) {
                        Button(
                            onClick = {
                                if (installingKey) return@Button
                                installingKey = true
                                installResult = null
                                keyScope.launch {
                                    installResult = model.ssh.installPublicKey()
                                    installingKey = false
                                }
                            },
                            enabled = !installingKey,
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            if (installingKey) {
                                CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp)
                                Spacer(Modifier.width(8.dp))
                                Text(say("正在添加到服务器…", "Adding to server…"))
                            } else {
                                Text(say("自动添加到当前服务器", "Auto-add to This Server"))
                            }
                        }
                        installResult?.let { res ->
                            val msg = if (res.ok) {
                                val target = res.path.ifBlank { "~/.ssh/authorized_keys" }
                                if (res.alreadyExists) {
                                    say("服务器上已存在本机公钥（$target）", "Public key is already installed on the server ($target).")
                                } else {
                                    say("已添加到 $target，下次可改用密钥免密登录。", "Added to $target. You can sign in with this key next time.")
                                }
                            } else {
                                res.message.ifBlank { say("添加失败", "Failed to add public key") }
                            }
                            Text(
                                msg,
                                style = MaterialTheme.typography.bodySmall,
                                color = if (res.ok) Color(0xFF32D74B) else MaterialTheme.colorScheme.error,
                            )
                        }
                    }
                }
            },
            confirmButton = { TextButton(onClick = { showKey = false }) { Text(say("完成", "Done")) } },
        )
    }
}

@Composable
private fun SshStatsStrip(stats: SshStats, onClick: () -> Unit) {
    Column(
        Modifier
            .fillMaxWidth()
            .background(TermChromeColor)
            .clickable(onClick = onClick),
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = 12.dp, vertical = 6.dp),
        ) {
            StripMeter("CPU", stats.cpuFraction)
            StripMeter(say("内存", "RAM"), stats.memFraction)
            StripMeter(say("磁盘", "Disk"), stats.diskFraction)
            Spacer(Modifier.width(4.dp))
            Text(
                "↓ ${SshStats.formatRate(stats.rx_rate)}  ↑ ${SshStats.formatRate(stats.tx_rate)}",
                fontSize = 11.sp,
                fontFamily = FontFamily.Monospace,
                color = Color.White.copy(alpha = 0.72f),
                maxLines = 1,
            )
        }
        Box(Modifier.fillMaxWidth().height(0.5.dp).background(Color.White.copy(alpha = 0.08f)))
    }
}

@Composable
private fun StripMeter(label: String, fraction: Float?) {
    val f = (fraction ?: 0f).coerceIn(0f, 1f)
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
        Text(label, fontSize = 11.sp, color = Color.White.copy(alpha = 0.56f))
        Text(
            fraction?.let { "${(it * 100).toInt()}%" } ?: "—",
            fontSize = 11.sp,
            fontWeight = FontWeight.Medium,
            fontFamily = FontFamily.Monospace,
            color = Color.White.copy(alpha = 0.9f),
        )
        Box(
            Modifier
                .size(width = 34.dp, height = 4.dp)
                .clip(CircleShape)
                .background(Color.White.copy(alpha = 0.12f)),
        ) {
            Box(
                Modifier
                    .fillMaxWidth(f)
                    .height(4.dp)
                    .clip(CircleShape)
                    .background(sshMeterColor(f)),
            )
        }
    }
}

@Composable
private fun SshMorePanel(
    session: SshSession,
    hasMultipleServers: Boolean,
    showStatsStrip: Boolean,
    copiedAddr: Boolean,
    modifier: Modifier,
    onPaste: () -> Unit,
    onSwitchServer: () -> Unit,
    onClear: () -> Unit,
    onReconnect: () -> Unit,
    onToggleStrip: () -> Unit,
    onShowKey: () -> Unit,
    onCopyHost: () -> Unit,
) {
    val context = LocalContext.current
    Panel(modifier) {
        PanelHeading(say("终端工具", "Terminal Tools"))
        PanelRow {
            PanelTile(Icons.Outlined.ContentPaste, say("粘贴", "Paste"), onClick = onPaste)
            if (hasMultipleServers) {
                PanelTile(Icons.Outlined.Dns, say("切换主机", "Servers"), onClick = onSwitchServer)
            }
            PanelTile(Icons.Outlined.AutoAwesome, say("清屏", "Clear"), onClick = onClear)
            PanelTile(Icons.Outlined.Refresh, say("重连", "Reconnect"), onClick = onReconnect)
        }
        PanelRow {
            PanelTile(Icons.Outlined.Equalizer, say("状态条", "Top strip"), on = showStatsStrip, onClick = onToggleStrip)
            PanelTile(Icons.Outlined.Key, say("本机公钥", "Public key"), onClick = onShowKey)
            PanelTile(
                if (copiedAddr) Icons.Filled.Check else Icons.Outlined.Link,
                if (copiedAddr) say("已复制", "Copied") else say("复制地址", "Copy host"),
                on = copiedAddr,
                onClick = onCopyHost,
            )
            Spacer(Modifier.weight(1f))
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            PanelHeading(say("字号", "Font size"))
            Spacer(Modifier.weight(1f))
            session.terminal.version
            PanelHeading(say("每行 ${session.terminal.emulator.cols} 列 × ${session.terminal.emulator.rows} 行", "${session.terminal.emulator.cols} × ${session.terminal.emulator.rows}"))
        }
        PanelRow {
            val currentSp = TerminalFont.size(context)
            TerminalFont.entries.forEach { f ->
                val selected = currentSp == f.sp
                Surface(
                    shape = RoundedCornerShape(12.dp),
                    color = if (selected) MaterialTheme.colorScheme.primary else Color.White.copy(alpha = 0.1f),
                    modifier = Modifier
                        .weight(1f)
                        .height(38.dp)
                        .clip(RoundedCornerShape(12.dp))
                        .clickable { TerminalFont.set(context, f) },
                ) {
                    Box(contentAlignment = Alignment.Center) {
                        Text(
                            "${f.sp}sp",
                            fontSize = 13.sp,
                            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                            color = if (selected) MaterialTheme.colorScheme.onPrimary else Color.White,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun SshQuickPanel(
    session: SshSession,
    snippets: List<SshSnippet>,
    modifier: Modifier,
    onAddSnippet: () -> Unit,
    onRunSnippet: (String, Boolean) -> Unit,
    onDeleteSnippet: (String) -> Unit,
    onClose: () -> Unit,
) {
    Panel(modifier) {
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
            Text(say("快捷按键与命令", "Quick Keys & Snippets"), style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
            FilledTonalButton(
                onClick = onAddSnippet,
                modifier = Modifier.height(30.dp),
                contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 10.dp, vertical = 0.dp),
            ) {
                Icon(Icons.Filled.Add, null, modifier = Modifier.size(15.dp))
                Spacer(Modifier.width(4.dp))
                Text(say("新建", "Add"), fontSize = 12.sp)
            }
            IconButton(onClick = onClose, modifier = Modifier.size(32.dp)) {
                Icon(Icons.Filled.Close, say("关闭", "Close"), modifier = Modifier.size(18.dp))
            }
        }

        Row(
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
        ) {
            val quickKeys = listOf(
                "Esc" to "\u001b",
                "Tab" to "\t",
                "^C" to "\u0003",
                "^D" to "\u0004",
                "^Z" to "\u001a",
                "^R" to "\u0012",
                "tmux ^B" to "\u0002",
                "↑" to session.terminal.emulator.arrow('A'),
                "↓" to session.terminal.emulator.arrow('B'),
                "PgUp" to "\u001b[5~",
                "PgDn" to "\u001b[6~",
            )
            quickKeys.forEach { (label, seq) ->
                Surface(
                    shape = CircleShape,
                    color = Color.White.copy(alpha = 0.11f),
                    modifier = Modifier.height(32.dp).clip(CircleShape).clickable { session.terminal.key(seq) },
                ) {
                    Box(contentAlignment = Alignment.Center, modifier = Modifier.padding(horizontal = 12.dp)) {
                        Text(label, fontSize = 12.sp, fontWeight = FontWeight.SemiBold, fontFamily = FontFamily.Monospace)
                    }
                }
            }
        }

        Column(
            verticalArrangement = Arrangement.spacedBy(6.dp),
            modifier = Modifier.heightIn(max = 220.dp).verticalScroll(rememberScrollState()),
        ) {
            snippets.forEach { item ->
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(12.dp))
                        .background(Color.White.copy(alpha = 0.08f))
                        .clickable { onRunSnippet(item.command, true) }
                        .padding(start = 12.dp, end = 4.dp, top = 8.dp, bottom = 8.dp),
                ) {
                    Column(Modifier.weight(1f)) {
                        Text(item.title, fontSize = 14.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(item.command, fontSize = 11.sp, fontFamily = FontFamily.Monospace, color = Color.White.copy(alpha = 0.58f), maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                    Surface(
                        shape = CircleShape,
                        color = Color.White.copy(alpha = 0.12f),
                        modifier = Modifier
                            .clip(CircleShape)
                            .clickable { onRunSnippet(item.command, false) },
                    ) {
                        Text(say("填入", "Insert"), fontSize = 11.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.padding(horizontal = 9.dp, vertical = 4.dp))
                    }
                    IconButton(onClick = { onDeleteSnippet(item.id) }, modifier = Modifier.size(32.dp)) {
                        Icon(Icons.Outlined.Delete, say("删除 ${item.title}", "Delete ${item.title}"), tint = Color.White.copy(alpha = 0.48f), modifier = Modifier.size(16.dp))
                    }
                }
            }
        }
    }
}

@Composable
private fun SshStatsDetailPanel(
    stats: SshStats?,
    showTopStrip: Boolean,
    modifier: Modifier,
    onToggleStrip: () -> Unit,
    onClose: () -> Unit,
) {
    Panel(modifier) {
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
            Column(Modifier.weight(1f)) {
                Text(say("服务器状态", "Server Status"), style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold)
                val sys = listOfNotNull(stats?.hostname?.takeIf { it.isNotBlank() }, stats?.system?.takeIf { it.isNotBlank() }).joinToString(" · ")
                if (sys.isNotEmpty()) {
                    Text(sys, fontSize = 11.sp, color = Color.White.copy(alpha = 0.6f), maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
            Surface(
                shape = CircleShape,
                color = if (showTopStrip) MaterialTheme.colorScheme.primary else Color.White.copy(alpha = 0.12f),
                modifier = Modifier.clip(CircleShape).clickable(onClick = onToggleStrip),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                    modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
                ) {
                    Icon(Icons.Outlined.PushPin, null, modifier = Modifier.size(13.dp))
                    Text(say("顶部状态条", "Top strip"), fontSize = 11.sp, fontWeight = FontWeight.SemiBold)
                }
            }
            Spacer(Modifier.width(4.dp))
            IconButton(onClick = onClose, modifier = Modifier.size(32.dp)) {
                Icon(Icons.Filled.Close, say("关闭", "Close"), modifier = Modifier.size(18.dp))
            }
        }

        when {
            stats == null -> Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterHorizontally),
                modifier = Modifier.fillMaxWidth().padding(vertical = 12.dp),
            ) {
                CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                Text(say("正在读取服务器状态…", "Sampling server metrics…"), fontSize = 13.sp, color = Color.White.copy(alpha = 0.75f))
            }
            !stats.ok -> Text(
                say("暂时无法读取服务器状态", "Unable to read server metrics") + (if (stats.error.isNotEmpty()) "：${stats.error}" else ""),
                fontSize = 13.sp,
                color = Color.White.copy(alpha = 0.78f),
                modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(Color.White.copy(alpha = 0.07f)).padding(12.dp),
            )
            !stats.usage -> Text(
                say("仅支持显示 Linux 与 macOS 服务器的资源占用", "Resource monitoring is supported on Linux and macOS servers."),
                fontSize = 13.sp,
                color = Color.White.copy(alpha = 0.78f),
                modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(Color.White.copy(alpha = 0.07f)).padding(12.dp),
            )
            else -> {
                val cpuDetail = buildList {
                    if (stats.cores > 0) add(say("${stats.cores} 核", "${stats.cores} cores"))
                    if (stats.load1 > 0 || stats.load5 > 0 || stats.load15 > 0) {
                        add("Load %.2f / %.2f / %.2f".format(stats.load1, stats.load5, stats.load15))
                    }
                }.joinToString(" · ")
                val swapDetail = buildList {
                    stats.memFraction?.let { add("${(it * 100).toInt()}%") }
                    if (stats.swap_total > 0) {
                        add("Swap ${SshStats.formatBytes(stats.swap_used.toDouble())} / ${SshStats.formatBytes(stats.swap_total.toDouble())}")
                    }
                }.joinToString(" · ")

                StatsMetricCard(
                    title = "CPU",
                    value = stats.cpuFraction?.let { "${(it * 100).toInt()}%" } ?: "—",
                    detail = cpuDetail,
                    fraction = stats.cpuFraction,
                )
                StatsMetricCard(
                    title = say("内存", "Memory"),
                    value = "${SshStats.formatBytes(stats.mem_used.toDouble())} / ${SshStats.formatBytes(stats.mem_total.toDouble())}",
                    detail = swapDetail,
                    fraction = stats.memFraction,
                )
                StatsMetricCard(
                    title = say("磁盘 (/)", "Disk (/)"),
                    value = "${SshStats.formatBytes(stats.disk_used.toDouble())} / ${SshStats.formatBytes(stats.disk_total.toDouble())}",
                    detail = stats.diskFraction?.let { "${(it * 100).toInt()}%" }.orEmpty(),
                    fraction = stats.diskFraction,
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                    Column(
                        Modifier
                            .weight(1f)
                            .clip(RoundedCornerShape(12.dp))
                            .background(Color.White.copy(alpha = 0.07f))
                            .padding(horizontal = 12.dp, vertical = 9.dp),
                    ) {
                        Text(say("实时网速", "Throughput"), fontSize = 11.sp, color = Color.White.copy(alpha = 0.56f))
                        Text(
                            "↓ ${SshStats.formatRate(stats.rx_rate)}  ↑ ${SshStats.formatRate(stats.tx_rate)}",
                            fontSize = 12.sp,
                            fontFamily = FontFamily.Monospace,
                            fontWeight = FontWeight.Medium,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    Column(
                        Modifier
                            .weight(1f)
                            .clip(RoundedCornerShape(12.dp))
                            .background(Color.White.copy(alpha = 0.07f))
                            .padding(horizontal = 12.dp, vertical = 9.dp),
                    ) {
                        Text(say("运行时间", "Uptime"), fontSize = 11.sp, color = Color.White.copy(alpha = 0.56f))
                        Text(
                            SshStats.formatUptime(stats.uptime_s),
                            fontSize = 12.sp,
                            fontFamily = FontFamily.Monospace,
                            fontWeight = FontWeight.Medium,
                            maxLines = 1,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun StatsMetricCard(title: String, value: String, detail: String, fraction: Float?) {
    val f = (fraction ?: 0f).coerceIn(0f, 1f)
    Column(
        verticalArrangement = Arrangement.spacedBy(5.dp),
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(Color.White.copy(alpha = 0.07f))
            .padding(horizontal = 12.dp, vertical = 9.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(title, fontSize = 13.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
            Text(value, fontSize = 12.sp, fontFamily = FontFamily.Monospace, fontWeight = FontWeight.Medium)
        }
        Box(
            Modifier
                .fillMaxWidth()
                .height(6.dp)
                .clip(CircleShape)
                .background(Color.White.copy(alpha = 0.12f)),
        ) {
            Box(
                Modifier
                    .fillMaxWidth(f)
                    .height(6.dp)
                    .clip(CircleShape)
                    .background(sshMeterColor(f)),
            )
        }
        if (detail.isNotEmpty()) {
            Text(detail, fontSize = 11.sp, fontFamily = FontFamily.Monospace, color = Color.White.copy(alpha = 0.58f), maxLines = 1)
        }
    }
}

@Composable
private fun SshServersPanel(
    servers: List<SshHost>,
    currentId: String,
    modifier: Modifier,
    onSelect: (SshHost) -> Unit,
    onClose: () -> Unit,
) {
    Panel(modifier) {
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
            Text(say("切换 SSH 服务器", "Switch SSH Server"), style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
            IconButton(onClick = onClose, modifier = Modifier.size(32.dp)) {
                Icon(Icons.Filled.Close, say("关闭", "Close"), modifier = Modifier.size(18.dp))
            }
        }
        Column(
            verticalArrangement = Arrangement.spacedBy(6.dp),
            modifier = Modifier.heightIn(max = 240.dp).verticalScroll(rememberScrollState()),
        ) {
            servers.forEach { srv ->
                val current = srv.id == currentId
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(14.dp))
                        .background(Color.White.copy(alpha = if (current) 0.18f else 0.08f))
                        .clickable { onSelect(srv) }
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                ) {
                    Icon(Icons.Outlined.Terminal, null, tint = if (current) MaterialTheme.colorScheme.primary else Color.White.copy(alpha = 0.8f), modifier = Modifier.size(20.dp))
                    Column(Modifier.weight(1f)) {
                        Text(srv.displayTitle, fontSize = 14.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(srv.target.ifEmpty { srv.summaryText }, fontSize = 11.sp, color = Color.White.copy(alpha = 0.58f), maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                    if (current) Icon(Icons.Filled.Check, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(18.dp))
                }
            }
        }
    }
}

@Composable
private fun InScreenPasswordPrompt(
    message: String,
    initialRemember: Boolean,
    onCancel: () -> Unit,
    onSubmit: (String, Boolean) -> Unit,
) {
    var persist by remember { mutableStateOf(initialRemember) }
    var pw by remember { mutableStateOf("") }
    Box(
        contentAlignment = Alignment.Center,
        modifier = Modifier
            .fillMaxSize()
            .background(TermBgColor)
            .padding(horizontal = 24.dp),
    ) {
        Surface(
            shape = RoundedCornerShape(22.dp),
            color = Color(0xFF1A1D24),
            modifier = Modifier.widthIn(max = 380.dp).fillMaxWidth(),
        ) {
            Column(
                horizontalAlignment = Alignment.CenterHorizontally,
                modifier = Modifier.padding(22.dp),
            ) {
                Icon(Icons.Outlined.Key, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(34.dp))
                Spacer(Modifier.height(10.dp))
                Text(say("输入密码", "Enter Password"), style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
                Spacer(Modifier.height(6.dp))
                Text(message, style = MaterialTheme.typography.bodySmall, color = Color.White.copy(alpha = 0.72f), textAlign = TextAlign.Center)
                Spacer(Modifier.height(14.dp))
                OutlinedTextField(
                    pw, { pw = it },
                    label = { Text(say("密码", "Password")) },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                    visualTransformation = PasswordVisualTransformation(),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Go),
                    keyboardActions = KeyboardActions(onGo = { if (pw.isNotEmpty()) onSubmit(pw, persist) }),
                )
                Spacer(Modifier.height(8.dp))
                RememberPassword(persist) { persist = it }
                Spacer(Modifier.height(14.dp))
                Button(
                    onClick = { onSubmit(pw, persist) },
                    enabled = pw.isNotEmpty(),
                    modifier = Modifier.fillMaxWidth(),
                ) { Text(say("连接", "Connect")) }
                TextButton(onClick = onCancel, modifier = Modifier.fillMaxWidth()) {
                    Text(say("取消", "Cancel"), color = Color.White.copy(alpha = 0.7f))
                }
            }
        }
    }
}

@Composable
private fun InScreenHostKeyPrompt(
    changed: Boolean,
    fingerprint: String,
    message: String,
    onConfirm: () -> Unit,
    onCancel: () -> Unit,
) {
    Box(
        contentAlignment = Alignment.Center,
        modifier = Modifier
            .fillMaxSize()
            .background(TermBgColor)
            .padding(horizontal = 24.dp),
    ) {
        Surface(
            shape = RoundedCornerShape(22.dp),
            color = Color(0xFF1A1D24),
            modifier = Modifier.widthIn(max = 380.dp).fillMaxWidth(),
        ) {
            Column(
                horizontalAlignment = Alignment.CenterHorizontally,
                modifier = Modifier.padding(22.dp),
            ) {
                Icon(
                    Icons.Outlined.WarningAmber,
                    null,
                    tint = if (changed) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary,
                    modifier = Modifier.size(36.dp),
                )
                Spacer(Modifier.height(10.dp))
                Text(
                    if (changed) say("服务器指纹已变更", "Host Fingerprint Changed") else say("核对服务器指纹", "Verify Server Fingerprint"),
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                    textAlign = TextAlign.Center,
                )
                Spacer(Modifier.height(6.dp))
                Text(message, style = MaterialTheme.typography.bodySmall, color = Color.White.copy(alpha = 0.74f), textAlign = TextAlign.Center)
                Spacer(Modifier.height(14.dp))
                Fingerprint(fingerprint)
                Spacer(Modifier.height(16.dp))
                Button(
                    onClick = onConfirm,
                    colors = if (changed) androidx.compose.material3.ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error)
                    else androidx.compose.material3.ButtonDefaults.buttonColors(),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text(if (changed) say("移除旧指纹并重连", "Forget Old Key & Reconnect") else say("信任并连接", "Trust & Connect"))
                }
                TextButton(onClick = onCancel, modifier = Modifier.fillMaxWidth()) {
                    Text(say("取消", "Cancel"), color = Color.White.copy(alpha = 0.7f))
                }
            }
        }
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
private fun RememberPassword(checked: Boolean, change: (Boolean) -> Unit) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Text(say("记住密码", "Remember password"), modifier = Modifier.weight(1f))
        androidx.compose.material3.Switch(checked = checked, onCheckedChange = change)
    }
}

@Composable
internal fun PasswordDialog(message: String, initialRemember: Boolean, onCancel: () -> Unit, onSubmit: (String, Boolean) -> Unit) {
    var persist by remember { mutableStateOf(initialRemember) }
    var pw by remember { mutableStateOf("") }
    AlertDialog(
        onDismissRequest = {},
        title = { Text(say("输入密码", "Enter password")) },
        text = {
            Column {
                Text(message)
                Spacer(Modifier.height(12.dp))
                OutlinedTextField(
                    pw, { pw = it }, label = { Text(say("密码", "Password")) }, singleLine = true, modifier = Modifier.fillMaxWidth(),
                    visualTransformation = PasswordVisualTransformation(),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Go),
                    keyboardActions = KeyboardActions(onGo = { if (pw.isNotEmpty()) onSubmit(pw, persist) }),
                )
                Spacer(Modifier.height(6.dp))
                RememberPassword(persist) { persist = it }
            }
        },
        confirmButton = {
            TextButton(onClick = { onSubmit(pw, persist) }, enabled = pw.isNotEmpty()) { Text(say("连接", "Connect")) }
        },
        dismissButton = { TextButton(onClick = onCancel) { Text(say("取消", "Cancel")) } },
    )
}

// endregion
