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
    /// The password was wrong: the sheet comes once the banner's shake has been seen.
    var askAgain by mutableStateOf(false)
    /// Goes up each time unlocking fails: what shakes watches it.
    var failures by mutableStateOf(0)
        private set
    /// The computer has just been unlocked: its open lock still shows (LockMotion).
    var opening by mutableStateOf(false)

    init {
        app.onEvent(Mobilecore.EventUnlock) { payload ->
            val u = runCatching { json.decodeFromString(UnlockStatus.serializer(), payload) }.getOrNull() ?: return@onEvent
            status = u
            if (u.phase == "failed") failures++
            // Over a remote screen the lock page has the password box itself (LockPage).
            if (u.wrongPassword && !(app.streaming != null && app.snapshot?.host?.screenLocked == true)) askAgain = true
            load()
        }
        app.onEvent(Mobilecore.EventState) { load() }
    }

    /// Called as a snapshot arrives, before it is shown: a new lock forgets how the last one went, and
    /// one gone from the same computer shows open for a moment.
    fun noteLocked(was: HostInfo?, now: HostInfo) {
        if (now.screenLocked) {
            opening = false
            if (status?.phase == "done" || was?.screenLocked != true && status?.phase != "working") status = null
        } else if (was?.screenLocked == true && !was.sessionDisconnected && was.hostId == now.hostId) {
            opening = true
        }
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
        val core = core ?: return say("未连接", "Not connected")
        try {
            core.unlock(password, save, auto)
        } catch (e: Exception) {
            return e.message ?: say("解锁失败", "Unlock failed")
        }
        load()
        return null
    }

    fun setAuto(on: Boolean) { core?.setAutoUnlock(on); load() }
    fun forget() { core?.forgetUnlock(); load() }

    /// Every computer's unlock password, for 编辑 and 密码和密钥: the computers connected to before, and any other with
    /// a password saved. Saving one needs that computer connected (it seals the password itself).
    data class Entry(val hostId: String, val name: String, val saved: Boolean, val auto: Boolean)

    @Serializable
    private data class Saved(@SerialName("host_id") val hostId: String = "", val hostname: String = "", val auto: Boolean = false)

    fun entries(): List<Entry> {
        val list = runCatching {
            json.decodeFromString(kotlinx.serialization.builtins.ListSerializer(Saved.serializer()), core?.unlockPasswordsJSON() ?: "[]")
        }.getOrDefault(emptyList())
        val out = app.saved.map { c ->
            val s = list.firstOrNull { it.hostId == c.hostId }
            Entry(c.hostId, c.name, s != null, s?.auto ?: false)
        }.toMutableList()
        for (s in list) if (out.none { it.hostId == s.hostId }) out.add(Entry(s.hostId, s.hostname.ifEmpty { say("电脑", "Computer") }, true, s.auto))
        return out
    }

    /// The computers with an unlock password saved here.
    val savedIds: Set<String> get() = entries().filter { it.saved }.map { it.hostId }.toSet()

    fun setAuto(hostId: String, on: Boolean) { core?.setAutoUnlockFor(hostId, on); load() }
    fun forget(hostId: String) { core?.forgetUnlockFor(hostId); load() }
}
