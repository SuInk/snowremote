package com.anyremote.app.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.outlined.AccountCircle
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.Laptop
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.WebAsset
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.Scaffold
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.HostInfo
import com.anyremote.app.stream.StreamScreen

@Composable
fun Root(model: AppModel) {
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
        Scaffold(
            bottomBar = {
                if (!arranging) NavigationBar {
                    TabItem(model, AppModel.Tab.DEVICES, "电脑", Icons.Outlined.Laptop, if (model.newNearby) -1 else 0)
                    TabItem(model, AppModel.Tab.WINDOWS, "窗口", Icons.Outlined.WebAsset, model.windowsNeedingYou)
                    TabItem(model, AppModel.Tab.TERMINALS, "终端", Icons.Outlined.Terminal, model.terminalsNeedingYou)
                    TabItem(model, AppModel.Tab.SETTINGS, "我的", Icons.Outlined.AccountCircle, if (model.account.approvals.isNotEmpty() || model.tailnet.status.state == "error") -1 else 0)
                }
            },
        ) { inner ->
            Box(Modifier.padding(bottom = inner.calculateBottomPadding())) {
                when (model.tab) {
                    AppModel.Tab.WINDOWS -> WindowsScreen(model)
                    AppModel.Tab.TERMINALS -> TerminalsScreen(model)
                    AppModel.Tab.DEVICES -> DevicesScreen(model, arranging) { arranging = it }
                    AppModel.Tab.SETTINGS -> SettingsScreen(model)
                }
            }
        }
    }

    if (target != null) com.anyremote.app.stream.RemoteSound(model)
    ComputerToolsHost(model)

    model.account.linkResult?.let { LinkResultDialog(model.account, it) }
    model.account.mergeOffer?.let { MergeDialog(model.account, it) }
    model.account.recoveryToShow?.let { RecoveryCodeDialog(model.account, it) }
    if (model.account.recoveryToShow == null) model.account.approvals.firstOrNull()?.let { ApprovalDialog(model.account, it) }
    UnlockHost(model)
    PortForwardHost(model)

    var signInFromTailnet by remember { mutableStateOf(false) }
    if (model.tailnet.remindAnyRemote && !model.account.signedIn && !signInFromTailnet) {
        AlertDialog(
            onDismissRequest = { model.tailnet.dismissAnyRemoteRemind() },
            title = { Text("Tailscale 已登录，顺便登录 AnyRemote 吗？") },
            text = { Text("登录同一个 AnyRemote 账号后，你的电脑和手机会自动互信，连接时免认证、无需配对。") },
            confirmButton = {
                TextButton(onClick = {
                    model.tailnet.dismissAnyRemoteRemind()
                    signInFromTailnet = true
                }) { Text("登录 AnyRemote") }
            },
            dismissButton = {
                TextButton(onClick = { model.tailnet.dismissAnyRemoteRemind() }) { Text("暂不") }
            },
        )
    }
    if (signInFromTailnet) {
        val close = { model.account.error = null; signInFromTailnet = false }
        Dialog(onDismissRequest = close, properties = DialogProperties(usePlatformDefaultWidth = false)) {
            SignInScreen(model, close)
        }
    }

    model.alert?.let { msg ->
        AlertDialog(
            onDismissRequest = { model.alert = null },
            confirmButton = { TextButton(onClick = { model.alert = null }) { Text("好") } },
            text = { Text(msg) },
        )
    }
}

@Composable
private fun androidx.compose.foundation.layout.RowScope.TabItem(
    model: AppModel, tab: AppModel.Tab, label: String, icon: ImageVector, badge: Int,
) {
    NavigationBarItem(
        selected = model.tab == tab,
        onClick = { model.tab = tab },
        icon = {
            BadgedBox(badge = { if (badge > 0) Badge { Text("$badge") } else if (badge < 0) Badge() }) { Icon(icon, contentDescription = null) }
        },
        label = { Text(label) },
    )
}

/// The connected computer, how it's reached, and a dot when a new computer nearby wants pairing.
/// Tapping it opens the 电脑 panel; holding it offers to disconnect.
@Composable
fun ComputerCapsule(model: AppModel, host: HostInfo) {
    var menu by remember { mutableStateOf(false) }
    Box {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .clip(RoundedCornerShape(50))
                .combinedClickable(onClick = { model.tab = AppModel.Tab.DEVICES }, onLongClick = { menu = true })
                .padding(horizontal = 12.dp, vertical = 6.dp),
        ) {
            Icon(Icons.Outlined.Laptop, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(18.dp))
            Spacer(Modifier.width(7.dp))
            Text(
                host.hostname, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis,
                style = MaterialTheme.typography.titleSmall, modifier = Modifier.weight(1f, fill = false),
            )
            Text(" · ", color = MaterialTheme.colorScheme.onSurfaceVariant, style = MaterialTheme.typography.titleSmall)
            Box(Modifier.size(7.dp).background(Color(0xFF30D158), CircleShape))
            Spacer(Modifier.width(5.dp))
            Text(model.route(), color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, style = MaterialTheme.typography.bodyMedium)
            Icon(Icons.Filled.KeyboardArrowDown, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(18.dp))
            if (model.newNearby) {
                Spacer(Modifier.width(4.dp))
                Box(Modifier.size(8.dp).background(MaterialTheme.colorScheme.primary, CircleShape))
            }
        }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            if (host.canUnlock || model.unlock.settings.canUnlock) DropdownMenuItem(text = { Text("解锁电脑") }, onClick = { menu = false; model.unlock.unlockNow() })
            ComputerToolItems(model, host) { menu = false }
            DropdownMenuItem(text = { Text("断开连接", color = MaterialTheme.colorScheme.error) }, onClick = {
                menu = false
                model.disconnect()
            })
        }
    }
}
