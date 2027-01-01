package com.anyremote.app.stream

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.say

/// Why nothing happens on the computer, and what to do about it: the window in front runs as
/// administrator there, and Windows lets no mouse or keys through.
@Composable
internal fun InputBlockedNotice(window: String, modifier: Modifier, onClose: () -> Unit) {
    val shape = RoundedCornerShape(14.dp)
    Row(
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        modifier = modifier
            .padding(12.dp)
            .widthIn(max = 480.dp)
            .background(Color.Black.copy(alpha = 0.85f), shape)
            .border(1.dp, Color.White.copy(alpha = 0.16f), shape)
            .padding(start = 14.dp, top = 12.dp, bottom = 12.dp, end = 4.dp),
    ) {
        Icon(Icons.Filled.Warning, null, Modifier.size(20.dp), tint = Color(0xFFFFB340))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(say("鼠标键盘暂时没反应", "Remote input blocked"), color = Color.White, fontWeight = FontWeight.SemiBold, style = MaterialTheme.typography.bodyMedium)
            Text(blockedReason(window), color = Color.White.copy(alpha = 0.85f), style = MaterialTheme.typography.bodySmall)
        }
        IconButton(onClick = onClose, modifier = Modifier.size(32.dp)) {
            Icon(Icons.Filled.Close, say("关闭提示", "Dismiss"), Modifier.size(16.dp), tint = Color.White.copy(alpha = 0.8f))
        }
    }
}

internal fun blockedReason(window: String): String {
    val name = if (window.length > 24) window.take(23) + "…" else window
    val reason = if (window == "?") say("Windows 未能执行这次操作，可能需要管理员权限。", "Windows could not deliver this input. Administrator access may be required. ")
    else say("「$name」以管理员身份运行，Windows 可能会阻止远程操作。", "“$name” runs as administrator. Windows may block remote input. ")
    return reason + say("请在被控电脑上打开 SnowRemote，按提示开启或重新授权「控制管理员窗口和锁屏」，然后重试。",
        "Open SnowRemote on the remote PC. Enable or reauthorize “Control administrator windows and the lock screen”, then try again.")
}
