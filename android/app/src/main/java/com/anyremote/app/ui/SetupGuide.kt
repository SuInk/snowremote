package com.anyremote.app.ui

import android.content.Intent
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowLeft
import androidx.compose.material.icons.outlined.CallToAction
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.Share
import androidx.compose.material.icons.outlined.SwapVert
import androidx.compose.material.icons.outlined.Swipe
import androidx.compose.material.icons.outlined.TouchApp
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.Say
import com.anyremote.app.core.say

/// What the guide says: the same as the iPhone app's SetupGuide.swift.
internal object SetupSteps {
    /// How the phone will find the computer.
    enum class Way { WIFI, ACCOUNT, TAILSCALE }

    const val SITE = "anyremote.0oq.net"

    fun way(signedIn: Boolean, tailscale: Boolean) =
        if (signedIn) Way.ACCOUNT else if (tailscale) Way.TAILSCALE else Way.WIFI

    fun second(way: Way, english: Boolean) = when (way) {
        Way.WIFI -> if (english) "Put both on the same Wi-Fi" else "电脑和手机连同一个 Wi-Fi"
        Way.ACCOUNT -> if (english) "Sign in there with the same account, or use the same Wi-Fi" else "在电脑上登录同一个账号，或连同一个 Wi-Fi"
        Way.TAILSCALE -> if (english) "Sign in there with the same Tailscale account, or use the same Wi-Fi" else "在电脑上登录同一个 Tailscale 账号，或连同一个 Wi-Fi"
    }
}

/// Instead of an empty list, while the phone knows no computer: what to do at the computer, in order. It
/// gives way to the computer as soon as one is found. signIn: the two are on different networks; an account
/// finds the computer too.
@Composable
internal fun SetupGuide(way: SetupSteps.Way, signIn: () -> Unit) {
    val context = LocalContext.current
    Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.fillMaxWidth().padding(top = 20.dp)) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.widthIn(max = 440.dp)) {
            Icon(Icons.Outlined.Devices, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(60.dp))
            Text(
                say("连接你的电脑", "Connect your computer"), style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold,
                color = MaterialTheme.colorScheme.onSurface, modifier = Modifier.padding(top = 10.dp).semantics { heading() },
            )
            Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainer, contentColor = MaterialTheme.colorScheme.onSurface, modifier = Modifier.fillMaxWidth().padding(top = 22.dp)) {
                Column(verticalArrangement = Arrangement.spacedBy(20.dp), modifier = Modifier.padding(18.dp)) {
                    Step("1") {
                        Text(say("在电脑上打开这个网址，装好 AnyRemote", "On the computer, open this site and install AnyRemote"))
                        Spacer(Modifier.height(8.dp))
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier.clip(RoundedCornerShape(10.dp)).background(MaterialTheme.colorScheme.primary.copy(alpha = 0.12f))
                                .clickable(role = Role.Button, onClickLabel = say("把网址发到电脑", "Send the address to the computer")) {
                                    val send = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, "https://" + SetupSteps.SITE)
                                    context.startActivity(Intent.createChooser(send, null))
                                }.heightIn(min = 44.dp).padding(horizontal = 14.dp),
                        ) {
                            Text(SetupSteps.SITE, fontWeight = FontWeight.SemiBold, color = MaterialTheme.colorScheme.primary)
                            Spacer(Modifier.width(8.dp))
                            Icon(Icons.Outlined.Share, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(18.dp))
                        }
                    }
                    Step("2") { Text(SetupSteps.second(way, Say.english)) }
                    Step(null) { Text(say("电脑会自动出现在这里", "The computer shows up here by itself")) }
                }
            }
            if (way == SetupSteps.Way.WIFI) TextButton(onClick = signIn, modifier = Modifier.padding(top = 8.dp)) {
                Text(say("不在同一个 Wi-Fi？登录账号", "Not on the same Wi-Fi? Sign in"))
            }
        }
    }
}

/// n null: the last one, which the phone does: it is looking.
@Composable
private fun Step(n: String?, content: @Composable () -> Unit) = Row {
    if (n != null) Box(Modifier.size(24.dp).background(MaterialTheme.colorScheme.primary, CircleShape), contentAlignment = Alignment.Center) {
        Text(n, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.Bold, color = MaterialTheme.colorScheme.onPrimary)
    } else Box(Modifier.size(24.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp) }
    Spacer(Modifier.width(12.dp))
    Column(Modifier.weight(1f)) { content() }
}

/// The first time a computer's desktop shows: what the fingers do, once (GESTURE_HINT_KEY).
/// arrow: the picture has all of the screen, and the toolbar is behind the arrow at its edge.
@Composable
internal fun GestureHintCard(arrow: Boolean, done: () -> Unit) = Box(
    Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.55f))
        .clickable(remember { MutableInteractionSource() }, indication = null, onClick = done),
    contentAlignment = Alignment.Center,
) {
    Column(
        verticalArrangement = Arrangement.spacedBy(18.dp),
        modifier = Modifier.padding(24.dp).widthIn(max = 330.dp).background(Color(0xFF212123), RoundedCornerShape(20.dp))
            .verticalScroll(rememberScrollState()).padding(22.dp),
    ) {
        Gesture(Icons.Outlined.Swipe, say("单指滑动，移动鼠标", "Slide one finger to move the mouse"))
        Gesture(Icons.Outlined.TouchApp, say("点一下，就是点击", "Tap to click"))
        Gesture(Icons.Outlined.SwapVert, say("双指滚动，捏合放大", "Two fingers scroll, pinch to zoom"))
        if (arrow) Gesture(Icons.AutoMirrored.Filled.KeyboardArrowLeft, say("点右边的箭头，打字和返回", "Tap the arrow at the edge to type or go back"))
        else Gesture(Icons.Outlined.CallToAction, say("打字和返回在底栏", "Type or go back from the bar below"))
        Button(onClick = done, modifier = Modifier.fillMaxWidth().padding(top = 4.dp).height(48.dp)) { Text(say("知道了", "Got it")) }
    }
}

@Composable
private fun Gesture(icon: ImageVector, text: String) = Row(verticalAlignment = Alignment.CenterVertically) {
    Icon(icon, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(24.dp))
    Spacer(Modifier.width(14.dp))
    Text(text, color = Color.White)
}
