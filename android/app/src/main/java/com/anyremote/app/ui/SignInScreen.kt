package com.anyremote.app.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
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
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Key
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.anyremote.app.R
import com.anyremote.app.core.ACCOUNT_SERVICE
import com.anyremote.app.core.AppModel

/// One way to sign in on the sign-in page.
private class SignInWay(val key: String, val name: String, val icon: @Composable () -> Unit, val start: () -> Unit)

/// The one sign-in page, the same as the iPhone's and the Mac's: the app's icon, up to three large
/// buttons (GitHub, Google, Apple, as the account service takes them), the other ways as a row of small
/// icons (Passkey, Discord, Vercel, and Tailscale, the other account a computer takes), and 服务条款 ·
/// 隐私政策 at the foot. No fields and no explanations. Shown first while this phone is on neither
/// account, and from 设置 › 账号.
@Composable
fun SignInScreen(model: AppModel, skip: (() -> Unit)? = null, close: (() -> Unit)? = null) {
    val acct = model.account
    val tn = model.tailnet
    val ctx = LocalContext.current
    val uri = LocalUriHandler.current
    LaunchedEffect(Unit) { acct.loadProviders() }
    LaunchedEffect(acct.signedIn, tn.status.running) { if (acct.signedIn || tn.status.running) close?.invoke() }

    val tint = MaterialTheme.colorScheme.onSurface
    fun brand(id: Int, tinted: Boolean, size: Int = 18): @Composable () -> Unit = {
        Icon(painterResource(id), null, tint = if (tinted) tint else Color.Unspecified, modifier = Modifier.size(size.dp))
    }
    val ways = buildList {
        val p = acct.providers ?: return@buildList
        if (p.gitHubOn) add(SignInWay("github", "GitHub", brand(R.drawable.brand_github, true)) { acct.signInWithGitHub(ctx) })
        if (p.googleWebClientId != null) add(SignInWay("google", "Google", brand(R.drawable.brand_google, false)) { acct.signInWithGoogle(ctx) })
        if (p.appleOn) add(SignInWay("apple", "Apple", brand(R.drawable.brand_apple, true, 20)) { acct.signInWithApple(ctx) })
        if (p.passkey) add(SignInWay("passkey", "Passkey", { Icon(Icons.Outlined.Key, null, tint = tint, modifier = Modifier.size(20.dp)) }) { acct.signInWithPasskey(ctx) })
        if (p.discordOn) add(SignInWay("discord", "Discord", brand(R.drawable.brand_discord, false, 20)) { acct.signInWithDiscord(ctx) })
        if (p.vercelOn) add(SignInWay("vercel", "Vercel", brand(R.drawable.brand_vercel, true, 16)) { acct.signInWithVercel(ctx) })
        if (isNotEmpty() && !tn.status.running) {
            add(SignInWay("tailscale", "Tailscale", { Icon(Icons.Outlined.Hub, null, tint = tint, modifier = Modifier.size(20.dp)) }) { tn.login(ctx) })
        }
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
                Text("登录", style = MaterialTheme.typography.headlineLarge, fontWeight = FontWeight.Bold, modifier = Modifier.weight(1f))
                if (close != null) TextButton(onClick = close) { Text("取消") }
            }
            Spacer(Modifier.height(36.dp))
            Icon(painterResource(R.drawable.ic_launcher), null, tint = Color.Unspecified, modifier = Modifier.size(92.dp).clip(RoundedCornerShape(22.dp)))
            Spacer(Modifier.height(48.dp))

            when {
                ways.isEmpty() && acct.providersFailed -> {
                    Text("连不上账号服务", style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Spacer(Modifier.height(14.dp))
                    OutlinedButton(onClick = { acct.loadProviders(force = true) }, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth().height(48.dp)) { Text("重试") }
                    Spacer(Modifier.height(10.dp))
                    // Tailscale needs no account service.
                    BigWay(SignInWay("tailscale", "Tailscale", { Icon(Icons.Outlined.Hub, null, tint = tint, modifier = Modifier.size(20.dp)) }) { tn.login(ctx) }, false, true)
                }
                ways.isEmpty() -> Box(Modifier.fillMaxWidth().height(164.dp), contentAlignment = Alignment.Center) {
                    CircularProgressIndicator(Modifier.size(22.dp), strokeWidth = 2.dp)
                }
                else -> {
                    for (w in ways.take(3)) {
                        BigWay(w, busy == w.key, busy == null && !acct.working)
                        Spacer(Modifier.height(10.dp))
                    }
                    if (ways.size > 3) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            for (w in ways.drop(3)) {
                                OutlinedButton(
                                    onClick = w.start, enabled = busy == null && !acct.working, shape = RoundedCornerShape(14.dp),
                                    modifier = Modifier.weight(1f).height(48.dp).semantics { contentDescription = "使用 ${w.name} 登录" },
                                ) {
                                    if (busy == w.key) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp) else w.icon()
                                }
                            }
                        }
                    }
                }
            }
            acct.error?.let {
                Spacer(Modifier.height(12.dp))
                Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.fillMaxWidth())
            }
            tn.status.error?.takeIf { tn.status.state == "error" }?.let {
                Spacer(Modifier.height(12.dp))
                Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.fillMaxWidth())
            }
            Spacer(Modifier.height(if (skip != null) 24.dp else 48.dp))
            if (skip != null) {
                TextButton(onClick = skip) { Text("先不登录，只用局域网", color = MaterialTheme.colorScheme.onSurfaceVariant) }
                Spacer(Modifier.height(16.dp))
            }
            Row(verticalAlignment = Alignment.CenterVertically) {
                TextButton(onClick = { uri.openUri("$ACCOUNT_SERVICE/terms") }) { Text("服务条款", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.outline) }
                Text("·", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.outline)
                TextButton(onClick = { uri.openUri("$ACCOUNT_SERVICE/privacy") }) { Text("隐私政策", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.outline) }
            }
            Spacer(Modifier.height(16.dp))
        }
    }
}

/// A large button: the icon and 使用 X 登录 as one block, so icons and names line up down the page.
@Composable
private fun BigWay(w: SignInWay, spinning: Boolean, enabled: Boolean) {
    OutlinedButton(onClick = w.start, enabled = enabled, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth().height(48.dp)) {
        if (spinning) {
            CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
        } else {
            Row(Modifier.width(196.dp), verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.width(22.dp), contentAlignment = Alignment.Center) { w.icon() }
                Spacer(Modifier.width(12.dp))
                Text("使用 ${w.name} 登录", fontWeight = FontWeight.SemiBold, color = MaterialTheme.colorScheme.onSurface)
            }
        }
    }
}
