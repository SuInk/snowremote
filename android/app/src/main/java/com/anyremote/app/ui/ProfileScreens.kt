package com.anyremote.app.ui

import android.app.Application
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Laptop
import androidx.compose.material.icons.outlined.PhoneAndroid
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anyremote.app.core.AccountModel

private const val MAX_PROFILE_NAME_CHARS = 32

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

/// 个人资料: clean display header (pure avatar + display name); editing lives in ProfileEditPage via the top-right 编辑 button.
@Composable
fun ProfileGroup(acct: AccountModel) {
    Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.fillMaxWidth().padding(top = 12.dp, bottom = 20.dp)) {
        AccountAvatar(acct, 84.dp)
        if (acct.profile.name.isNotEmpty()) {
            Spacer(Modifier.height(10.dp))
            Text(
                acct.profile.name,
                style = MaterialTheme.typography.titleLarge,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

/// Unified subpage for editing the account's avatar and nickname.
@Composable
fun ProfileEditPage(acct: AccountModel, onClose: () -> Unit) {
    val app = LocalContext.current.applicationContext as Application
    val st = acct.status
    val hasAvatar = !st?.avatarUrl.isNullOrEmpty()
    val avatarBusy = acct.profile.avatarBusy
    val nameBusy = acct.profile.nameBusy
    val initial = remember(st?.name, st?.nameSet) { if (st?.nameSet == true) st.name.trim() else "" }
    var name by remember { mutableStateOf(initial) }
    val trimmed = name.trim()
    val count = trimmed.codePointCount(0, trimmed.length)
    val overLimit = count > MAX_PROFILE_NAME_CHARS
    val pick = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri -> uri?.let { acct.profile.setAvatar(app, it) } }
    val launchPicker = { pick.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) }
    val submit = {
        if (!nameBusy && !avatarBusy && !overLimit) {
            if (trimmed == initial) {
                acct.error = null
                onClose()
            } else {
                acct.profile.setName(trimmed) { onClose() }
            }
        }
    }

    SubPage(
        "编辑资料",
        onClose = { if (!nameBusy && !avatarBusy) { acct.error = null; onClose() } },
        back = "取消",
        action = {
            TextButton(enabled = !nameBusy && !avatarBusy && !overLimit, onClick = submit) {
                Text(if (nameBusy) "保存中…" else "完成", fontWeight = FontWeight.SemiBold)
            }
        },
    ) {
        item {
            Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.fillMaxWidth().padding(top = 12.dp, bottom = 12.dp)) {
                Box(
                    modifier = Modifier
                        .size(88.dp)
                        .clip(CircleShape)
                        .clickable(enabled = !avatarBusy, onClickLabel = "更换头像", onClick = launchPicker),
                    contentAlignment = Alignment.Center,
                ) {
                    AccountAvatar(acct, 88.dp)
                    if (avatarBusy) {
                        Box(
                            Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.38f)),
                            contentAlignment = Alignment.Center,
                        ) {
                            CircularProgressIndicator(Modifier.size(24.dp), strokeWidth = 2.dp, color = Color.White)
                        }
                    }
                }
                Row(modifier = Modifier.padding(top = 4.dp)) {
                    TextButton(enabled = !avatarBusy, onClick = launchPicker) { Text("更换头像") }
                    if (hasAvatar) {
                        TextButton(enabled = !avatarBusy, onClick = { acct.profile.removeAvatar() }) {
                            Text("移除头像", color = MaterialTheme.colorScheme.error)
                        }
                    }
                }
            }
        }
        item {
            Group("昵称") {
                Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp)) {
                    OutlinedTextField(
                        value = name,
                        onValueChange = { name = it; if (acct.error != null) acct.error = null },
                        singleLine = true,
                        enabled = !nameBusy,
                        isError = overLimit || acct.error != null,
                        placeholder = { Text(acct.profile.name.ifEmpty { "最多 32 个字" }) },
                        trailingIcon = if (name.isNotEmpty() && !nameBusy) {
                            {
                                IconButton(onClick = { name = "" }) {
                                    Icon(Icons.Outlined.Close, contentDescription = "清除昵称", modifier = Modifier.size(18.dp))
                                }
                            }
                        } else null,
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
                        keyboardActions = KeyboardActions(onDone = { submit() }),
                        modifier = Modifier.fillMaxWidth(),
                    )
                    Row(
                        horizontalArrangement = Arrangement.SpaceBetween,
                        modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
                    ) {
                        val msg = when {
                            overLimit -> "昵称最多 32 个字"
                            acct.error != null -> acct.error!!
                            else -> "仅在你已登录的设备上显示"
                        }
                        Text(
                            msg,
                            style = MaterialTheme.typography.bodySmall,
                            color = if (overLimit || acct.error != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.weight(1f),
                        )
                        if (count > 20 || overLimit) {
                            Spacer(Modifier.width(8.dp))
                            Text(
                                "$count/$MAX_PROFILE_NAME_CHARS",
                                style = MaterialTheme.typography.bodySmall,
                                color = if (overLimit) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
            }
        }
    }
}

/// 登录记录: the account's latest sign-ins, with the device, time, way, address and place.
@Composable
fun SignInHistoryGroup(acct: AccountModel) {
    val list = acct.profile.signIns
    if (list.isEmpty()) return
    var all by remember { mutableStateOf(false) }
    val quiet = MaterialTheme.colorScheme.onSurfaceVariant
    Group("") {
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
    Text("如发现异常登录记录，请立即移除对应设备并修改密码。", style = MaterialTheme.typography.bodySmall, color = quiet, modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 20.dp))
}
