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
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.outlined.ArrowUpward
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.FileDownload
import androidx.compose.material.icons.outlined.FileUpload
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.MoreVert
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
import androidx.compose.material3.OutlinedButton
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
import com.anyremote.app.core.RemoteFile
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
    val pick = rememberLauncherForActivityResult(ActivityResultContracts.GetMultipleContents()) { rf.upload(it) }
    val saveAs = rememberLauncherForActivityResult(ActivityResultContracts.CreateDocument("application/octet-stream")) { uri -> uri?.let { rf.save(it) } }
    LaunchedEffect(Unit) { rf.opened() }
    Dialog(onDismissRequest = close, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        val folder = rf.folder
        // Back goes up a folder, and out from the home folder.
        BackHandler(enabled = folder != null && folder.parent.isNotEmpty() && folder.path != folder.home) { rf.load(folder!!.parent) }
        Scaffold(
            topBar = {
                TopAppBar(title = { Text("电脑文件") }, actions = {
                    IconButton(onClick = { pick.launch("*/*") }, enabled = folder != null && rf.transfer == null) { Icon(Icons.Outlined.FileUpload, "上传到这个文件夹") }
                    Box {
                        IconButton(onClick = { menu = true }) { Icon(Icons.Outlined.MoreVert, "更多") }
                        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                            DropdownMenuItem(text = { Text(if (showHidden) "不显示隐藏文件" else "显示隐藏文件") }, onClick = { menu = false; showHidden = !showHidden })
                            DropdownMenuItem(text = { Text("刷新") }, onClick = { menu = false; rf.load(folder?.path ?: "~") })
                        }
                    }
                    TextButton(onClick = close) { Text("完成") }
                })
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
                Row(Modifier.horizontalScroll(rememberScrollState()).padding(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    listOf("主目录" to "~", "桌面" to "~/Desktop", "下载" to "~/Downloads", "文稿" to "~/Documents").forEach { (label, path) ->
                        OutlinedButton(onClick = { rf.load(path) }) { Text(label) }
                    }
                }
                rf.error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) }
                if (folder == null) {
                    if (rf.loading) Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
                    return@Column
                }
                Text(
                    folder.display(), maxLines = 2, overflow = TextOverflow.Ellipsis,
                    style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                )
                val shown = folder.entries.filter { showHidden || !it.hidden }
                LazyColumn(contentPadding = PaddingValues(bottom = 24.dp), modifier = Modifier.fillMaxSize()) {
                    if (folder.parent.isNotEmpty()) item(key = "..") {
                        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().clickable { rf.load(folder.parent) }.padding(horizontal = 16.dp, vertical = 14.dp)) {
                            Icon(Icons.Outlined.ArrowUpward, null, tint = MaterialTheme.colorScheme.primary)
                            Spacer(Modifier.width(14.dp))
                            Text("上一级", color = MaterialTheme.colorScheme.primary)
                        }
                    }
                    if (shown.isEmpty()) item(key = "empty") { Text("空文件夹", color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(16.dp)) }
                    items(shown, key = { "f:" + it.name }) { f ->
                        FileRow(f, enabled = f.dir || rf.transfer == null) { if (f.dir) rf.load(folder.child(f.name)) else rf.download(f) }
                    }
                }
            }
        }
        rf.downloaded?.let { f ->
            AlertDialog(
                onDismissRequest = { rf.dismissDownloaded() },
                title = { Text("已下载") },
                text = { Text("${f.name}（${humanSize(f.length())}）") },
                confirmButton = { TextButton(onClick = { saveAs.launch(f.name) }) { Text("存到手机") } },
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
