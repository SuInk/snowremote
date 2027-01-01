package com.anyremote.app.core

import android.app.Application
import android.net.Uri
import java.util.Base64
import java.io.FilterOutputStream
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.OutputStream
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import java.net.HttpURLConnection
import java.net.URL

/// Whether the contact left with 反馈 will do: signed out, an answer has nowhere to go but an email address.
fun feedbackContactOk(contact: String, signedIn: Boolean): Boolean =
    signedIn || Regex("""[^\s@]+@[^\s@]+\.[^\s@]+""").matches(contact.trim())

/// What is sent: the person's words, then how the connection went.
fun feedbackText(message: String, report: String): String =
    if (report.isEmpty()) message else "$message\n\n—— 诊断日志 ——\n$report"

/// A 反馈 that couldn't be sent, kept until it can: no network is when connecting fails, too.
@Serializable
data class FeedbackDraft(val kind: Int, val message: String, val contact: String, val report: String) {
    fun encoded(): String = Json.encodeToString(serializer(), this)

    companion object {
        const val KEY = "feedbackDraft"
        fun decode(s: String?): FeedbackDraft? = s?.let { runCatching { Json.decodeFromString(serializer(), it) }.getOrNull() }
    }
}

const val NO_NETWORK = "网络错误，请检查连接"

data class FeedbackAttachment(val name: String, val data: ByteArray)

internal class FeedbackLimit : IOException()

internal suspend fun readFeedbackFiles(app: Application, files: List<FeedbackAttachment>, uris: List<Uri>) =
    withContext(Dispatchers.IO) {
        if (files.size + uris.size > 5) throw FeedbackLimit()
        var remaining = 10 * 1024 * 1024 - files.sumOf { it.data.size }
        val buffer = ByteArray(32 * 1024)
        files + uris.map { uri ->
            val bytes = ByteArrayOutputStream()
            val stream = app.contentResolver.openInputStream(uri) ?: throw IOException()
            stream.use {
                while (true) {
                    val n = it.read(buffer)
                    if (n < 0) break
                    remaining -= n
                    if (remaining < 0) throw FeedbackLimit()
                    bytes.write(buffer, 0, n)
                }
            }
            if (bytes.size() == 0) throw IOException()
            FeedbackAttachment(displayName(app, uri), bytes.toByteArray())
        }
    }

// Stream base64 directly so the JSON string and its encoded bytes never coexist in memory.
internal fun OutputStream.writeFeedback(fields: Map<String, String>, files: List<FeedbackAttachment>) {
    val json = JsonObject(fields.mapValues { JsonPrimitive(it.value) }).toString()
    if (files.isEmpty()) {
        write(json.toByteArray())
        return
    }
    write(json.dropLast(1).toByteArray())
    if (fields.isNotEmpty()) write(','.code)
    write("\"attachments\":[".toByteArray())
    files.forEachIndexed { index, file ->
        if (index > 0) write(','.code)
        write("{\"name\":${JsonPrimitive(file.name)},\"data\":\"".toByteArray())
        val target = object : FilterOutputStream(this) {
            override fun write(b: ByteArray, off: Int, len: Int) = out.write(b, off, len)
            override fun close() = Unit // Finish the base64 padding without closing the request.
        }
        Base64.getEncoder().wrap(target).use { it.write(file.data) }
        write("\"}".toByteArray())
    }
    write("]}".toByteArray())
}

/// Sends 反馈 to the account service (internal/account/feedback.go): null, or why it wasn't taken.
suspend fun sendFeedback(fields: Map<String, String>, service: String = ACCOUNT_SERVICE, files: List<FeedbackAttachment> = emptyList()): String? = withContext(Dispatchers.IO) {
    runCatching {
        val path = if (files.isEmpty()) "/v1/feedback" else "/v1/feedback/attachments"
        val c = URL("$service$path").openConnection() as HttpURLConnection
        try {
            c.connectTimeout = 20_000
            c.readTimeout = 20_000
            c.requestMethod = "POST"
            c.doOutput = true
            c.setRequestProperty("Content-Type", "application/json")
            if (files.isNotEmpty()) c.setChunkedStreamingMode(32 * 1024)
            c.outputStream.buffered().use { it.writeFeedback(fields, files) }
            if (c.responseCode == 200) null
            else refusal(c.errorStream?.bufferedReader()?.readText().orEmpty())
        } finally {
            c.disconnect()
        }
    }.getOrElse { NO_NETWORK }
}

private fun refusal(body: String): String =
    runCatching { Json.parseToJsonElement(body).jsonObject["error"]?.jsonPrimitive?.contentOrNull }.getOrNull() ?: "提交失败，请稍后再试"
