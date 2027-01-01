package com.anyremote.app.core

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

/// Sends 反馈 to the account service (internal/account/feedback.go): null, or why it wasn't taken.
suspend fun sendFeedback(fields: Map<String, String>, service: String = ACCOUNT_SERVICE): String? = withContext(Dispatchers.IO) {
    runCatching {
        val c = URL("$service/v1/feedback").openConnection() as HttpURLConnection
        try {
            c.connectTimeout = 20_000
            c.readTimeout = 20_000
            c.requestMethod = "POST"
            c.doOutput = true
            c.setRequestProperty("Content-Type", "application/json")
            c.outputStream.use { it.write(JsonObject(fields.mapValues { (_, v) -> JsonPrimitive(v) }).toString().toByteArray()) }
            if (c.responseCode == 200) null
            else refusal(c.errorStream?.bufferedReader()?.readText().orEmpty())
        } finally {
            c.disconnect()
        }
    }.getOrElse { NO_NETWORK }
}

private fun refusal(body: String): String =
    runCatching { Json.parseToJsonElement(body).jsonObject["error"]?.jsonPrimitive?.contentOrNull }.getOrNull() ?: "提交失败，请稍后再试"
