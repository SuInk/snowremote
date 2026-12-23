package com.anyremote.app.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.outlined.Campaign
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AnnouncementsModel

/// The newest announcement, atop the computers, until closed.
@Composable
fun AnnouncementCard(model: AnnouncementsModel) {
    val a = model.shown ?: return
    val uri = LocalUriHandler.current
    Surface(
        shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.primary.copy(alpha = 0.1f),
        modifier = Modifier.fillMaxWidth().padding(bottom = 12.dp),
    ) {
        Row(Modifier.padding(start = 14.dp)) {
            Icon(Icons.Outlined.Campaign, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.padding(top = 13.dp).size(20.dp))
            Spacer(Modifier.width(10.dp))
            Column(Modifier.weight(1f).padding(top = 12.dp, bottom = if (a.link.startsWith("https://")) 0.dp else 12.dp)) {
                Text(a.title, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold)
                if (a.body.isNotEmpty()) {
                    Text(a.body, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(top = 2.dp))
                }
                if (a.link.startsWith("https://")) {
                    TextButton(onClick = { runCatching { uri.openUri(a.link) } }, contentPadding = androidx.compose.foundation.layout.PaddingValues(0.dp)) { Text("查看详情") }
                }
            }
            IconButton(onClick = { model.close(a) }) { Icon(Icons.Filled.Close, "关闭公告", Modifier.size(18.dp)) }
        }
    }
}
