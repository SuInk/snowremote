package com.anyremote.app.core

import android.app.Application
import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.core.content.pm.ShortcutInfoCompat
import androidx.core.content.pm.ShortcutManagerCompat
import androidx.core.graphics.drawable.IconCompat
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import mobilecore.Mobilecore
import java.util.WeakHashMap

/// One app on one computer, opened on its own: straight into its window, the way you'd open an
/// app on the phone. Reached from a launcher shortcut (long-press SnowRemote's icon, or one pinned
/// to the home screen) or an `anyremote://app/<app>?host=<computer>&name=<app name>&computer=<name>` link.
@Serializable
data class RemoteAppLink(val hostId: String, val hostName: String, val appId: String, val appName: String) {
    val id: String get() = "$hostId/$appId"

    val uri: Uri
        get() = Uri.Builder().scheme("snowremote").authority("app").appendPath(appId)
            .appendQueryParameter("host", hostId)
            .appendQueryParameter("name", appName)
            .appendQueryParameter("computer", hostName)
            .build()

    companion object {
        fun parse(uri: Uri?): RemoteAppLink? {
            if (uri == null || (uri.scheme != "snowremote" && uri.scheme != "anyremote") || uri.host != "app") return null
            val id = uri.path?.trim('/').orEmpty()
            if (id.isEmpty()) return null
            val name = uri.getQueryParameter("name").orEmpty()
            return RemoteAppLink(uri.getQueryParameter("host").orEmpty(), uri.getQueryParameter("computer").orEmpty(), id, name.ifEmpty { id })
        }
    }
}

/// Apps opened lately (the launcher's shortcuts), and opening one from a link.
class AppLinks private constructor(private val model: AppModel) {
    private val app = model.getApplication<Application>()
    private val prefs = app.getSharedPreferences("anyremote", Context.MODE_PRIVATE)
    private val listSer = ListSerializer(RemoteAppLink.serializer())

    var recent: List<RemoteAppLink> = prefs.getString(KEY, null)
        ?.let { runCatching { json.decodeFromString(listSer, it) }.getOrNull() } ?: emptyList()
        private set

    private data class Pending(val link: RemoteAppLink, val since: Long, var launched: Boolean, var dialed: Boolean)
    private var pending: Pending? = null

    /// Opens one app of a computer full screen: connects to that computer if it isn't the one
    /// connected, launches the app if it has no window, then shows its window.
    fun open(link: RemoteAppLink) {
        model.forgetLastOpen()
        pending = Pending(link, System.currentTimeMillis(), launched = false, dialed = false)
        val c = model.connection
        val here = c.connected && (link.hostId.isEmpty() || c.host.hostId == link.hostId)
        if (here) {
            model.snapshot?.let { openPending(it) }
            return
        }
        if (c.connecting) return // already connecting (just opened): see who answers
        model.streaming = null
        val computer = model.computers.let { it.first + it.second }.firstOrNull { it.id == link.hostId }
        if (computer != null) {
            pending?.dialed = true
            model.switchTo(computer)
        } else {
            pending = null
            model.alert = "未找到${link.hostName.ifEmpty { "该电脑" }}，请先在「电脑」页连接该设备"
        }
    }

    /// Called with each snapshot once the model has it: onEvent's are told before, and would open the app
    /// only at the one after, which on a quiet computer may be long in coming.
    fun openPending(s: StateSnapshot) {
        val p = pending ?: return
        if (p.link.hostId.isNotEmpty() && s.host.hostId != p.link.hostId) {
            if (p.dialed) return // the old computer's last news; the app's one is on its way
            pending = null
            open(p.link)
            return
        }
        // An app that isn't open is only among the installed ones.
        val entry = s.apps.firstOrNull { it.id == p.link.appId }
            ?: if (p.launched || model.installedApps.any { it.id == p.link.appId }) AppEntry(id = p.link.appId, name = p.link.appName) else null
        if (entry == null) {
            pending = null
            model.alert = "远端电脑未安装 ${p.link.appName}"
            return
        }
        val w = entry.windows.sortedBy { if (it.focused) 0 else if (it.minimized) 2 else 1 }.firstOrNull()
        if (w != null) {
            pending = null
            model.tab = AppModel.Tab.WINDOWS
            model.open(w)
            return
        }
        when {
            !p.launched -> {
                p.launched = true
                model.launchApp(entry)
            }
            System.currentTimeMillis() - p.since > 25_000 -> {
                pending = null
                model.alert = "${p.link.appName} 未打开任何窗口"
            }
            else -> model.viewModelScope.launch { delay(800); model.refreshState() }
        }
    }

    /// The link of an app window shown now, on the connected computer.
    fun linkFor(target: StreamTarget): RemoteAppLink? {
        if (target.appId.isEmpty()) return null
        val host = model.connection.host
        val name = model.snapshot?.apps?.firstOrNull { it.id == target.appId }?.name ?: target.title
        return RemoteAppLink(host.hostId, host.hostname.ifEmpty { "电脑" }, target.appId, name)
    }

    /// An app window was opened: first in the recent list, and in the launcher's shortcuts.
    fun noteRecent(target: StreamTarget) {
        val link = linkFor(target) ?: return
        recent = (listOf(link) + recent.filter { it.id != link.id }).take(LIMIT)
        prefs.edit().putString(KEY, json.encodeToString(listSer, recent)).apply()
        publishShortcuts()
    }

    /// The first four become the shortcuts on SnowRemote's launcher icon.
    private fun publishShortcuts() {
        val several = recent.map { it.hostId }.toSet().size > 1
        val max = ShortcutManagerCompat.getMaxShortcutCountPerActivity(app).coerceAtMost(4)
        val list = recent.take(max).map { shortcut(it, if (several) "${it.appName} · ${it.hostName}" else it.appName) }
        runCatching { ShortcutManagerCompat.setDynamicShortcuts(app, list) }
    }

    /// 放到主屏幕: a home-screen icon of its own that opens the app on the computer. False when
    /// the launcher can't take one.
    fun pin(link: RemoteAppLink): Boolean {
        if (!ShortcutManagerCompat.isRequestPinShortcutSupported(app)) return false
        return runCatching { ShortcutManagerCompat.requestPinShortcut(app, shortcut(link, link.appName), null) }.getOrDefault(false)
    }

    private fun shortcut(link: RemoteAppLink, label: String): ShortcutInfoCompat {
        val intent = Intent(Intent.ACTION_VIEW, link.uri).setPackage(app.packageName)
        val icon = model.icons[link.appId]?.let { IconCompat.createWithBitmap(it) }
            ?: IconCompat.createWithResource(app, app.applicationInfo.icon)
        return ShortcutInfoCompat.Builder(app, "app:" + link.id)
            .setShortLabel(label.take(24).ifEmpty { link.appName })
            .setLongLabel(label)
            .setIcon(icon)
            .setIntent(intent)
            .build()
    }

    companion object {
        private const val KEY = "recentRemoteApps"
        private const val LIMIT = 8
        private val all = WeakHashMap<AppModel, AppLinks>()
        fun of(model: AppModel): AppLinks = all.getOrPut(model) { AppLinks(model) }
    }
}

val AppModel.appLinks: AppLinks get() = AppLinks.of(this)
