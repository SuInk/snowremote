package com.anyremote.app.core

import com.anyremote.app.ui.dragTarget
import org.junit.Assert.assertEquals
import org.junit.Test

// The same cases as the iPhone app's ListOrderTests.swift.
class ListOrderTest {
    @Test fun draggedOnesComeFirstAndTheRestAsTheyCame() {
        assertEquals(listOf("d", "b", "a", "c"), ManualOrder.apply(listOf("a", "b", "c", "d"), listOf("d", "gone", "b")) { it })
        assertEquals(listOf("a", "b"), ManualOrder.apply(listOf("a", "b"), emptyList()) { it })
    }

    @Test fun keepingAListLeavesTheOthersAndTheOnesNotShown() {
        var all = ManualOrder.keep(emptyMap(), "windows:1", listOf("x", "y", "z"))
        all = ManualOrder.keep(all, "windows:2", listOf("q"))
        all = ManualOrder.keep(all, "windows:1", listOf("z", "x")) // y is closed now
        assertEquals(mapOf("windows:1" to listOf("z", "x", "y"), "windows:2" to listOf("q")), all)
    }

    @Test fun onlySoManyPlacesAreKept() =
        assertEquals(ManualOrder.LIMIT, ManualOrder.keep(emptyMap(), "terminals:1", (0..99).map { "$it" })["terminals:1"]?.size)

    private val folder = RemoteFolder("/", home = "/Users/me", entries = listOf(
        RemoteFile("b.txt", size = 5, modTime = 30), RemoteFile("a10.txt", size = 9, modTime = 10), RemoteFile("a2.txt", size = 1, modTime = 20),
        RemoteFile("old", dir = true, modTime = 1), RemoteFile("new", dir = true, modTime = 2), RemoteFile(".x", size = 1, modTime = 99, hidden = true),
    ))

    @Test fun foldersComeFirstInEveryOrder() {
        fun names(s: FileSort, hidden: Boolean = false, q: String = "") = folder.shown(s, hidden, q).map { it.name }
        assertEquals(listOf("new", "old", "b.txt", "a2.txt", "a10.txt"), names(FileSort.TIME))
        assertEquals(listOf("new", "old", "a2.txt", "a10.txt", "b.txt"), names(FileSort.NAME))
        assertEquals(listOf("new", "old", "a10.txt", "b.txt", "a2.txt"), names(FileSort.SIZE))
        assertEquals(".x", names(FileSort.TIME, hidden = true)[2])
        assertEquals(listOf("a2.txt", "a10.txt"), names(FileSort.NAME, q = " A"))
    }

    @Test fun thePathIsFoldersToGoBackTo() {
        fun crumbs(path: String, home: String) = RemoteFolder(path, home = home).crumbs.map { "${it.first}=${it.second}" }
        assertEquals(listOf("主目录=/Users/me"), crumbs("/Users/me", "/Users/me"))
        assertEquals(listOf("主目录=/Users/me", "Downloads=/Users/me/Downloads", "a=/Users/me/Downloads/a"), crumbs("/Users/me/Downloads/a", "/Users/me"))
        assertEquals(listOf("/=/", "Users=/Users", "mei=/Users/mei"), crumbs("/Users/mei", "/Users/me"))
        assertEquals(listOf("/=/"), crumbs("/", "/Users/me"))
        assertEquals(listOf("主目录=C:\\Users\\me", "Desktop=C:\\Users\\me\\Desktop"), crumbs("C:\\Users\\me\\Desktop", "C:\\Users\\me"))
        assertEquals(listOf("D:=D:\\", "work=D:\\work"), crumbs("D:\\work", "C:\\Users\\me"))
    }

    @Test fun aDraggedRowStaysInTheList() {
        assertEquals(2, dragTarget(0, 1.6f, 5))
        assertEquals(0, dragTarget(1, -9f, 5))
        assertEquals(4, dragTarget(3, 9f, 5))
        assertEquals(1, dragTarget(1, 0.4f, 5))
    }
}
