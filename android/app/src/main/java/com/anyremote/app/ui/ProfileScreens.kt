package com.anyremote.app.ui

import android.app.Application
import android.content.Context
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Laptop
import androidx.compose.material.icons.outlined.PhoneAndroid
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anyremote.app.core.AccountModel
import com.anyremote.app.core.AppModel
import com.anyremote.app.stream.QualityMenu
import com.anyremote.app.stream.BigBar
import com.anyremote.app.stream.BigButtonsRow
import com.anyremote.app.stream.StreamQuality
import com.anyremote.app.stream.sound

/// The account's picture in a circle, else the first letter of its name.
@Composable
fun AccountAvatar(acct: AccountModel, size: Dp) {
    val url = if (acct.signedIn) acct.status?.avatarUrl.orEmpty() else ""
    LaunchedEffect(url, acct.status) { acct.profile.loadAvatar(url) }
    val img = acct.profile.avatar
    Box(Modifier.size(size).clip(CircleShape).background(MaterialTheme.colorScheme.primary), contentAlignment = Alignment.Center) {
        if (img != null) Image(remember(img) { img.asImageBitmap() }, "头像", contentScale = ContentScale.Crop, modifier = Modifier.fillMaxSize())
        else Text(
            acct.profile.name.take(1).uppercase(), color = MaterialTheme.colorScheme.onPrimary,
            fontSize = (size.value * 0.42f).sp, fontWeight = FontWeight.SemiBold,
        )
    }
}

/// 个人资料: the picture (pick one, or remove it) and the nickname.
@Composable
fun ProfileGroup(acct: AccountModel) {
    val app = LocalContext.current.applicationContext as Application
    val st = acct.status
    var editing by remember { mutableStateOf(false) }
    val pick = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri -> uri?.let { acct.profile.setAvatar(app, it) } }
    Group("个人资料") {
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(16.dp, 10.dp)) {
            AccountAvatar(acct, 56.dp)
            Spacer(Modifier.width(8.dp))
            TextButton(enabled = st?.active == true && !acct.working, onClick = { pick.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) }) { Text("更换头像") }
            if (!st?.avatarUrl.isNullOrEmpty()) TextButton(enabled = !acct.working, onClick = { acct.profile.removeAvatar() }) { Text("移除头像", color = MaterialTheme.colorScheme.error) }
            Spacer(Modifier.weight(1f))
            if (acct.busy) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
        }
        Divider()
        Row2("昵称", st?.name?.takeIf { st.nameSet && it.isNotEmpty() } ?: "未设置") { if (st?.active == true) editing = true }
    }
    if (editing) {
        var name by remember { mutableStateOf(if (st?.nameSet == true) st.name else "") }
        AlertDialog(
            onDismissRequest = { acct.error = null; editing = false },
            title = { Text("昵称") },
            text = {
                Column {
                    OutlinedTextField(name, { name = it }, singleLine = true, modifier = Modifier.fillMaxWidth())
                    Text(
                        acct.error ?: "昵称和头像只在你自己的设备上显示，最多 32 个字。", style = MaterialTheme.typography.bodySmall,
                        color = if (acct.error != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(top = 8.dp),
                    )
                }
            },
            confirmButton = { TextButton(enabled = !acct.working, onClick = { acct.profile.setName(name) { editing = false } }) { Text("保存") } },
            dismissButton = { TextButton(onClick = { acct.error = null; editing = false }) { Text("取消") } },
        )
    }
}

/// 登录记录: the account's latest sign-ins, with the device, time, way, address and place.
@Composable
fun SignInHistoryGroup(acct: AccountModel) {
    val list = acct.profile.signIns
    if (list.isEmpty()) return
    var all by remember { mutableStateOf(false) }
    val quiet = MaterialTheme.colorScheme.onSurfaceVariant
    Group("登录记录") {
        (if (all) list else list.take(6)).forEachIndexed { i, s ->
            if (i > 0) Divider()
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp)) {
                Icon(if (s.isPhone) Icons.Outlined.PhoneAndroid else Icons.Outlined.Laptop, null, tint = if (s.thisDevice) MaterialTheme.colorScheme.primary else quiet, modifier = Modifier.size(22.dp))
                Spacer(Modifier.width(12.dp))
                Column(Modifier.weight(1f)) {
                    Text(s.deviceName.ifEmpty { "未命名设备" }, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    val way = s.provider.takeIf { it.isNotEmpty() }?.let { wayName(it) }.orEmpty()
                    Text(listOf(s.time(), way, s.ip, s.location).filter { it.isNotEmpty() }.joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = quiet, maxLines = 2)
                }
                if (s.thisDevice) Text("本机", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.primary)
            }
        }
        if (list.size > 6) {
            Divider()
            Row2(if (all) "收起" else "显示全部 ${list.size} 条", "", color = MaterialTheme.colorScheme.primary) { all = !all }
        }
    }
    Text("不认识的登录：移除那台设备，再修改密码。", style = MaterialTheme.typography.bodySmall, color = quiet, modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 20.dp))
}

/// 设置 › 看电脑画面时: 画质 and the computer's sound, for every computer without its own.
@Composable
fun RemoteControlGroup(model: AppModel) {
    val prefs = LocalContext.current.getSharedPreferences("anyremote", Context.MODE_PRIVATE)
    var quality by remember { mutableStateOf(StreamQuality.of(prefs.getString(StreamQuality.KEY, null))) }
    var menu by remember { mutableStateOf(false) }
    Group("看电脑画面时") {
        Box {
            Row2("画质", quality.title) { menu = true }
            QualityMenu(menu, quality, { menu = false }) { quality = it; prefs.edit().putString(StreamQuality.KEY, it.id).apply() }
        }
        Divider()
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp)) {
            Text("播放电脑的声音", modifier = Modifier.weight(1f))
            Switch(checked = model.sound.on, onCheckedChange = { model.sound.turn(it) })
        }
        Divider()
        var big by remember { mutableStateOf(prefs.getBoolean(BigBar.KEY, BigBar.STANDARD)) }
        BigButtonsRow(big) { big = it; prefs.edit().putBoolean(BigBar.KEY, it).apply() }
    }
}
