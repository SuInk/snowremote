package com.anyremote.app.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.outlined.Campaign
import androidx.compose.material.icons.outlined.ChatBubbleOutline
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.foundation.lazy.items
import com.anyremote.app.core.AppModel
import java.text.DateFormat
import java.util.Date
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalUriHandler
import com.anyremote.app.core.say
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.Announcement
import com.anyremote.app.core.AnnouncementsModel

/// The newest announcement, atop the computers, until closed: two lines, and a tap opens it in full.
@Composable
fun AnnouncementCard(model: AnnouncementsModel) {
    val a = model.shown ?: return
    var reading by remember(a.id) { mutableStateOf(false) }
    val accent = MaterialTheme.colorScheme.primary
    Surface(
        shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainerHighest.copy(alpha = 0.5f),
        modifier = Modifier.fillMaxWidth().padding(bottom = 12.dp),
    ) {
        Row(Modifier.clickable(onClickLabel = "打开公告全文") { reading = true }.heightIn(min = 64.dp).padding(start = 14.dp), verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.size(34.dp).background(accent.copy(alpha = 0.15f), RoundedCornerShape(10.dp)), contentAlignment = Alignment.Center) {
                Icon(if (a.isReply) Icons.Outlined.ChatBubbleOutline else Icons.Outlined.Campaign, null, tint = accent, modifier = Modifier.size(20.dp))
            }
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f).padding(vertical = 10.dp)) {
                Text(a.title, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (!a.isReply && a.body.isNotEmpty()) {
                    Text(
                        a.body.lines().filter { it.isNotBlank() }.joinToString(" "), style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            IconButton(onClick = { model.close(a) }) {
                Icon(Icons.Filled.Close, "关闭公告", Modifier.size(18.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
    if (reading) AnnouncementSheet(a, dismiss = { reading = false }, close = { reading = false; model.close(a) })
}

/// An announcement in full. 知道了 closes it for good; swiped away, its card stays.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun AnnouncementSheet(a: Announcement, dismiss: () -> Unit, close: () -> Unit) {
    val uri = LocalUriHandler.current
    ModalBottomSheet(onDismissRequest = dismiss, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 24.dp).navigationBarsPadding().padding(bottom = 12.dp)) {
            Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()).padding(bottom = 20.dp)) {
                Text(a.title, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
                val blocks = a.blocks
                if (blocks != null) {
                    SelectionContainer(Modifier.padding(top = 10.dp)) { AnnouncementBlocks(blocks) }
                } else if (a.body.isNotEmpty()) {
                    SelectionContainer(Modifier.padding(top = 10.dp)) { Text(a.body, style = MaterialTheme.typography.bodyLarge) }
                }
            }
            Button(onClick = close, modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp)) { Text("知道了") }
            if (a.link.startsWith("https://")) {
                TextButton(onClick = { runCatching { uri.openUri(a.link) } }, modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp)) { Text("查看详情") }
            }
        }
    }
}

@Composable
internal fun MessageCenter(model: AppModel, close: () -> Unit) {
    val messages = model.announcements
    var selected by remember(model.messageIdentity) { mutableStateOf<Announcement?>(null) }
    LaunchedEffect(Unit) { model.refreshMessages() }
    SubPage(say("消息中心", "Messages"), close, action = {
        TextButton(onClick = messages::markAllRead, enabled = messages.unread > 0) { Text("全部已读") }
    }) {
        item {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Text(if (messages.failed) "刷新失败" else if (messages.list.isEmpty()) "暂无消息" else "${messages.unread} 条未读",
                    color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
                TextButton(onClick = model::refreshMessages) { Text("刷新") }
            }
        }
        items(messages.list, key = { it.id }) { a ->
            val unread = a.id !in messages.read
            val colors = MaterialTheme.colorScheme
            Surface(
                shape = RoundedCornerShape(14.dp), color = if (unread) colors.primaryContainer else colors.surfaceContainer,
                modifier = Modifier.fillMaxWidth().padding(bottom = 10.dp),
            ) {
                Row(Modifier.clickable { selected = a; messages.close(a) }.padding(16.dp)) {
                    Icon(if (a.isReply) Icons.Outlined.ChatBubbleOutline else Icons.Outlined.Campaign, null, tint = colors.primary)
                    Spacer(Modifier.width(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text(a.title, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold)
                        if (a.body.isNotEmpty()) Text(a.body.lineSequence().filter { it.isNotBlank() }.joinToString(" "), style = MaterialTheme.typography.bodyMedium,
                            modifier = Modifier.padding(vertical = 4.dp), maxLines = 2, overflow = TextOverflow.Ellipsis)
                        Text(DateFormat.getDateTimeInstance(DateFormat.SHORT, DateFormat.SHORT).format(Date(a.createdAt * 1000)),
                            style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant)
                    }
                    if (unread) Text("未读", style = MaterialTheme.typography.labelSmall, color = colors.primary)
                }
            }
        }
    }
    selected?.let { AnnouncementSheet(it, dismiss = { selected = null }, close = { selected = null }) }
}
