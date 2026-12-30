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
            Text("鼠标键盘暂时没反应", color = Color.White, fontWeight = FontWeight.SemiBold, style = MaterialTheme.typography.bodyMedium)
            Text(blockedReason(window), color = Color.White.copy(alpha = 0.85f), style = MaterialTheme.typography.bodySmall)
        }
        IconButton(onClick = onClose, modifier = Modifier.size(32.dp)) {
            Icon(Icons.Filled.Close, "关闭提示", Modifier.size(16.dp), tint = Color.White.copy(alpha = 0.8f))
        }
    }
}

internal fun blockedReason(window: String): String {
    val name = if (window.length > 24) window.take(23) + "…" else window
    return "最前面的「$name」有管理员权限，Windows 不让 SnowRemote 操作它。请在那台电脑上打开 SnowRemote 设置里的「控制管理员窗口和锁屏」，或者把这个窗口最小化、关掉。"
}
