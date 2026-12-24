package com.anyremote.app.ui

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Logout
import androidx.compose.material.icons.outlined.DarkMode
import androidx.compose.material.icons.outlined.DesktopAccessDisabled
import androidx.compose.material.icons.outlined.Lock
import androidx.compose.material.icons.outlined.PowerSettingsNew
import androidx.compose.material.icons.outlined.RestartAlt
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.HostInfo
import com.anyremote.app.core.PowerAction
import com.anyremote.app.core.chat
import com.anyremote.app.core.files
import com.anyremote.app.core.tools

/// Shown once at the root: the pages and questions those open.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ComputerToolsHost(model: AppModel) {
    val tools = model.tools
    val pickFiles = rememberLauncherForActivityResult(ActivityResultContracts.GetMultipleContents()) { if (it.isNotEmpty()) model.files.send(it, null) }
    LaunchedEffect(tools.sending) {
        if (tools.sending) {
            tools.sending = false
            pickFiles.launch("*/*")
        }
    }
    if (tools.chatSheet) ChatScreen(model)
    if (tools.filesSheet) RemoteFilesScreen(model)
    val name = model.connection.host.hostname
    if (tools.powerSheet) {
        ModalBottomSheet(onDismissRequest = { tools.powerSheet = false }) {
            Column(Modifier.fillMaxWidth().navigationBarsPadding().padding(bottom = 12.dp)) {
                Text("电源 · $name", style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(horizontal = 24.dp, vertical = 8.dp))
                PowerAction.of(model.connection.host).forEach { a ->
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier.fillMaxWidth().clickable {
                            tools.powerSheet = false
                            if (a.confirm != null) tools.confirming = a else tools.power(a)
                        }.padding(horizontal = 24.dp, vertical = 14.dp),
                    ) {
                        val color = if (a.confirm != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface
                        Icon(a.icon, null, tint = color)
                        Spacer(Modifier.width(16.dp))
                        Text(a.title, color = color)
                    }
                }
            }
        }
    }
    tools.confirming?.let { a ->
        AlertDialog(
            onDismissRequest = { tools.confirming = null },
            title = { Text("让「$name」${a.title}？") },
            text = { Text(a.confirm.orEmpty()) },
            confirmButton = { TextButton(onClick = { tools.confirming = null; tools.power(a) }) { Text(a.title, color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { tools.confirming = null }) { Text("取消") } },
        )
    }
}

private val PowerAction.icon
    get() = when (this) {
        PowerAction.LOCK -> Icons.Outlined.Lock
        PowerAction.DISPLAY_SLEEP -> Icons.Outlined.DesktopAccessDisabled
        PowerAction.SLEEP -> Icons.Outlined.DarkMode
        PowerAction.RESTART -> Icons.Outlined.RestartAlt
        PowerAction.SHUTDOWN -> Icons.Outlined.PowerSettingsNew
        PowerAction.LOGOUT -> Icons.AutoMirrored.Outlined.Logout
    }
