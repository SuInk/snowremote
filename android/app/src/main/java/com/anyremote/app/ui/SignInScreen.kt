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
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.anyremote.app.R
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.say

/// One way to sign in on the sign-in page.
private class SignInWay(val key: String, val name: String, val icon: @Composable () -> Unit, val start: () -> Unit)

/// Shared by the computers page and account settings.
@Composable
fun SignInScreen(model: AppModel, close: (() -> Unit)? = null, anyRemoteOnly: Boolean = false) {
    val acct = model.account
    val tn = model.tailnet
    val ctx = LocalContext.current
    val uri = LocalUriHandler.current
    LaunchedEffect(Unit) { acct.loadProviders() }
    val onTailscale = remember { tn.status.running } // opened from there, for the AnyRemote account too
    LaunchedEffect(acct.signedIn, tn.status.running) { if (acct.signedIn || (tn.status.running && !onTailscale)) close?.invoke() }

    var own by remember { mutableStateOf(false) }
    if (own) return OwnNetworksPage(model) { own = false }

    val tint = MaterialTheme.colorScheme.onSurface
    fun brand(id: Int, tinted: Boolean, size: Int = 22): @Composable () -> Unit = {
        Icon(painterResource(id), null, tint = if (tinted) tint else Color.Unspecified, modifier = Modifier.size(size.dp))
    }
    val ways = buildList {
        val p = acct.providers ?: return@buildList
        if (p.gitHubOn) add(SignInWay("github", "GitHub", brand(R.drawable.brand_github, true)) { acct.signInWithGitHub(ctx) })
        if (p.googleOn) add(SignInWay("google", "Google", brand(R.drawable.brand_google, false)) { acct.signInWithGoogle(ctx) })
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
                Spacer(Modifier.weight(1f))
                if (close != null) TextButton(onClick = close) { Text("取消") }
            }
            val showAnyRemoteFocus = true
            Icon(painterResource(R.drawable.ic_launcher), null, tint = Color.Unspecified, modifier = Modifier.padding(top = 12.dp).size(60.dp).clip(RoundedCornerShape(14.dp)))
            Text(
                when {
                    showAnyRemoteFocus -> say("登录 SnowRemote 账号", "Sign in to SnowRemote")
                    else -> say("连接你的电脑", "Connect your computer")
                },
                style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold, color = tint, modifier = Modifier.padding(top = 16.dp),
            )
            Text(
                when {
                    showAnyRemoteFocus -> say("同一账号设备自动互信；跨网搭配内置 Tailscale", "Devices on the same account trust each other automatically; use built-in Tailscale across networks.")
                    else -> say("两边登录同一个 Tailscale 账号", "Use the same Tailscale account on both")
                },
                style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
                modifier = Modifier.padding(top = 6.dp),
            )
            if (!showAnyRemoteFocus) {
                Button(
                    onClick = { tn.login(ctx) }, enabled = !tn.status.running, shape = RoundedCornerShape(16.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.onSurface, contentColor = MaterialTheme.colorScheme.surface),
                    modifier = Modifier.padding(top = 24.dp).fillMaxWidth().height(54.dp),
                ) {
                    Icon(Icons.Outlined.Hub, null, modifier = Modifier.size(20.dp))
                    Spacer(Modifier.width(10.dp))
                    Text(say("登录 Tailscale", "Sign in with Tailscale"), style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
                }
                Row(Modifier.padding(top = 26.dp).fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    HorizontalDivider(Modifier.weight(1f))
                    Text(say("或者登录 SnowRemote 账号", "Or sign in to SnowRemote"), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    HorizontalDivider(Modifier.weight(1f))
                }
            }
            Box(Modifier.padding(top = 14.dp).fillMaxWidth().heightIn(min = 90.dp), contentAlignment = Alignment.Center) {
                when {
                    ways.isEmpty() && acct.providersFailed -> TextButton(onClick = { acct.loadProviders(force = true) }) { Text("无法连接账号服务，点击重试") }
                    acct.providers != null && (ways.isEmpty() || (model.emailSignInRequested && acct.providers?.email == true)) ->
                        PasswordSignIn(acct, model.emailSignInRequested)
                    ways.isEmpty() -> CircularProgressIndicator(Modifier.size(22.dp), strokeWidth = 2.dp)
                    else -> Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        for (w in ways) SignInRow(w, busy == w.key, busy == null && !acct.working, w.key == acct.lastWay)
                    }
                }
            }
            if (!showAnyRemoteFocus && ways.isNotEmpty()) {
                Text(
                    say("仅用于设备自动互信；跨网连接请搭配内置 Tailscale。", "Used for automatic device trust; use built-in Tailscale across networks."),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.padding(top = 10.dp).fillMaxWidth(),
                )
            }
            acct.error?.let {
                Spacer(Modifier.height(12.dp))
                Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.fillMaxWidth())
                if (!model.emailSignInRequested && acct.canRetryGoogleInBrowser(link = false)) {
                    TextButton(onClick = { acct.retryGoogleInBrowser(ctx, link = false) }) {
                        Text(say("改用浏览器登录 Google", "Try Google sign-in in your browser"))
                    }
                }
            }
            tn.status.error?.takeIf { tn.status.state == "error" }?.let {
                Spacer(Modifier.height(12.dp))
                Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.fillMaxWidth())
            }
            TextButton(onClick = { own = true }, modifier = Modifier.padding(top = 16.dp)) { Text(say("使用自建网络（Headscale、WireGuard 等）", "Use a custom network (Headscale, WireGuard…)")) }
            Row(Modifier.padding(top = 24.dp), verticalAlignment = Alignment.CenterVertically) {
                val faint = MaterialTheme.colorScheme.outline
                val small = MaterialTheme.typography.labelMedium
                val link = PaddingValues(horizontal = 4.dp)
                Text("继续即表示同意", style = small, color = faint)
                TextButton(onClick = { uri.openUri("https://snowremote.com/terms") }, contentPadding = link) { Text("服务条款", style = small) }
                Text("和", style = small, color = faint)
                TextButton(onClick = { uri.openUri("https://snowremote.com/privacy") }, contentPadding = link) { Text("隐私政策", style = small) }
            }
            Spacer(Modifier.height(16.dp))
        }
    }
}

@Composable
private fun SignInRow(w: SignInWay, spinning: Boolean, enabled: Boolean, last: Boolean) {
    val name = if (w.key == "passkey") say("通行密钥", "Passkey") else w.name
    Row(
        Modifier.fillMaxWidth().heightIn(min = 52.dp).clip(RoundedCornerShape(14.dp))
            .background(MaterialTheme.colorScheme.surfaceContainer)
            .clickable(enabled = enabled, role = Role.Button, onClick = w.start)
            .alpha(if (enabled || spinning) 1f else 0.45f).padding(horizontal = 16.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Box(Modifier.size(24.dp), contentAlignment = Alignment.Center) {
            if (spinning) CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp) else w.icon()
        }
        Text(say("使用 $name 登录", "Sign in with $name"), Modifier.weight(1f),
            style = MaterialTheme.typography.titleMedium, color = MaterialTheme.colorScheme.onSurface)
        if (last) Text(say("上次使用", "Last used"), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.primary)
    }
}
