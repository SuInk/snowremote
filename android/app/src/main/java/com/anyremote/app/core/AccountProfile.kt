package com.anyremote.app.core

import android.app.Application
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import mobilecore.Core
import java.io.ByteArrayOutputStream
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter

/// A sign-in to the account (account.SignIn).
@Serializable
data class SignInRecord(
    val at: String = "",
    @SerialName("device_id") val deviceId: String = "",
    @SerialName("device_name") val deviceName: String = "",
    val platform: String = "",
    val provider: String = "",
    val ip: String = "",
    val location: String = "",
    @SerialName("this_device") val thisDevice: Boolean = false,
) {
    val isPhone: Boolean get() = platform == "ios" || platform == "android" || platform.isEmpty() && deviceName.contains("phone", ignoreCase = true)

    /// "今天 09:05", "昨天 …", "3月4日 …", and with the year when it isn't this one.
    fun time(zone: ZoneId = ZoneId.systemDefault(), today: LocalDate = LocalDate.now(zone)): String {
        val t = runCatching { DateTimeFormatter.ISO_OFFSET_DATE_TIME.parse(at, Instant::from).atZone(zone) }.getOrNull() ?: return ""
        val clock = t.format(DateTimeFormatter.ofPattern("HH:mm"))
        val d = t.toLocalDate()
        return when {
            d == today -> "今天 $clock"
            d == today.minusDays(1) -> "昨天 $clock"
            d.year == today.year -> "${d.monthValue}月${d.dayOfMonth}日 $clock"
            else -> "${d.year}年${d.monthValue}月${d.dayOfMonth}日 $clock"
        }
    }
}

/// The account's nickname and picture, and 登录记录.
class AccountProfile(private val account: AccountModel, private val core: Core?, private val scope: CoroutineScope) {
    var signIns by mutableStateOf<List<SignInRecord>>(emptyList())
        private set
    var avatar by mutableStateOf<Bitmap?>(null)
        private set
    var avatarBusy by mutableStateOf(false)
        private set
    var nameBusy by mutableStateOf(false)
        private set
    private var avatarFor = ""

    /// The name to show: the nickname, else the username or address it signed in with.
    val name: String get() = account.status?.name?.trim()?.takeIf { it.isNotEmpty() } ?: account.username

    /// After each look at the account.
    internal suspend fun loadSignIns(active: Boolean) {
        val c = core ?: return
        if (!active) {
            signIns = emptyList()
            return
        }
        account.io { json.decodeFromString(ListSerializer(SignInRecord.serializer()), c.accountSignInsJSON()) }.onSuccess { signIns = it }
    }

    /// Fetches the picture when its address changed ("" while signed out).
    fun loadAvatar(url: String) {
        if (url == avatarFor) return
        avatarFor = url
        if (url.isEmpty()) {
            avatar = null
            return
        }
        val c = core ?: return
        scope.launch {
            val img = account.io { c.accountAvatar(url).let { BitmapFactory.decodeByteArray(it, 0, it.size) } }.getOrNull()
            if (avatarFor != url) return@launch
            if (img != null) avatar = img else avatarFor = "" // tried again next time
        }
    }

    /// Changes the nickname ("" clears it).
    fun setName(name: String, done: () -> Unit) {
        val c = core ?: return
        if (nameBusy) return
        nameBusy = true
        scope.launch {
            try {
                account.error = null
                val res = account.io { c.accountSetName(name.trim()) }
                res.onSuccess { took(it); done() }.onFailure { account.error = it.message ?: "操作失败" }
            } finally {
                nameBusy = false
            }
        }
    }

    fun removeAvatar() {
        val c = core ?: return
        if (avatarBusy) return
        avatarBusy = true
        scope.launch {
            try {
                account.error = null
                val res = account.io { c.accountRemoveAvatar() }
                res.onSuccess {
                    took(it)
                    avatarFor = ""
                    avatar = null
                }.onFailure { account.error = it.message ?: "操作失败" }
            } finally {
                avatarBusy = false
            }
        }
    }

    /// Uploads a picture (the core crops and shrinks it).
    fun setAvatar(app: Application, uri: Uri) {
        val c = core ?: return
        if (avatarBusy) return
        avatarBusy = true
        scope.launch {
            try {
                account.error = null
                // Photos can be HEIC, which the core can't read, and lie on their side: hand it an upright JPEG.
                val jpeg = withContext(Dispatchers.IO) { runCatching { upright(app, uri) }.getOrNull() }
                if (jpeg == null) {
                    account.error = "无法读取该图片，请更换其他图片重试"
                    return@launch
                }
                val res = account.io { c.accountSetAvatar(jpeg) }
                res.onSuccess { s ->
                    took(s)
                    val url = account.status?.avatarUrl.orEmpty()
                    val decoded = withContext(Dispatchers.IO) { BitmapFactory.decodeByteArray(jpeg, 0, jpeg.size) }
                    if (url.isNotEmpty() && decoded != null) {
                        avatarFor = url
                        avatar = decoded
                    }
                }.onFailure { account.error = it.message ?: "操作失败" }
            } finally {
                avatarBusy = false
            }
        }
    }

    private fun took(s: String) { account.status = json.decodeFromString(AccountStatus.serializer(), s) }

    private fun upright(app: Application, uri: Uri): ByteArray {
        val o = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        app.contentResolver.openInputStream(uri).use { BitmapFactory.decodeStream(it, null, o) }
        val scale = generateSequence(1) { it * 2 }.first { minOf(o.outWidth, o.outHeight) / (it * 2) < 512 }
        val img = app.contentResolver.openInputStream(uri).use {
            BitmapFactory.decodeStream(it, null, BitmapFactory.Options().apply { inSampleSize = scale })
        } ?: error("not a picture")
        val turn = app.contentResolver.openInputStream(uri)?.use {
            when (android.media.ExifInterface(it).getAttributeInt(android.media.ExifInterface.TAG_ORIENTATION, 1)) {
                android.media.ExifInterface.ORIENTATION_ROTATE_90 -> 90f
                android.media.ExifInterface.ORIENTATION_ROTATE_180 -> 180f
                android.media.ExifInterface.ORIENTATION_ROTATE_270 -> 270f
                else -> 0f
            }
        } ?: 0f
        val done = if (turn == 0f) img else Bitmap.createBitmap(img, 0, 0, img.width, img.height, android.graphics.Matrix().apply { postRotate(turn) }, true)
        return ByteArrayOutputStream().also { done.compress(Bitmap.CompressFormat.JPEG, 90, it) }.toByteArray()
    }
}
