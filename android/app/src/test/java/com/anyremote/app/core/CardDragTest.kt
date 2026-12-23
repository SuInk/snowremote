package com.anyremote.app.core

import org.junit.Assert.assertEquals
import org.junit.Test

/// The same cases as the iPhone app's CardDragTests.swift.
class CardDragTest {
    private val rows = listOf("家里" to listOf("a", "b"), "公司" to emptyList(), null to listOf("c"))

    private fun moved(id: String, to: String?, after: String?) = cardsPlaced(rows, id, to, after).map { "${it.second ?: "-"}:${it.first}" }

    @Test fun withinAGroup() {
        assertEquals(listOf("家里:b", "家里:a", "-:c"), moved("a", "家里", "b"))
        assertEquals(listOf("家里:b", "家里:a", "-:c"), moved("b", "家里", null))
    }

    @Test fun toAnotherGroup() {
        assertEquals(listOf("家里:b", "-:c", "-:a"), moved("a", null, "c"))
        assertEquals(listOf("家里:a", "家里:b", "公司:c"), moved("c", "公司", null))
    }
}
