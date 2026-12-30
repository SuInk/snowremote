package com.anyremote.app.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Key
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.anyremote.app.R
import com.anyremote.app.core.ACCOUNT_SERVICE
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.say

/// One way to sign in on the sign-in page.
private class SignInWay(val key: String, val name: String, val icon: @Composable () -> Unit, val start: () -> Unit)

/// The one sign-in page, the same as the iPhone's and the Mac's: Tailscale, what reaches the computer
/// from anywhere, as the one large button, the ways into the AnyRemote account as a row of round icons
/// (GitHub, Google, Apple, Passkey), a person's own network, and 服务条款 and 隐私政策 at the foot. No
/// fields. Opened from the line under the computers and from 设置 › 账号.
@Composable
fun SignInScreen(model: AppModel, close: (() -> Unit)? = null, anyRemoteOnly: Boolean = false) {
    val acct = model.account
    val tn = model.tailnet
    val ctx = LocalContext.current
    val uri = LocalUriHandler.current
    LaunchedEffect(Unit) { acct.loadProviders() }
    val onTailscale = remember { tn.status.running } // opened from there, for the AnyRemote account too
    LaunchedEffect(acct.signedIn, tn.status.running) { if (acct.signedIn || (tn.status.running && !onTailscale)) close?.invoke() }
    DisposableEffect(Unit) { onDispose { acct.forgetNewWay() } }

    var own by remember { mutableStateOf(false) }
    if (own) return OwnNetworksPage(model) { own = false }

    val tint = MaterialTheme.colorScheme.onSurface
    fun brand(id: Int, tinted: Boolean, size: Int = 22): @Composable () -> Unit = {
        Icon(painterResource(id), null, tint = if (tinted) tint else Color.Unspecified, modifier = Modifier.size(size.dp))
    }
    val ways = buildList {
        val p = acct.providers ?: return@buildList
        if (p.gitHubOn) add(SignInWay("github", "GitHub", brand(R.drawable.brand_github, true)) { acct.signInWithGitHub(ctx) })
        if (p.googleWebClientId != null) add(SignInWay("google", "Google", brand(R.drawable.brand_google, false)) { acct.signInWithGoogle(ctx) })
        if (p.appleOn) add(SignInWay("apple", "Apple", brand(R.drawable.brand_apple, true, 24)) { acct.signInWithApple(ctx) })
        if (p.passkey) add(SignInWay("passkey", "Passkey", { Icon(Icons.Outlined.Key, null, tint = tint, modifier = Modifier.size(24.dp)) }) { acct.signInWithPasskey(ctx) })
    }
    val busy = acct.oauthInFlight

    Box(
        Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background).statusBarsPadding().navigationBarsPadding(),
        contentAlignment = Alignment.TopCenter,
    ) {
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            modifier = Modifier.widthIn(max = 480.dp).verticalScroll(rememberScrollState()).padding(horizontal = 24.dp),
        ) {
            Row(Modifier.fillMaxWidth().padding(top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(if (acct.newWay != null && !acct.usingExisting) "以前用过 SnowRemote 吗？" else "", style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold, color = tint, modifier = Modifier.weight(1f))
                if (acct.newWay != null) TextButton(onClick = { acct.leaveNewWay() }, enabled = !acct.working) { Text("返回") }
                else if (close != null) TextButton(onClick = close) { Text("取消") }
            }
            acct.newWay?.takeIf { !acct.usingExisting }?.let { w ->
                val name = wayName(w.provider)
                Spacer(Modifier.height(12.dp))
                Text(
                    "这是你第一次用 $name${if (w.label.isEmpty()) " " else "（${w.label}）"}登录。以前用别的方式登录过，就选「以前用过」。",
                    style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.fillMaxWidth(),
                )
                Spacer(Modifier.height(24.dp))
                Choice("以前用过", "用原来的方式登录一次", !acct.working) { acct.useExisting() }
                Spacer(Modifier.height(10.dp))
                Choice("第一次用", "直接开始", !acct.working) { acct.createNew() }
                if (acct.busy) {
                    Spacer(Modifier.height(16.dp))
                    CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 20.dp.coerceAtMost(2.dp))
                }
                acct.error?.let {
                    Spacer(Modifier.height(12.dp))
                    Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.fillMaxWidth())
                }
                return@Column
            }
            val showAnyRemoteFocus = true
            Icon(painterResource(R.drawable.ic_launcher), null, tint = Color.Unspecified, modifier = Modifier.padding(top = 12.dp).size(60.dp).clip(RoundedCornerShape(14.dp)))
            Text(
                when {
                    acct.usingExisting -> "用原来的方式登录"
                    showAnyRemoteFocus -> say("登录 SnowRemote 账号", "Sign in to SnowRemote")
                    else -> say("连接你的电脑", "Connect your computer")
                },
                style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold, color = tint, modifier = Modifier.padding(top = 16.dp),
            )
            Text(
                when {
                    acct.usingExisting -> "登录后，${wayName(acct.newWay?.provider ?: "")} 也会绑上，以后两种方式都能用"
                    showAnyRemoteFocus -> say("同一账号的电脑和手机会自动互信、免配对码（不含中继功能，跨网互联需使用内置 Tailscale 等服务）", "Devices on the same account trust each other automatically with no pairing code (no relay; use built-in Tailscale across networks)")
                    else -> say("两边登录同一个 Tailscale 账号", "Use the same Tailscale account on both")
                },
                style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
                modifier = Modifier.padding(top = 6.dp),
            )
            if (!acct.usingExisting && !showAnyRemoteFocus) {
                Button(
                    onClick = { tn.login(ctx) }, enabled = !tn.status.running, shape = RoundedCornerShape(16.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.onSurface, contentColor = MaterialTheme.colorScheme.surface),
                    modifier = Modifier.padding(top = 24.dp).fillMaxWidth().height(54.dp),
                ) {
                    Icon(Icons.Outlined.Hub, null, modifier = Modifier.size(20.dp))
                    Spacer(Modifier.width(10.dp))
                    Text(say("用 Tailscale 登录", "Sign in with Tailscale"), style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
                }
                Row(Modifier.padding(top = 26.dp).fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    HorizontalDivider(Modifier.weight(1f))
                    Text(say("或者登录 SnowRemote 账号", "Or sign in to SnowRemote"), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    HorizontalDivider(Modifier.weight(1f))
                }
            }
            Box(Modifier.padding(top = 14.dp).fillMaxWidth().heightIn(min = 90.dp), contentAlignment = Alignment.Center) {
                when {
                    ways.isEmpty() && acct.providersFailed -> TextButton(onClick = { acct.loadProviders(force = true) }) { Text("连不上账号服务，重试") }
                    ways.isEmpty() -> CircularProgressIndicator(Modifier.size(22.dp), strokeWidth = 2.dp)
                    else -> Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.Top) {
                        for (w in ways) RoundWay(w, busy == w.key, busy == null && !acct.working, w.key == acct.lastWay, Modifier.weight(1f))
                    }
                }
            }
            if (!acct.usingExisting && !showAnyRemoteFocus && ways.isNotEmpty()) {
                Text(
                    say("SnowRemote 账号不具备中继功能，如需跨网互联请使用内置 Tailscale 等服务。", "SnowRemote accounts do not provide traffic relaying; use built-in Tailscale or another network service across networks."),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.padding(top = 10.dp).fillMaxWidth(),
                )
            }
            acct.error?.let {
                Spacer(Modifier.height(12.dp))
                Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.fillMaxWidth())
            }
            tn.status.error?.takeIf { tn.status.state == "error" }?.let {
                Spacer(Modifier.height(12.dp))
                Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.fillMaxWidth())
            }
            TextButton(onClick = { own = true }, modifier = Modifier.padding(top = 16.dp)) { Text(say("用自己的网络（Headscale、WireGuard 等）", "Use your own network (Headscale, WireGuard…)")) }
            Row(Modifier.padding(top = 24.dp), verticalAlignment = Alignment.CenterVertically) {
                val faint = MaterialTheme.colorScheme.outline
                val small = MaterialTheme.typography.labelMedium
                val link = PaddingValues(horizontal = 4.dp)
                Text("继续即表示同意", style = small, color = faint)
                TextButton(onClick = { uri.openUri("$ACCOUNT_SERVICE/terms") }, contentPadding = link) { Text("服务条款", style = small) }
                Text("和", style = small, color = faint)
                TextButton(onClick = { uri.openUri("$ACCOUNT_SERVICE/privacy") }, contentPadding = link) { Text("隐私政策", style = small) }
            }
            Spacer(Modifier.height(16.dp))
        }
    }
}

/// One answer to 以前用过 AnyRemote 吗？
@Composable
private fun Choice(title: String, sub: String, enabled: Boolean, onClick: () -> Unit) {
    OutlinedButton(
        onClick = onClick, enabled = enabled, shape = RoundedCornerShape(14.dp),
        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 14.dp), modifier = Modifier.fillMaxWidth(),
    ) {
        Column(Modifier.fillMaxWidth()) {
            Text(title, fontWeight = FontWeight.SemiBold, color = MaterialTheme.colorScheme.onSurface)
            Spacer(Modifier.height(2.dp))
            Text(sub, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

/// One way into the AnyRemote account: its mark in a circle, over its name.
@Composable
private fun RoundWay(w: SignInWay, spinning: Boolean, enabled: Boolean, last: Boolean, modifier: Modifier) {
    val label = "使用 ${w.name} 登录" + if (last) "，上次使用" else ""
    Column(
        modifier.clip(RoundedCornerShape(14.dp)).clickable(enabled = enabled, role = Role.Button, onClick = w.start)
            .clearAndSetSemantics { contentDescription = label; role = Role.Button; if (!enabled) disabled() else onClick { w.start(); true } }
            .alpha(if (enabled || spinning) 1f else 0.45f).padding(vertical = 6.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Surface(shape = CircleShape, color = MaterialTheme.colorScheme.surfaceVariant, shadowElevation = 1.dp, modifier = Modifier.size(54.dp)) {
            Box(contentAlignment = Alignment.Center) {
                if (spinning) CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp) else w.icon()
            }
        }
        Text(
            if (w.key == "passkey") "通行密钥" else w.name, style = MaterialTheme.typography.labelMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, modifier = Modifier.padding(top = 7.dp),
        )
        if (last) Text("上次使用", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.primary, maxLines = 1)
    }
}
