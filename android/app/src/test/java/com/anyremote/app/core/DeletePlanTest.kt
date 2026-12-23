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
        assertEquals("手机不再记住这些电脑，下次要重新连接。", plan.note)
    }

    @Test fun theOneConnectedAndThoseOnlyNearbyStay() {
        val plan = DeletePlan(listOf(computer("a"), computer("b"), computer("c", saved = false)), "a")
        assertEquals(listOf("b"), plan.computers.map { it.id })
        assertTrue(plan.note.endsWith("另有 2 台正连着或没存在手机里，这次不删。"))
    }

    @Test fun onesOnTheAccountStayListed() {
        assertTrue("在你账号里的仍会显示在列表中。" in DeletePlan(listOf(computer("a", onAccount = true)), "").note)
    }

    @Test fun noneToDeleteSaysWhy() {
        val plan = DeletePlan(listOf(computer("a", saved = false)), "")
        assertEquals("没有可删除的电脑", plan.title)
        assertEquals("选中的电脑正连着，或只是在附近找到、没存在手机里。", plan.note)
    }
}
