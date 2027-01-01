package com.anyremote.app.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.Laptop
import androidx.compose.material.icons.outlined.MoreHoriz
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.WebAsset
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.animation.animateColorAsState
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material.icons.filled.GridView
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.sp
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.AppUpdater
import com.anyremote.app.core.HostInfo
import com.anyremote.app.core.say
import com.anyremote.app.stream.StreamScreen

@Composable
fun Root(model: AppModel) {
    LaunchedEffect(model.active) { if (model.active) model.updater.check(manual = false) }
    val target = model.streaming
    val ssh = model.ssh.session
    val desk = model.ssh.desktop
    if (model.terminal != null) {
        AnyRemoteTheme(dark = true) { RemoteTerminalScreen(model, model.terminal!!) }
    } else if (desk != null) {
        AnyRemoteTheme(dark = true) { DesktopScreen(model, desk) }
    } else if (ssh != null) {
        AnyRemoteTheme(dark = true) { SshTerminalScreen(model, ssh) } // a terminal is always on black
    } else if (target != null) {
        BackHandler { model.streaming = null }
        AnyRemoteTheme(dark = true) { StreamScreen(model, target) } // always on black
    } else {
        // 编辑 on 电脑 puts its own bar in the tabs' place.
        var arranging by remember { mutableStateOf(false) }
        val rootCtx = LocalContext.current
        var workspaceShowUrgent by remember(rootCtx) {
            mutableStateOf(rootCtx.getSharedPreferences(WorkspaceUiPrefs.PREFS, android.content.Context.MODE_PRIVATE).getBoolean(WorkspaceUiPrefs.SHOW_URGENT, true))
        }
        val pages = rememberSaveableStateHolder()
        Scaffold(
            bottomBar = {
                if (!arranging) FloatingTabs {
                    TabItem(model, AppModel.Tab.DEVICES, say("电脑", "Computers"), Icons.Outlined.Laptop, model.announcements.unread.takeIf { it > 0 } ?: if (model.newNearby) -1 else 0)
                    TabItem(
                        model, AppModel.Tab.TERMINALS, say("工作台", "Workspace"), Icons.Filled.GridView,
                        if (workspaceShowUrgent) model.windowsNeedingYou + model.terminalsNeedingYou else 0,
                        selected = model.tab == AppModel.Tab.TERMINALS || model.tab == AppModel.Tab.WINDOWS,
                    )
                    val notices = model.account.approvals.size
                    val needsAttention = model.tailnet.status.state == "error" || model.updater.available != null
                    TabItem(model, AppModel.Tab.SETTINGS, say("设置", "Settings"), Icons.Filled.Settings,
                        if (notices == 0 && needsAttention) -1 else notices)
                }
            },
        ) { inner ->
            Box(Modifier.padding(bottom = inner.calculateBottomPadding())) {
                val current = if (model.tab == AppModel.Tab.WINDOWS) AppModel.Tab.TERMINALS else model.tab
                pages.SaveableStateProvider(current.name) {
                    when (current) {
                        AppModel.Tab.WINDOWS, AppModel.Tab.TERMINALS -> {
                            // Like iOS, the empty workspace starts with discovery and manual setup.
                            // Keep saved SSH servers and in-progress connections reachable.
                            if (!model.connection.live && model.computers.first.isEmpty() && model.ssh.hosts.isEmpty()) {
                                DevicesScreen(model, arranging, say("工作台", "Workspace")) { arranging = it }
                            } else {
                                WorkspaceScreen(model) { workspaceShowUrgent = it }
                            }
                        }
                        AppModel.Tab.DEVICES -> DevicesScreen(model, arranging) { arranging = it }
                        AppModel.Tab.SETTINGS -> SettingsScreen(model)
                    }
                }
            }
        }
    }

    if (target != null) com.anyremote.app.stream.RemoteSound(model)
    ComputerToolsHost(model)
    GotNotice(model)

    model.account.mergeOffer?.let { MergeDialog(model.account, it) }
    model.account.approvals.firstOrNull()?.let { ApprovalDialog(model.account, it) }
    UnlockHost(model)
    PortForwardHost(model)
    AppUpdateHost(model.updater)

    model.serverDraft?.let { d -> SshHostSheet(model, d, saved = { model.ssh.open(it) }) { model.serverDraft = null } }
    AskingSheet(model)
    var signInFromTailnet by remember { mutableStateOf(false) }
    val ctx = LocalContext.current
    if (model.tailnet.remindAnyRemote && !model.account.signedIn && !signInFromTailnet) {
        val service = model.tailnet.status.shown?.service ?: "Tailscale"
        AlertDialog(
            onDismissRequest = { model.tailnet.dismissAnyRemoteRemind() },
            title = { Text("$service 已登录，是否登录 SnowRemote 账号？") },
            text = { Text("登录同一账号的设备可自动互信，配合内置 Tailscale 即可跨网连接。") },
            confirmButton = {
                TextButton(onClick = {
                    model.tailnet.dismissAnyRemoteRemind()
                    signInFromTailnet = true
                }) { Text("登录 SnowRemote") }
            },
            dismissButton = {
                TextButton(onClick = { model.tailnet.dismissAnyRemoteRemind() }) { Text("暂不") }
            },
        )
    }
    var showTailscaleRemind by remember { mutableStateOf(false) }
    LaunchedEffect(model.account.remindTailscale, signInFromTailnet, model.showSignInSheet) {
        if (model.account.remindTailscale && !signInFromTailnet && !model.showSignInSheet) {
            kotlinx.coroutines.delay(220)
            showTailscaleRemind = true
        } else {
            showTailscaleRemind = false
        }
    }
    if (showTailscaleRemind && model.account.remindTailscale && !model.tailnet.status.running && !model.wireguard.on && !signInFromTailnet && !model.showSignInSheet) {
        AlertDialog(
            onDismissRequest = {
                showTailscaleRemind = false
                model.account.dismissTailscaleRemind()
            },
            title = { Text("已登录 SnowRemote，是否连接内置 Tailscale？") },
            text = { Text("同账号设备已开启自动互信；如需跨网远程连接，请继续登录内置 Tailscale。") },
            confirmButton = {
                TextButton(onClick = {
                    showTailscaleRemind = false
                    model.account.dismissTailscaleRemind()
                    model.tailnet.login(ctx)
                }) { Text("登录 Tailscale") }
            },
            dismissButton = {
                TextButton(onClick = {
                    showTailscaleRemind = false
                    model.account.dismissTailscaleRemind()
                }) { Text("暂不") }
            },
        )
    }
    if (signInFromTailnet || model.showSignInSheet) {
        val close = {
            model.account.error = null
            signInFromTailnet = false
            model.showSignInSheet = false
            model.emailSignInRequested = false
        }
        Dialog(onDismissRequest = close, properties = DialogProperties(usePlatformDefaultWidth = false)) {
            SignInScreen(model, close, anyRemoteOnly = true)
        }
    }
    model.alert?.let { NoticeSheet("", it) { model.alert = null } }
    model.connectPrompt?.let { p -> FailureSheet(model, p.name, p.failure, { model.connectPrompt = null }, p.retry) }
}

@Composable
private fun FloatingTabs(content: @Composable androidx.compose.foundation.layout.RowScope.() -> Unit) {
    val colors = MaterialTheme.colorScheme
    Box(Modifier.fillMaxWidth().navigationBarsPadding().padding(horizontal = 12.dp, vertical = 8.dp),
        contentAlignment = Alignment.Center) {
        Row(
            Modifier.widthIn(max = 286.dp).fillMaxWidth()
                .shadow(9.dp, CircleShape, ambientColor = Color.Black.copy(alpha = .18f),
                    spotColor = Color.Black.copy(alpha = .20f))
                .background(colors.surfaceContainerHigh.copy(alpha = .96f), CircleShape)
                .border(.7.dp, colors.outlineVariant, CircleShape)
                .padding(4.dp).selectableGroup(),
            verticalAlignment = Alignment.CenterVertically,
            content = content,
        )
    }
}

@Composable
private fun androidx.compose.foundation.layout.RowScope.TabItem(
    model: AppModel, tab: AppModel.Tab, label: String, icon: ImageVector, badge: Int,
    selected: Boolean = model.tab == tab,
) {
    val colors = MaterialTheme.colorScheme
    val tint by animateColorAsState(if (selected) colors.primary else colors.onSurface, label = "tab tint")
    val fill by animateColorAsState(if (selected) colors.surfaceContainerHighest else Color.Transparent, label = "tab selection")
    Column(
        Modifier.weight(1f).heightIn(min = 54.dp).clip(CircleShape).background(fill)
            .selectable(selected, role = Role.Tab, onClick = { model.tab = tab })
            .padding(vertical = 4.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = androidx.compose.foundation.layout.Arrangement.Center,
    ) {
        BadgedBox(badge = { if (badge > 0) Badge { Text("$badge") } else if (badge < 0) Badge() }) {
            Icon(icon, contentDescription = null, tint = tint, modifier = Modifier.size(26.dp))
        }
        Text(label, color = tint, fontSize = 11.sp, lineHeight = 14.sp, fontWeight = FontWeight.SemiBold,
            maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

@Composable
private fun AppUpdateHost(updater: AppUpdater) {
    val rel = updater.available ?: return
    if (!updater.dialogShown) return
    val sizeText = rel.sizeLabel?.let { " · $it" }.orEmpty()
    AlertDialog(
        onDismissRequest = { updater.dismissDialog() },
        title = { Text(if (updater.websiteOnly) "请前往官网下载" else "发现新版本 v${rel.version}") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                Text("当前版本 v${updater.currentVersion}$sizeText", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                if (updater.websiteOnly && updater.statusMessage == null) {
                    Spacer(Modifier.height(10.dp))
                    Text(say("请从 snowremote.com 安装 SnowRemote。新版会单独安装，不会自动卸载旧版。确认新版能连接电脑后，请手动卸载旧版 AnyRemote，保留 SnowRemote。",
                        "Install SnowRemote from snowremote.com. It installs separately and leaves the old app in place. Once you can connect to your computer with SnowRemote, uninstall the old AnyRemote app and keep SnowRemote."))
                }
                if (rel.notes.isNotEmpty()) {
                    val codeBg = MaterialTheme.colorScheme.surfaceContainerHighest
                    val linkColor = MaterialTheme.colorScheme.primary
                    Spacer(Modifier.height(10.dp))
                    rel.notes.take(6).forEach { note ->
                        val formatted = remember(note, codeBg, linkColor) {
                            parseReleaseNoteMarkdown("• $note", codeBg, linkColor)
                        }
                        Text(formatted, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(bottom = 4.dp))
                    }
                }
                if (updater.downloading) {
                    Spacer(Modifier.height(12.dp))
                    val p = updater.progress
                    if (p != null) {
                        LinearProgressIndicator(progress = { p }, modifier = Modifier.fillMaxWidth())
                        val mb = updater.downloadedBytes / (1024.0 * 1024.0)
                        val tot = updater.totalBytes / (1024.0 * 1024.0)
                        Text(
                            String.format("正在下载 %.1f / %.1f MB (%.0f%%)", mb, tot, p * 100f),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(top = 6.dp),
                        )
                    } else {
                        LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                        Text("正在下载安装包…", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(top = 6.dp))
                    }
                }
                if (updater.needsInstallPermission) {
                    Spacer(Modifier.height(10.dp))
                    Text("请先在系统设置中允许 SnowRemote「安装未知应用」，授权后返回点「继续安装」。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.primary)
                }
                updater.statusMessage?.let { msg ->
                    Spacer(Modifier.height(8.dp))
                    Text(msg, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
                }
            }
        },
        confirmButton = {
            when {
                updater.websiteOnly -> TextButton(onClick = { updater.openWebsite() }) { Text("前往官网下载") }
                updater.downloading -> TextButton(onClick = { updater.cancelDownload() }) { Text("取消下载") }
                updater.needsInstallPermission -> Row {
                    TextButton(onClick = { updater.openInstallPermissionSettings() }) { Text("去授权") }
                    TextButton(onClick = { updater.retryInstall() }) { Text("继续安装") }
                }
                updater.readyApk != null -> TextButton(onClick = { updater.retryInstall() }) { Text("立即安装") }
                updater.statusMessage != null -> Row {
                    TextButton(onClick = { updater.openWebsite() }) { Text("前往官网") }
                    TextButton(onClick = { updater.startDownload() }) { Text("重试") }
                }
                else -> TextButton(onClick = { updater.startDownload() }) { Text("立即更新") }
            }
        },
        dismissButton = {
            if (!updater.downloading) {
                Row {
                    TextButton(onClick = { updater.skipCurrent() }) { Text("跳过此版本") }
                    TextButton(onClick = { updater.dismissDialog() }) { Text("稍后") }
                }
            }
        },
    )
}

internal fun parseReleaseNoteMarkdown(raw: String, codeBg: Color, linkColor: Color): AnnotatedString = buildAnnotatedString {
    var i = 0
    val n = raw.length
    while (i < n) {
        when {
            raw.startsWith("**", i) -> {
                val end = raw.indexOf("**", i + 2)
                if (end > i + 2) {
                    withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) {
                        append(raw.substring(i + 2, end))
                    }
                    i = end + 2
                } else {
                    append("**")
                    i += 2
                }
            }
            raw[i] == '`' -> {
                val end = raw.indexOf('`', i + 1)
                if (end > i + 1) {
                    withStyle(SpanStyle(fontFamily = FontFamily.Monospace, background = codeBg)) {
                        append(raw.substring(i + 1, end))
                    }
                    i = end + 1
                } else {
                    append('`')
                    i++
                }
            }
            raw[i] == '[' -> {
                val closeBracket = raw.indexOf(']', i + 1)
                if (closeBracket > i + 1 && closeBracket + 1 < n && raw[closeBracket + 1] == '(') {
                    val closeParen = raw.indexOf(')', closeBracket + 2)
                    if (closeParen > closeBracket + 2) {
                        val label = raw.substring(i + 1, closeBracket)
                        val url = raw.substring(closeBracket + 2, closeParen).trim()
                        if (url.startsWith("https://") || url.startsWith("http://")) {
                            withLink(
                                LinkAnnotation.Url(
                                    url = url,
                                    styles = TextLinkStyles(SpanStyle(color = linkColor, textDecoration = TextDecoration.Underline)),
                                ),
                            ) { append(label) }
                            i = closeParen + 1
                            continue
                        }
                    }
                }
                append('[')
                i++
            }
            raw[i] == '*' -> {
                val end = raw.indexOf('*', i + 1)
                if (end > i + 1) {
                    withStyle(SpanStyle(fontStyle = FontStyle.Italic)) {
                        append(raw.substring(i + 1, end))
                    }
                    i = end + 1
                } else {
                    append('*')
                    i++
                }
            }
            else -> {
                append(raw[i])
                i++
            }
        }
    }
}
