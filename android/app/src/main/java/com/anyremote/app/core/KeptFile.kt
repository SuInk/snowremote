package com.anyremote.app.core

import android.content.ContentValues
import android.content.Context
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import android.webkit.MimeTypeMap
import androidx.core.content.FileProvider
import java.io.File

/// A file the computer sent, where it stays on this phone.
data class KeptFile(val uri: Uri, val where: String)

fun mimeOf(name: String): String =
    MimeTypeMap.getSingleton().getMimeTypeFromExtension(name.substringAfterLast('.', "").lowercase()) ?: "application/octet-stream"

/// Puts a file that arrived in the phone's 下载/SnowRemote; before Android 10, which wants a permission
/// for that, in the app's own folder. A name taken there gets a number.
fun keepFile(context: Context, file: File): KeptFile {
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
        val dir = context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS) ?: error("手机存储不可用")
        val to = freeFile(dir, file.name)
        file.copyTo(to)
        return KeptFile(FileProvider.getUriForFile(context, context.packageName + ".files", to), "已收到")
    }
    val cr = context.contentResolver
    val values = ContentValues().apply {
        put(MediaStore.Downloads.DISPLAY_NAME, file.name)
        put(MediaStore.Downloads.MIME_TYPE, mimeOf(file.name))
        put(MediaStore.Downloads.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS + "/SnowRemote")
        put(MediaStore.Downloads.IS_PENDING, 1)
    }
    val uri = cr.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values) ?: error("无法保存到系统「下载」文件夹")
    try {
        (cr.openOutputStream(uri) ?: error("无法保存到系统「下载」文件夹")).use { out -> file.inputStream().use { it.copyTo(out) } }
        cr.update(uri, ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }, null, null)
    } catch (e: Exception) {
        cr.delete(uri, null, null)
        throw e
    }
    return KeptFile(uri, "已保存至「下载/SnowRemote」")
}

/// name in dir, or "name (2)" and so on when that is taken.
fun freeFile(dir: File, name: String): File {
    val dot = name.lastIndexOf('.').takeIf { it > 0 } ?: name.length
    return generateSequence(1) { it + 1 }
        .map { File(dir, if (it == 1) name else "${name.substring(0, dot)} ($it)${name.substring(dot)}") }
        .first { !it.exists() }
}
