package com.anyremote.app.ui

import android.content.Intent
import android.webkit.MimeTypeMap
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.UnfoldMore
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.FileDownload
import androidx.compose.material.icons.outlined.FileUpload
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.MoreHoriz
import androidx.compose.material.icons.outlined.Movie
import androidx.compose.material.icons.outlined.MusicNote
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.core.content.FileProvider
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.FileSort
import com.anyremote.app.core.RemoteFile
import com.anyremote.app.core.RemoteFolder
import com.anyremote.app.core.crumbs
import com.anyremote.app.core.lists
import com.anyremote.app.core.shown
import com.anyremote.app.core.humanSize
import com.anyremote.app.core.remoteFiles
import com.anyremote.app.core.tools
import java.text.DateFormat
import java.util.Date

/// 电脑文件: browse the connected computer's folders, take files to this phone (then save or share
/// them), and send files into the folder shown.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun RemoteFilesScreen(model: AppModel) {
    val rf = model.remoteFiles
    val context = LocalContext.current
    val close = { model.tools.filesSheet = false }
    var showHidden by remember { mutableStateOf(false) }
    var menu by remember { mutableStateOf(false) }
    val bar = rememberPageBar()
    LaunchedEffect(rf.folder?.path) { bar.endSearch() }
    val pick = rememberLauncherForActivityResult(ActivityResultContracts.GetMultipleContents()) { rf.upload(it) }
    val saveAs = rememberLauncherForActivityResult(ActivityResultContracts.CreateDocument("application/octet-stream")) { uri -> uri?.let { rf.save(it) } }
    LaunchedEffect(Unit) { rf.opened() }
    Dialog(onDismissRequest = close, properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        PageStatusBar()
        val folder = rf.folder
        // Back goes up a folder, and out from the home folder.
        BackHandler(enabled = folder != null && folder.parent.isNotEmpty() && folder.path != folder.home) { rf.load(folder!!.parent) }
        Scaffold(
            topBar = {
                if (bar.searching) SearchTopBar(bar, "搜索当前文件夹") else ComputerPageBar("电脑文件", model.connection.host.hostname, close) {
                    IconButton(onClick = { bar.searching = true }) { Icon(Icons.Outlined.Search, "搜索当前文件夹") }
                    IconButton(onClick = { pick.launch("*/*") }, enabled = folder != null && rf.transfer == null) { Icon(Icons.Outlined.FileUpload, "上传至当前文件夹") }
                    Box {
                        IconButton(onClick = { menu = true }) { Icon(Icons.Outlined.MoreHoriz, "更多") }
                        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                            DropdownMenuItem(text = { Text(if (showHidden) "不显示隐藏文件" else "显示隐藏文件") }, onClick = { menu = false; showHidden = !showHidden })
                            DropdownMenuItem(text = { Text("刷新") }, onClick = { menu = false; rf.load(folder?.path ?: "~") })
                        }
                    }
                }
            },
            bottomBar = {
                rf.transfer?.let { t ->
                    Surface(color = MaterialTheme.colorScheme.surfaceContainerHigh) {
                        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().navigationBarsPadding().padding(16.dp)) {
                            Column(Modifier.weight(1f)) {
                                Text((if (t.down) "正在下载 " else "正在上传 ") + t.name, maxLines = 1, overflow = TextOverflow.MiddleEllipsis, style = MaterialTheme.typography.bodyMedium)
                                LinearProgressIndicator(progress = { t.fraction }, modifier = Modifier.fillMaxWidth().padding(top = 8.dp))
                            }
                            if (t.down) TextButton(onClick = { rf.cancel() }) { Text("取消") }
                        }
                    }
                }
            },
        ) { inner ->
            Column(Modifier.padding(inner).fillMaxSize()) {
                if (!bar.searching) Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    val at = folder?.crumbs?.takeIf { it.first().first == "主目录" }?.drop(1)?.map { it.first }
                    listOf("主目录" to "", "桌面" to "Desktop", "下载" to "Downloads", "文稿" to "Documents").forEach { (label, dir) ->
                        PlaceChip(label, at == listOfNotNull(dir.ifEmpty { null }), Modifier.weight(1f)) { rf.load(if (dir.isEmpty()) "~" else "~/$dir") }
                    }
                }
                rf.error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) }
                if (folder == null) {
                    if (rf.loading) Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
                    return@Column
                }
                PathBar(folder, model.lists.fileSort, { model.lists.fileSort = it }) { rf.load(it) }
                val shown = folder.shown(model.lists.fileSort, showHidden, bar.q)
                LazyColumn(contentPadding = PaddingValues(bottom = 24.dp), modifier = Modifier.fillMaxSize()) {
                    if (shown.isEmpty()) item(key = "empty") { Text(if (bar.q.isEmpty()) "空文件夹" else "当前文件夹内未找到「${bar.q}」", color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 32.dp, vertical = 16.dp)) }
                    itemsIndexed(shown, key = { _, it -> "f:" + it.name }) { i, f ->
                        CardPart(i == 0, i == shown.size - 1) {
                            FileRow(f, enabled = f.dir || rf.transfer == null) { if (f.dir) rf.load(folder.child(f.name)) else rf.download(f) }
                        }
                    }
                }
            }
        }
        rf.downloaded?.let { f ->
            AlertDialog(
                onDismissRequest = { rf.dismissDownloaded() },
                title = { Text("已下载") },
                text = { Text("${f.name}（${humanSize(f.length())}）") },
                confirmButton = { TextButton(onClick = { saveAs.launch(f.name) }) { Text("保存到本机") } },
                dismissButton = {
                    TextButton(onClick = {
                        val uri = FileProvider.getUriForFile(context, context.packageName + ".files", f)
                        val type = MimeTypeMap.getSingleton().getMimeTypeFromExtension(f.extension.lowercase()) ?: "application/octet-stream"
                        val send = Intent(Intent.ACTION_SEND).setType(type).putExtra(Intent.EXTRA_STREAM, uri).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                        send.clipData = android.content.ClipData.newRawUri(null, uri)
                        context.startActivity(Intent.createChooser(send, f.name))
                        rf.dismissDownloaded()
                    }) { Text("分享…") }
                },
            )
        }
    }
}

/// Where this folder is, each one above it a tap away, and the order at the right.
@Composable
private fun PathBar(folder: RemoteFolder, sort: FileSort, onSort: (FileSort) -> Unit, open: (String) -> Unit) {
    var menu by remember { mutableStateOf(false) }
    val scroll = rememberScrollState()
    LaunchedEffect(folder.path, scroll.maxValue) { scroll.scrollTo(scroll.maxValue) }
    val style = MaterialTheme.typography.labelLarge
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(start = 24.dp, end = 12.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.weight(1f).horizontalScroll(scroll)) {
            val crumbs = folder.crumbs
            crumbs.forEachIndexed { i, (name, path) ->
                if (i > 0) Text("›", style = style, color = MaterialTheme.colorScheme.onSurfaceVariant)
                val here = i == crumbs.size - 1
                Text(
                    name, style = style, color = if (here) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.primary, maxLines = 1,
                    modifier = Modifier.clickable(enabled = !here) { open(path) }.padding(horizontal = 8.dp, vertical = 12.dp),
                )
            }
        }
        Box {
            TextButton(onClick = { menu = true }) {
                Text(sort.label)
                Icon(Icons.Outlined.UnfoldMore, null, Modifier.size(16.dp))
            }
            DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                FileSort.entries.forEach { s ->
                    DropdownMenuItem(text = { Text(s.label) }, trailingIcon = { if (s == sort) Icon(Icons.Outlined.Check, null) }, onClick = { menu = false; onSort(s) })
                }
            }
        }
    }
}

@Composable
private fun FileRow(f: RemoteFile, enabled: Boolean, onClick: () -> Unit) {
    val quiet = MaterialTheme.colorScheme.onSurfaceVariant
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().clickable(enabled = enabled, onClick = onClick).padding(horizontal = 16.dp, vertical = 10.dp)) {
        val type = remember(f.name) { MimeTypeMap.getSingleton().getMimeTypeFromExtension(f.name.substringAfterLast('.', "").lowercase()).orEmpty() }
        val icon = when {
            f.dir -> Icons.Outlined.Folder
            type.startsWith("image/") -> Icons.Outlined.Image
            type.startsWith("video/") -> Icons.Outlined.Movie
            type.startsWith("audio/") -> Icons.Outlined.MusicNote
            else -> Icons.Outlined.Description
        }
        Icon(icon, null, tint = if (f.dir) MaterialTheme.colorScheme.primary else quiet)
        Spacer(Modifier.width(14.dp))
        Column(Modifier.weight(1f)) {
            Text(f.name, maxLines = 1, overflow = TextOverflow.MiddleEllipsis, color = if (f.hidden) quiet else MaterialTheme.colorScheme.onSurface)
            val date = remember(f.modTime) { DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT).format(Date(f.modTime * 1000)) }
            Text(if (f.dir) date else humanSize(f.size) + " · " + date, style = MaterialTheme.typography.bodySmall, color = quiet)
        }
        if (f.dir) Icon(Icons.AutoMirrored.Outlined.KeyboardArrowRight, null, tint = quiet)
        else Icon(Icons.Outlined.FileDownload, "下载", tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(20.dp))
    }
}
