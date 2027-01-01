package com.anyremote.app.core

import android.app.Application
import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.builtins.MapSerializer
import kotlinx.serialization.builtins.serializer
import java.util.WeakHashMap

/// How 窗口 and 终端 order what they list, picked on their 排序 page.
enum class ListSort(val label: String) { MANUAL("手动"), RECENT("按最近"), NAME("按名称") }

/// 电脑文件's order.
enum class FileSort(val label: String) { TIME("按时间"), NAME("按名称"), SIZE("按大小") }

/// Names as people order them: a2 before a10, whatever the case.
internal val byName = Comparator<String> { a, b ->
    val parts = { s: String -> Regex("\\d+|\\D+").findAll(s.lowercase()).map { it.value }.toList() }
    val x = parts(a)
    val y = parts(b)
    x.zip(y).firstNotNullOfOrNull { (p, q) ->
        val n = p.toBigIntegerOrNull()
        val m = q.toBigIntegerOrNull()
        (if (n != null && m != null) n.compareTo(m) else p.compareTo(q)).takeIf { it != 0 }
    } ?: x.size.compareTo(y.size)
}

/// The places things were dragged to, by list. The iPhone app (ListOrder.swift) does the same.
object ManualOrder {
    const val SERVERS = "servers"
    fun windows(host: String) = "windows:$host"
    fun terminals(host: String) = "terminals:$host"

    /// Terminals come and go: how many places are kept of a list.
    const val LIMIT = 60

    /// The dragged ones first, in their places; the others after them, as they came.
    fun <T> apply(items: List<T>, order: List<String>, id: (T) -> String): List<T> {
        val rank = order.withIndex().associate { it.value to it.index }
        return items.sortedBy { rank[id(it)] ?: Int.MAX_VALUE }
    }

    /// A list as shown now. Those not shown (closed for now) keep places after it.
    fun keep(all: Map<String, List<String>>, list: String, shown: List<String>): Map<String, List<String>> =
        all + (list to (shown + all[list].orEmpty().filter { it !in shown }).take(LIMIT))
}

/// What the page shows: folders first, then in the order picked; a search is by name, in this folder.
fun RemoteFolder.shown(sort: FileSort, hidden: Boolean, query: String): List<RemoteFile> {
    val q = query.trim()
    val names = compareBy<RemoteFile, String>(byName) { it.name }
    val order = when (sort) {
        FileSort.TIME -> compareByDescending<RemoteFile> { it.modTime }.then(names)
        FileSort.SIZE -> compareByDescending<RemoteFile> { if (it.dir) 0 else it.size }.then(names)
        FileSort.NAME -> names
    }
    return entries.filter { (hidden || !it.hidden) && it.name.contains(q, ignoreCase = true) }
        .sortedWith(compareByDescending<RemoteFile> { it.dir }.then(order))
}

/// The folders down to this one, each (name, path) to go back to: 主目录 › 下载 › …; from the disk's root
/// when outside the home folder.
val RemoteFolder.crumbs: List<Pair<String, String>>
    get() {
        val sep = if ('\\' in path && '/' !in path) '\\' else '/'
        val trimmed = { s: String -> if (s.length > 1) s.trimEnd(sep) else s }
        val here = trimmed(path)
        val home = trimmed(home)
        val out = mutableListOf<Pair<String, String>>()
        var rest = here
        var at = ""
        if (home.isNotEmpty() && (here == home || here.startsWith(home + sep))) {
            out += "主目录" to home
            at = home
            rest = here.removePrefix(home)
        } else if (here.startsWith(sep)) out += sep.toString() to sep.toString()
        for (part in rest.split(sep).filter { it.isNotEmpty() }) {
            at += if (at.isEmpty() && !here.startsWith(sep)) part else "$sep$part"
            // A Windows drive alone means its current folder: C:\ is its root.
            out += part to if (part.endsWith(':')) at + sep else at
        }
        return out
    }

/// An app that had a window open on a computer when it was last connected, and that window's title.
@Serializable
data class SeenApp(val id: String, val name: String, val title: String = "") {
    /// Its second line. 上次开着 comes first: a long title would push it off the row, which then reads
    /// as if the window were open now.
    val lastOpen: String get() = if (title.isEmpty()) "上次打开" else "上次打开 · $title"

    companion object {
        const val LIMIT = 30

        fun from(apps: List<AppEntry>): List<SeenApp> = apps.filter { it.category != "terminal" && it.windows.isNotEmpty() }
            .take(LIMIT).map { a -> SeenApp(a.id, a.name, a.windows.first().title.takeIf { it != a.name }.orEmpty()) }

        /// The open ones, and the added ones that were open before.
        fun keeping(open: List<SeenApp>, before: List<SeenApp>, added: List<String>): List<SeenApp> =
            open + before.filter { b -> b.id in added && open.none { it.id == b.id } }
    }
}

/// What 窗口, 终端 and 电脑文件 keep on this phone: their order, the apps picked for 窗口, and those last
/// seen open on each computer.
class PageLists private constructor(model: AppModel) {
    private val prefs = model.getApplication<Application>().getSharedPreferences("anyremote", Context.MODE_PRIVATE)
    private val idsJson = MapSerializer(String.serializer(), ListSerializer(String.serializer()))
    private val seenJson = MapSerializer(String.serializer(), ListSerializer(SeenApp.serializer()))

    private inline fun <reified E : Enum<E>> pick(key: String, default: E): E =
        enumValues<E>().firstOrNull { it.name == prefs.getString(key, null) } ?: default

    private var windowSortNow by mutableStateOf(pick("windowOrder", ListSort.RECENT))
    private var terminalSortNow by mutableStateOf(pick("terminalOrder", ListSort.MANUAL))
    private var fileSortNow by mutableStateOf(pick("filesOrder", FileSort.TIME))
    var windowSort: ListSort
        get() = windowSortNow
        set(v) { windowSortNow = v; prefs.edit().putString("windowOrder", v.name).apply() }
    var terminalSort: ListSort
        get() = terminalSortNow
        set(v) { terminalSortNow = v; prefs.edit().putString("terminalOrder", v.name).apply() }
    var fileSort: FileSort
        get() = fileSortNow
        set(v) { fileSortNow = v; prefs.edit().putString("filesOrder", v.name).apply() }

    private var order by mutableStateOf(prefs.getString("manualOrder", null)
        ?.let { runCatching { json.decodeFromString(idsJson, it) }.getOrNull() } ?: emptyMap())

    /// The apps picked for 窗口, by computer; none: every open one.
    private var picked by mutableStateOf(prefs.getString("windowsPicked", null)
        ?.let { runCatching { json.decodeFromString(idsJson, it) }.getOrNull() } ?: emptyMap())

    var seen by mutableStateOf(prefs.getString("windowsSeen", null)
        ?.let { runCatching { json.decodeFromString(seenJson, it) }.getOrNull() } ?: emptyMap())
        private set

    /// The computers folded shut on 窗口 and on 终端, by ManualOrder's names of their lists.
    private var folded by mutableStateOf(prefs.getStringSet("foldedLists", emptySet()).orEmpty().toSet())

    fun isOpen(list: String) = list !in folded

    fun setOpen(list: String, open: Boolean) {
        folded = if (open) folded - list else folded + list
        prefs.edit().putStringSet("foldedLists", folded).apply()
    }

    fun keep(list: String, shown: List<String>) {
        order = ManualOrder.keep(order, list, shown)
        prefs.edit().putString("manualOrder", json.encodeToString(idsJson, order)).apply()
    }

    /// recent: the items as they come are the latest first; otherwise the latest is last.
    fun <T> sorted(items: List<T>, sort: ListSort, list: String, latestFirst: Boolean, id: (T) -> String, name: (T) -> String): List<T> = when (sort) {
        ListSort.MANUAL -> ManualOrder.apply(items, order[list].orEmpty(), id)
        ListSort.RECENT -> if (latestFirst) items else items.reversed()
        ListSort.NAME -> items.sortedWith(compareBy(byName, name))
    }

    fun pickedOn(host: String): List<String> = picked[host].orEmpty()

    fun togglePicked(host: String, app: String) {
        val now = pickedOn(host).let { if (app in it) it - app else it + app }
        picked = if (now.isEmpty()) picked - host else picked + (host to now)
        prefs.edit().putString("windowsPicked", json.encodeToString(idsJson, picked)).apply()
    }

    /// Which of the open apps 窗口 shows: the ones picked; every one while none of those is open, so
    /// that the page is never empty with windows there.
    fun <T> onPage(host: String, open: List<T>, id: (T) -> String): List<T> =
        open.filter { id(it) in pickedOn(host) }.ifEmpty { open }

    /// The apps of a computer that isn't connected: the ones added. A search looks through all that were
    /// open there, and through the titles.
    fun seenOn(c: Computer, query: String): List<SeenApp> {
        val all = seen[c.id].orEmpty()
        return if (query.isEmpty()) all.filter { it.id in pickedOn(c.id) }
        else all.filter { a -> listOf(c.name, a.name, a.title).any { it.contains(query, ignoreCase = true) } }
    }

    fun saw(s: StateSnapshot) {
        // An added one stays listed when it is closed.
        val now = SeenApp.keeping(SeenApp.from(s.apps), seen[s.host.hostId].orEmpty(), pickedOn(s.host.hostId))
        if (s.host.hostId.isEmpty() || now.isEmpty() || seen[s.host.hostId] == now) return
        keepSeen(seen + (s.host.hostId to now))
    }

    fun forget(host: String) { if (host in seen) keepSeen(seen - host) }

    private fun keepSeen(now: Map<String, List<SeenApp>>) {
        seen = now
        prefs.edit().putString("windowsSeen", json.encodeToString(seenJson, now)).apply()
    }

    companion object {
        private val all = WeakHashMap<AppModel, PageLists>()
        fun of(model: AppModel): PageLists = all.getOrPut(model) { PageLists(model) }
    }
}

val AppModel.lists: PageLists get() = PageLists.of(this)
