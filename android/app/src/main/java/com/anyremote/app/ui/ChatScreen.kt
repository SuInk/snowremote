package com.anyremote.app.ui

import androidx.compose.ui.platform.LocalContext
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.clickable
import com.anyremote.app.core.NotificationKind
import android.content.Intent
import android.content.ClipData
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.ArrowUpward
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Checklist
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.RadioButtonUnchecked
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CenterAlignedTopAppBar
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.ui.graphics.Color
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.Popup
import androidx.compose.ui.window.DialogProperties
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.ChatItem
import com.anyremote.app.core.chat
import com.anyremote.app.core.humanSize
import com.anyremote.app.core.mimeOf
import com.anyremote.app.core.shortHomePath
import com.anyremote.app.core.tools
import com.anyremote.app.stream.ClipCapsule
import kotlinx.coroutines.delay
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

/// 聊天: the conversation with the connected computer, and the box to send from.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ChatScreen(model: AppModel) {
    val chat = model.chat
    val close = { model.tools.chatSheet = false }
    val items = chat.log.of(chat.currentHost())
    val connected = model.connection.connected
    val list = rememberLazyListState()
    var clearing by remember { mutableStateOf(false) }
    var selecting by remember { mutableStateOf(false) }
    var selected by remember { mutableStateOf(emptySet<Long>()) }
    var deletingSelected by remember { mutableStateOf(false) }
    val selectable = items.filter { it.state != ChatItem.State.SENDING }
    val context = androidx.compose.ui.platform.LocalContext.current
    val notifications = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { }
    LaunchedEffect(Unit) {
        if (android.os.Build.VERSION.SDK_INT >= 33) {
            val prefs = context.getSharedPreferences("anyremote", android.content.Context.MODE_PRIVATE)
            if ((NotificationKind.MESSAGE.enabled(context) || NotificationKind.FILE.enabled(context)) &&
                !prefs.getBoolean("chatPermissionAsked", false) &&
                context.checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS) != android.content.pm.PackageManager.PERMISSION_GRANTED) {
                prefs.edit().putBoolean("chatPermissionAsked", true).apply()
                notifications.launch(android.Manifest.permission.POST_NOTIFICATIONS)
            }
        }
    }
    LaunchedEffect(connected, model.active, chat.currentHost()) {
        if (connected && model.active) chat.opened()
    }
    LaunchedEffect(items.lastOrNull()?.id) { if (items.isNotEmpty() && !selecting) list.animateScrollToItem(items.size - 1) }
    Dialog(onDismissRequest = close, properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        PageStatusBar()
        if (clearing) AlertDialog(
            onDismissRequest = { clearing = false },
            title = { Text("清空会话记录？") },
            text = { Text("已保存到电脑的文件不会受影响。") },
            confirmButton = {
                TextButton(onClick = { clearing = false; chat.clear(); selecting = false; selected = emptySet() }) {
                    Text("清空", color = MaterialTheme.colorScheme.error)
                }
            },
            dismissButton = { TextButton(onClick = { clearing = false }) { Text("取消") } },
        )
        if (deletingSelected) AlertDialog(
            onDismissRequest = { deletingSelected = false },
            title = { Text("删除选中的 ${selected.size} 条消息？") },
            text = { Text("已保存到电脑的文件不会受影响。") },
            confirmButton = {
                TextButton(onClick = {
                    deletingSelected = false
                    items.filter { it.id in selected && it.state != ChatItem.State.SENDING }.forEach { chat.delete(it) }
                    selecting = false
                    selected = emptySet()
                }) { Text("删除", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { deletingSelected = false }) { Text("取消") } },
        )
        Scaffold(topBar = {
            if (selecting) CenterAlignedTopAppBar(
                title = { Text(if (selected.isEmpty()) "管理消息" else "已选 ${selected.size} 条") },
                navigationIcon = {
                    val every = selectable.isNotEmpty() && selectable.all { it.id in selected }
                    TextButton(
                        enabled = selectable.isNotEmpty(),
                        onClick = { selected = if (every) emptySet() else selectable.map { it.id }.toSet() },
                    ) { Text(if (every) "全不选" else "全选") }
                },
                actions = {
                    TextButton(onClick = { selecting = false; selected = emptySet() }) { Text("完成", fontWeight = FontWeight.SemiBold) }
                },
            ) else ComputerPageBar("会话", model.connection.host.hostname + if (connected) " · 已连接" else " · 未连接", close) {
                if (items.isNotEmpty()) {
                    IconButton(onClick = { selecting = true; selected = emptySet() }) { Icon(Icons.Filled.Checklist, "多选") }
                    TextButton(onClick = { clearing = true }) { Text("清空") }
                }
            }
        }) { inner ->
            Column(Modifier.padding(inner).consumeWindowInsets(inner).imePadding().fillMaxSize()) {
                if (items.isEmpty()) {
                    Column(
                        Modifier.weight(1f).fillMaxWidth().padding(horizontal = 40.dp),
                        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center,
                    ) {
                        Text("与远端电脑互传文本、图片与文件", fontWeight = FontWeight.SemiBold, textAlign = TextAlign.Center)
                        Text(
                            "接收的文件保存在远端电脑的「下载/SnowRemote」",
                            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                            textAlign = TextAlign.Center, modifier = Modifier.padding(top = 8.dp),
                        )
                    }
                } else {
                    LazyColumn(
                        state = list, modifier = Modifier.weight(1f).fillMaxWidth(),
                        contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(14.dp),
                    ) {
                        items(items, key = { it.id }) { it ->
                            val i = items.indexOf(it)
                            if (i == 0 || it.at - items[i - 1].at > 10 * 60_000) Text(
                                remember(it.at) { SimpleDateFormat("HH:mm", Locale.getDefault()).format(Date(it.at)) },
                                style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                                textAlign = TextAlign.Center, modifier = Modifier.fillMaxWidth().padding(bottom = 10.dp),
                            )
                            ChatRow(
                                model = model,
                                it = it,
                                selecting = selecting,
                                isSelected = it.id in selected,
                                onToggle = {
                                    if (it.state != ChatItem.State.SENDING) {
                                        selected = if (it.id in selected) selected - it.id else selected + it.id
                                    }
                                },
                            )
                        }
                    }
                }
                if (selecting) {
                    HorizontalDivider()
                    Row(
                        Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp),
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        FilledTonalButton(
                            enabled = items.isNotEmpty(),
                            onClick = { clearing = true },
                            modifier = Modifier.weight(1f),
                        ) { Text("清空全部", color = if (items.isNotEmpty()) MaterialTheme.colorScheme.error else Color.Unspecified) }
                        FilledTonalButton(
                            enabled = selected.isNotEmpty(),
                            onClick = { deletingSelected = true },
                            modifier = Modifier.weight(1f),
                        ) {
                            Text(
                                if (selected.isEmpty()) "删除" else "删除 (${selected.size})",
                                color = if (selected.isNotEmpty()) MaterialTheme.colorScheme.error else Color.Unspecified,
                            )
                        }
                    }
                } else {
                    Composer(model, connected)
                }
            }
        }
    }
}

@Composable
private fun ChatRow(
    model: AppModel,
    it: ChatItem,
    selecting: Boolean = false,
    isSelected: Boolean = false,
    onToggle: () -> Unit = {},
) {
    val quiet = MaterialTheme.colorScheme.onSurfaceVariant
    val small = MaterialTheme.typography.labelSmall
    val shape = RoundedCornerShape(16.dp)
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.fillMaxWidth().then(if (selecting) Modifier.clickable { onToggle() } else Modifier),
    ) {
        if (selecting) {
            Icon(
                imageVector = if (isSelected) Icons.Filled.CheckCircle else Icons.Outlined.RadioButtonUnchecked,
                contentDescription = if (isSelected) "已选" else "未选",
                tint = when {
                    it.state == ChatItem.State.SENDING -> MaterialTheme.colorScheme.outlineVariant
                    isSelected -> MaterialTheme.colorScheme.primary
                    else -> MaterialTheme.colorScheme.onSurfaceVariant
                },
                modifier = Modifier.padding(end = 10.dp).size(22.dp),
            )
        }
        Column(Modifier.weight(1f), horizontalAlignment = if (it.mine) Alignment.End else Alignment.Start) {
        when (it.kind) {
            ChatItem.Kind.CLIP -> {
                Box(Modifier.widthIn(max = 300.dp).background(MaterialTheme.colorScheme.surfaceContainerHighest, shape).padding(horizontal = 14.dp, vertical = 10.dp)) {
                    SelectionContainer { Text(it.text) }
                }
                var copied by remember { mutableStateOf(false) }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    TextButton(onClick = { model.chat.copy(it); copied = true }) { Text(if (copied) "已拷贝" else "拷贝") }
                    DeleteButton(model, it)
                }
            }
            ChatItem.Kind.TEXT -> {
                Box(Modifier.widthIn(max = 300.dp).background(MaterialTheme.colorScheme.primary, shape).padding(horizontal = 14.dp, vertical = 10.dp)) {
                    SelectionContainer { Text(it.text, color = MaterialTheme.colorScheme.onPrimary) }
                }
                Status(model, it, "")
            }
            ChatItem.Kind.FILE, ChatItem.Kind.GOT -> {
                val picture = it.picture
                if (picture != null) {
                    val ratio = (picture.width.coerceAtLeast(1).toFloat() / picture.height.coerceAtLeast(1).toFloat()).coerceIn(0.45f, 2.2f)
                    val maxW = 240f
                    val maxH = 300f
                    val (wDp, hDp) = if (ratio >= 1f) {
                        maxW to minOf(maxH, maxW / ratio)
                    } else {
                        val h = minOf(maxH, maxW / ratio)
                        minOf(maxW, h * ratio) to h
                    }
                    Image(
                        remember(picture) { picture.asImageBitmap() }, it.name, contentScale = ContentScale.Crop,
                        modifier = Modifier.size(wDp.dp, hDp.dp).clip(RoundedCornerShape(14.dp)),
                    )
                } else Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.width(280.dp).background(MaterialTheme.colorScheme.surfaceContainerHighest, shape).padding(12.dp),
                ) {
                    Icon(Icons.Outlined.Description, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(32.dp))
                    Spacer(Modifier.width(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text(it.name, maxLines = 1, overflow = TextOverflow.MiddleEllipsis)
                        if (it.size > 0) Text(humanSize(it.size), style = small, color = quiet)
                    }
                    if (it.state == ChatItem.State.SENDING) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                }
                if (it.kind == ChatItem.Kind.GOT) GotStatus(model, it)
                else Status(model, it, if (it.savedAs.isNotEmpty()) "已保存至电脑：" + shortHomePath(it.savedAs) else "已保存至电脑的「下载/SnowRemote」")
            }
        }
        }
    }
}

@Composable
private fun GotStatus(model: AppModel, it: ChatItem) {
    val context = LocalContext.current
    Text(
        when (it.state) {
            ChatItem.State.SENDING -> if (it.size > 0 && it.sent > 0) "正在接收… ${it.sent * 100 / it.size}%" else "正在接收…"
            ChatItem.State.DONE -> it.savedAs
            ChatItem.State.FAILED -> "接收失败：" + it.error
        },
        style = MaterialTheme.typography.labelSmall,
        color = if (it.state == ChatItem.State.FAILED) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.widthIn(max = 280.dp).padding(top = 4.dp),
    )
    if (it.state != ChatItem.State.SENDING) Row {
        it.local?.let { uri ->
            fun start(intent: Intent) {
                intent.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                runCatching { context.startActivity(intent) }.onFailure { model.alert = "未找到可打开此类型文件的应用" }
            }
            TextButton(onClick = { start(Intent(Intent.ACTION_VIEW).setDataAndType(uri, mimeOf(it.name))) }) { Text("打开") }
            TextButton(onClick = {
                val send = Intent(Intent.ACTION_SEND).setType(mimeOf(it.name)).putExtra(Intent.EXTRA_STREAM, uri).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                send.clipData = ClipData.newRawUri(null, uri)
                start(Intent.createChooser(send, it.name))
            }) { Text("分享…") }
        }
        DeleteButton(model, it)
    }
}

/// The computer sent a file: a line at the top of whatever is shown, which opens 会话.
@Composable
fun GotNotice(model: AppModel) {
    val text = model.chat.gotNotice ?: return
    Popup(alignment = Alignment.TopCenter) {
        ClipCapsule("$text · 查看", Modifier.statusBarsPadding().padding(top = 8.dp, start = 16.dp, end = 16.dp).clickable {
            model.chat.gotNotice = null
            model.tools.chatSheet = true
        })
    }
}

@Composable
private fun DeleteButton(model: AppModel, it: ChatItem) =
    TextButton(onClick = { model.chat.delete(it) }) { Text("删除", color = MaterialTheme.colorScheme.onSurfaceVariant) }

@Composable
private fun Status(model: AppModel, it: ChatItem, done: String) {
    val label = when (it.state) {
        ChatItem.State.SENDING -> if (it.size > 0 && it.sent > 0) "正在发送… ${it.sent * 100 / it.size}%" else "正在发送…"
        ChatItem.State.DONE -> done
        ChatItem.State.FAILED -> "发送失败：" + it.error
    }
    if (label.isEmpty() && it.state == ChatItem.State.DONE) return
    Row(verticalAlignment = Alignment.CenterVertically) {
        if (label.isNotEmpty()) Text(
            label,
            style = MaterialTheme.typography.labelSmall,
            color = if (it.state == ChatItem.State.FAILED) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
            maxLines = 2, overflow = TextOverflow.Ellipsis,
            modifier = Modifier.widthIn(max = 240.dp),
        )
        if (it.state != ChatItem.State.SENDING) DeleteButton(model, it)
    }
}

/// The box at the bottom: attach, type, send.
@Composable
private fun Composer(model: AppModel, connected: Boolean) {
    val chat = model.chat
    var draft by rememberSaveable { mutableStateOf("") }
    var attach by remember { mutableStateOf(false) }
    val photos = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(10)) { chat.sendFiles(it) }
    val files = rememberLauncherForActivityResult(ActivityResultContracts.GetMultipleContents()) { chat.sendFiles(it) }
    val quiet = IconButtonDefaults.filledIconButtonColors(containerColor = MaterialTheme.colorScheme.surfaceContainerHighest, contentColor = MaterialTheme.colorScheme.onSurface)
    val round = Modifier.size(40.dp)
    Row(
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp),
        modifier = Modifier.fillMaxWidth().padding(start = 12.dp, end = 12.dp, top = 6.dp, bottom = 10.dp),
    ) {
        Box {
            FilledIconButton(onClick = { attach = true }, enabled = connected, colors = quiet, modifier = round) { Icon(Icons.Filled.Add, "发送文件或图片") }
            DropdownMenu(expanded = attach, onDismissRequest = { attach = false }) {
                DropdownMenuItem(text = { Text("照片或视频") }, onClick = { attach = false; photos.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageAndVideo)) })
                DropdownMenuItem(text = { Text("文件") }, onClick = { attach = false; files.launch("*/*") })
                DropdownMenuItem(text = { Text("发送剪贴板") }, onClick = {
                    attach = false
                    if (!chat.sendClipboard()) model.alert = "剪贴板中没有可发送的内容"
                })
            }
        }
        OutlinedTextField(
            draft, { draft = it }, placeholder = { Text("输入消息", maxLines = 1) },
            maxLines = 4, shape = RoundedCornerShape(24.dp), modifier = Modifier.weight(1f),
        )
        FilledIconButton(onClick = { chat.sendText(draft); draft = "" }, enabled = connected && draft.isNotBlank(), modifier = round) { Icon(Icons.Filled.ArrowUpward, "发送") }
    }
}
