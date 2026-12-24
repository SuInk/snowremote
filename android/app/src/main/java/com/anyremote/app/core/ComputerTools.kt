package com.anyremote.app.core

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.builtins.ListSerializer
import java.util.WeakHashMap

/// 电源: what the phone can ask the computer to do with its power. confirm is asked first: the
/// connection ends, and the computer may not come back by itself.
enum class PowerAction(val id: String, val title: String, val confirm: String? = null) {
    LOCK("lock", "锁屏"),
    DISPLAY_SLEEP("display_sleep", "关闭屏幕"),
    SLEEP("sleep", "睡眠", "睡眠后要等电脑被唤醒才能再连上。"),
    RESTART("restart", "重新启动", "未存的文稿可能会让电脑停下来问。重启后要 AnyRemote 开机时打开，才能再连上。"),
    SHUTDOWN("shutdown", "关机", "关机后就连不上了，要有人在电脑旁开机。"),
    LOGOUT("logout", "注销", "未存的文稿可能会让电脑停下来问。");

    companion object {
        /// The ones a computer says it can do, in this order.
        fun of(host: HostInfo): List<PowerAction> = entries.filter { it.id in host.power }
    }
}

/// What the computers' menus open and do: 聊天, 电脑文件, 电源 and 唤醒.
class ComputerTools private constructor(private val model: AppModel) {
    var chatSheet by mutableStateOf(false)
    var filesSheet by mutableStateOf(false)
    /// 传文件: the phone's files are to be picked.
    var sending by mutableStateOf(false)
    /// The 电源 choices are up, or one of them is being asked about.
    var powerSheet by mutableStateOf(false)
    var confirming by mutableStateOf<PowerAction?>(null)

    /// Computers being woken: their rows say so for a while.
    var waking by mutableStateOf<Set<String>>(emptySet())
        private set

    fun power(action: PowerAction) {
        val core = model.core ?: return
        model.viewModelScope.launch {
            val r = withContext(Dispatchers.IO) { runCatching { core.power(action.id) } }
            r.onFailure { model.alert = "${action.title}失败：${it.message ?: ""}" }
        }
    }

    fun canWake(c: Computer): Boolean = !c.found && !c.saved?.wake.isNullOrEmpty()

    /// Wakes a computer that sleeps or is off: this phone sends the packets on its own network, and a
    /// computer that is on sends them on its network; then it is tried a few times as it comes up.
    fun wake(c: Computer) {
        val core = model.core ?: return
        val targets = c.saved?.wake.orEmpty()
        if (targets.isEmpty() || c.id in waking) return
        val relays = all().filter { it.id != c.id && it.found }
            .map { model.endpoints(it) }.filter { it.isNotEmpty() }.joinToString(";")
        waking = waking + c.id
        val before = model.connection.takeIf { it.connected }?.host?.hostId
        model.viewModelScope.launch {
            val js = json.encodeToString(ListSerializer(WakeTarget.serializer()), targets)
            val r = withContext(Dispatchers.IO) { runCatching { core.wake(c.id, js, relays) } }
            r.onFailure {
                waking = waking - c.id
                model.alert = "唤醒失败：${it.message ?: ""}"
                return@launch
            }
            // A Mac takes some seconds to wake, a PC that was off longer: try it as it comes up.
            for (wait in listOf(12, 20, 30, 40)) {
                delay(wait * 1000L)
                val conn = model.connection
                if (conn.connected && conn.host.hostId != before) break // it, or another computer picked meanwhile
                if (conn.connecting) continue
                all().firstOrNull { it.id == c.id }?.let { model.connect(model.endpoints(it), keepWanted = model.wantedHost == c.id) }
            }
            waking = waking - c.id
        }
    }

    private fun all(): List<Computer> = model.computers.let { it.first + it.second }

    companion object {
        private val all = WeakHashMap<AppModel, ComputerTools>()
        fun of(model: AppModel): ComputerTools = all.getOrPut(model) { ComputerTools(model) }
    }
}

val AppModel.tools: ComputerTools get() = ComputerTools.of(this)
