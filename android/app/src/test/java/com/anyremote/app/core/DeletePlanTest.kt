package com.anyremote.app.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/// The same cases as the iPhone app's DeletePlanTests.swift.
class DeletePlanTest {
    private fun computer(id: String, saved: Boolean = true, onAccount: Boolean = false) =
        Computer(id, id, Computer.Reach.OFFLINE, if (saved) SavedComputer(id, id, "", 0) else null, onAccount = onAccount)

    @Test fun theOnesRememberedAreDeleted() {
        val plan = DeletePlan(listOf(computer("a"), computer("b")), "")
        assertEquals(listOf("a", "b"), plan.computers.map { it.id })
        assertEquals("删除后下次访问需重新连接。", plan.note)
    }

    @Test fun theOneConnectedAndThoseOnlyNearbyStay() {
        val plan = DeletePlan(listOf(computer("a"), computer("b"), computer("c", saved = false)), "a")
        assertEquals(listOf("b"), plan.computers.map { it.id })
        assertTrue(plan.note.endsWith("另有 2 台处于连接中或未保存在本机，已跳过。"))
    }

    @Test fun onesOnTheAccountAreRemovedToo() {
        val plan = DeletePlan(listOf(computer("a", saved = false, onAccount = true)), "")
        assertEquals(listOf("a"), plan.computers.map { it.id })
        assertTrue("会同时从当前账号或设备组中移除。" in plan.note)
    }

    @Test fun savedPasswordsGoWithThem() {
        val picked = listOf(computer("a"), computer("b"))
        assertTrue("已保存的登录密码也将一并删除。" in DeletePlan(picked, "", setOf("b")).note)
        // That of one which stays isn't said to go.
        assertTrue("已保存的登录密码" !in DeletePlan(picked, "b", setOf("b")).note)
    }

    @Test fun oneIsAskedAbout() {
        assertEquals("删除后下次访问需重新连接。", DeletePlan.note(computer("a"), password = false))
        assertEquals("已保存的登录密码也将一并删除。会同时从当前账号或设备组中移除。", DeletePlan.note(computer("a", onAccount = true), password = true))
    }

    @Test fun noneToDeleteSaysWhy() {
        val plan = DeletePlan(listOf(computer("a", saved = false)), "")
        assertEquals("没有可删除的电脑", plan.title)
        assertEquals("当前已连接或未保存在本机的电脑无法删除。", plan.note)
    }
}
