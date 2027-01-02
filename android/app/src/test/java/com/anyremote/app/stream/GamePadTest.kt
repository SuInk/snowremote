package com.anyremote.app.stream

import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import kotlin.math.abs

class GamePadTest {
    @Test fun silverPalaceKeysAndLayout() {
        val choices = GameKey.choices.toSet()
        assertEquals(choices.size, GameKey.choices.size)
        assertTrue(choices.intersect(setOf("w", "a", "s", "d")).isEmpty())
        for (wide in listOf(false, true)) {
            val keys = GameKey.preset(wide).toMutableList()
            assertEquals(listOf("m0", "m1", "m2", "shift", "e", "q", "f"), keys.map { it.id })
            assertTrue(keys.all { it.id in choices })
            for ((i, a) in keys.withIndex()) {
                for (b in keys.drop(i + 1)) {
                    val dx = (a.x - b.x) * (if (wide) 600 else 320)
                    val dy = (a.y - b.y) * (if (wide) 320 else 520)
                    val gap = (a.size + b.size) / 2
                    assertTrue("${a.id} overlaps ${b.id}", abs(dx) >= gap || abs(dy) >= gap)
                }
            }
            keys[0] = keys[0].copy(name = "普攻", size = 74f)
            assertEquals(keys, GameKey.decode(GameKey.code(keys)))
            assertTrue(GameKey.decode(GameKey.code(listOf(keys.first(), keys.first()))) == null)
            assertTrue(GameKey.decode("SR1-???") == null)
            assertEquals(keys, Json.decodeFromString<List<GameKey>>(Json.encodeToString(keys)))
        }
    }
}
