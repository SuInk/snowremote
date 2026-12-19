package com.anyremote.app.core

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import mobilecore.Core
import mobilecore.Mobilecore

/// How the last unlock went (mobilecore UnlockEvent).
@Serializable
data class UnlockStatus(
    /// working, done or failed
    val phase: String = "",
    @SerialName("auto") val automatic: Boolean = false,
    val message: String = "",
    @SerialName("wrong_password") val wrongPassword: Boolean = false,
)

/// What this phone keeps for unlocking the connected computer (mobilecore UnlockSettings).
@Serializable
data class UnlockSettings(
    @SerialName("can_unlock") val canUnlock: Boolean = false,
    val saved: Boolean = false,
    val auto: Boolean = false,
    @SerialName("login_user") val loginUser: String = "",
)

/// Unlocking the computer's screen: the last news, what is saved, and the password sheet.
class UnlockModel(private val core: Core?, private val app: AppModel) {
    var status by mutableStateOf<UnlockStatus?>(null)
        private set
    var settings by mutableStateOf(UnlockSettings())
        private set
    var sheet by mutableStateOf(false)
    private var wasLocked = false

    init {
        app.onEvent(Mobilecore.EventUnlock) { payload ->
            val u = runCatching { json.decodeFromString(UnlockStatus.serializer(), payload) }.getOrNull() ?: return@onEvent
            status = u
            if (u.wrongPassword) sheet = true
            load()
        }
        app.onEvent(Mobilecore.EventState) { load() }
    }

    /// Called as snapshots arrive: a new lock forgets how the last one went.
    fun noteLocked(locked: Boolean) {
        if (locked && !wasLocked && status?.phase != "working") status = null
        wasLocked = locked
    }

    fun load() {
        val s = runCatching { json.decodeFromString(UnlockSettings.serializer(), core?.unlockSettingsJSON() ?: return) }.getOrNull() ?: return
        if (s != settings) settings = s
    }

    /// Unlocks with the saved password, or asks for it when none is saved.
    fun unlockNow() {
        if (core?.unlockWithSaved() != true) sheet = true
    }

    /// Sends the password; returns why not, or null.
    fun unlock(password: String, save: Boolean, auto: Boolean): String? {
        val core = core ?: return "未连接"
        try {
            core.unlock(password, save, auto)
        } catch (e: Exception) {
            return e.message ?: "解锁失败"
        }
        load()
        return null
    }

    fun setAuto(on: Boolean) { core?.setAutoUnlock(on); load() }
    fun forget() { core?.forgetUnlock(); load() }
}
