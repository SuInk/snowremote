package com.anyremote.app.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.TextButton
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CenterAlignedTopAppBar
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.style.TextOverflow
import android.content.Context
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AccountCircle
import androidx.compose.material.icons.outlined.Bolt
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.Key
import androidx.compose.material.icons.outlined.NetworkCheck
import androidx.compose.material.icons.outlined.SwapVert
import androidx.compose.material.icons.outlined.TouchApp
import androidx.compose.material3.Icon
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.anyremote.app.stream.BigBar
import com.anyremote.app.stream.NetworkStatus
import com.anyremote.app.stream.SavedStreamBarEditor
import com.anyremote.app.core.AppModel
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.runtime.remember
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.getValue
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.TextButton

/// 我的: the account, then what goes for this phone whatever computer it is on. What is a computer's own
/// (how it shows, 画质, 声音…) is in its 编辑.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(model: AppModel) {
    val prefs = LocalContext.current.getSharedPreferences("anyremote", Context.MODE_PRIVATE)
    var page by remember { mutableStateOf<String?>(null) }
    var big by remember { mutableStateOf(prefs.getBoolean(BigBar.KEY, BigBar.STANDARD)) }
    fun turnBig(v: Boolean) { big = v; prefs.edit().putBoolean(BigBar.KEY, v).apply() }
    var pinned by remember { mutableStateOf(prefs.getBoolean(NetworkStatus.PINNED, false)) }
    Scaffold(topBar = { CenterAlignedTopAppBar(title = { Text("我的") }) }) { inner ->
        LazyColumn(contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = inner.calculateTopPadding() + 8.dp, bottom = 24.dp)) {
            item {
                val acct = model.account
                val shown = model.tailnet.status.shown
                Group("") {
                    AccountRow(
                        {
                            if (acct.signedIn) AccountAvatar(acct, 52.dp)
                            else if (model.onSomeAccount) TailnetAvatar(shown, 52.dp)
                            else Icon(Icons.Outlined.AccountCircle, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(52.dp))
                        },
                        if (acct.signedIn) acct.profile.name.ifEmpty { "已登录" } else shown?.title ?: "登录",
                        when {
                            acct.signedIn && model.tailnet.status.running && !acct.pending -> "2 个账号已连接"
                            acct.signedIn -> accountSub(model)
                            model.onSomeAccount -> "${shown?.service ?: "Tailscale"} ${if (model.tailnet.status.running) "已连接" else "没连上"}"
                            else -> "登录后，在外面也能连电脑"
                        },
                    ) { page = if (model.onSomeAccount) "network" else "signin" }
                }
            }
            item {
                Group("") {
                    SwitchRow("大按钮", BigBar.NOTE, big, Icons.Outlined.TouchApp) { turnBig(it) }
                    Divider(56.dp)
                    IconRow(Icons.Outlined.SwapVert, "底部按钮的顺序") { page = "bar" }
                    Divider(56.dp)
                    SwitchRow("画面上显示网络状态", "左上角一小列：延时、帧率和丢包", pinned, Icons.Outlined.NetworkCheck) {
                        pinned = it
                        prefs.edit().putBoolean(NetworkStatus.PINNED, it).apply()
                    }
                }
                Note("显示方式、画质和声音跟着每台电脑走：在「电脑」页点那台电脑的「⋯」›「编辑」。")
            }
            item {
                Group("") {
                    SwitchRow("打开时自动连接", "连上次那台电脑", model.autoConnect, Icons.Outlined.Bolt) { model.turnAutoConnect(it) }
                    Divider(56.dp)
                    if (!model.onSomeAccount) {
                        IconRow(Icons.Outlined.Hub, "自己的网络", "Headscale、WireGuard 等") { page = "own" }
                        Divider(56.dp)
                    }
                    IconRow(Icons.Outlined.Key, "服务器密码和密钥") { page = "keys" }
                }
            }
            item { Group("") { IconRow(Icons.Outlined.Info, "关于 AnyRemote", value = appVersion()) { page = "about" } } }
        }
    }
    val back = { page = null }
    when (page) {
        "network" -> NetworkAccountsPage(model, back)
        "own" -> OwnNetworksPage(model, back)
        "signin" -> SignInPage(model, back)
        "bar" -> SavedStreamBarEditor(big, { turnBig(it) }, back)
        "keys" -> Dialog(onDismissRequest = back, properties = DialogProperties(usePlatformDefaultWidth = false)) { SshCredentialsScreen(model, back) }
        "about" -> SubPage("关于", back) {
            item {
                Group("") {
                    Row2("版本", "${appVersion()}（安卓预览版）")
                    Divider()
                    Row2("本机 ID", model.deviceId.take(12))
                }
                Note("全程端到端加密，经 Tailscale 中继时中继也看不到内容。")
            }
        }
    }
}

/// The one sign-in page, over whatever asked for it.
@Composable
internal fun SignInPage(model: AppModel, close: () -> Unit) {
    val done = { model.account.error = null; close() }
    Dialog(onDismissRequest = done, properties = DialogProperties(usePlatformDefaultWidth = false)) { SignInScreen(model, done) }
}

/// A full-screen page one level down in 设置, with 返回.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun SubPage(title: String, onClose: () -> Unit, back: String = "返回", action: @Composable () -> Unit = {}, content: androidx.compose.foundation.lazy.LazyListScope.() -> Unit) {
    Dialog(onDismissRequest = onClose, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        BackHandler(onBack = onClose)
        Scaffold(topBar = {
            CenterAlignedTopAppBar(
                title = { Text(title) },
                navigationIcon = { TextButton(onClick = onClose) { Text(back) } },
                actions = { action() },
            )
        }) { inner ->
            LazyColumn(
                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = inner.calculateTopPadding() + 8.dp, bottom = 24.dp),
                modifier = Modifier.fillMaxSize(),
                content = content,
            )
        }
    }
}

@Composable
internal fun Group(title: String, content: @Composable () -> Unit) {
    Column(Modifier.padding(bottom = 20.dp)) {
        if (title.isNotEmpty()) Text(title, style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(start = 16.dp, bottom = 6.dp))
        Surface(modifier = Modifier.fillMaxWidth(), shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainer, contentColor = MaterialTheme.colorScheme.onSurface) {
            Column { content() }
        }
    }
}

@Composable
internal fun Divider(start: Dp = 16.dp) = HorizontalDivider(Modifier.padding(start = start), color = MaterialTheme.colorScheme.outlineVariant)

@Composable
internal fun Row2(label: String, value: String, color: Color = Color.Unspecified, onClick: (() -> Unit)? = null) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier
            .fillMaxWidth()
            .let { if (onClick != null) it.clickable(onClick = onClick) else it }
            .padding(horizontal = 16.dp, vertical = 14.dp),
    ) {
        Text(label, color = color, modifier = Modifier.weight(1f))
        Spacer(Modifier.width(12.dp))
        Text(value, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/// The version this app was built as (build.gradle.kts).
@Composable
private fun appVersion(): String {
    val ctx = androidx.compose.ui.platform.LocalContext.current
    return remember { ctx.packageManager.getPackageInfo(ctx.packageName, 0).versionName.orEmpty() }
}
