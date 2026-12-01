package app.commandem.android.ui

import app.commandem.android.model.ChatSession
import java.time.Instant
import org.junit.Assert.assertEquals
import org.junit.Test

class ChatsTest {
    private fun s(id: String, at: Long?, src: String? = null) =
        ChatSession(id, "claude", id, at?.let { Instant.ofEpochSecond(it) }, 1, src, null)

    @Test
    fun mostRecentFirstAcrossProjectsUndatedLast() {
        val rows = chatRows(listOf("a" to listOf(s("a1", 10), s("a2", null)), "b" to listOf(s("b1", 30), s("b2", 20))))
        assertEquals(listOf("b1", "b2", "a1", "a2"), rows.map { it.session.id })
    }

    @Test
    fun laneSessionOpensUnderItsOwnProject() {
        val rows = chatRows(listOf("a" to listOf(s("x", 5, src = "a-claude-1"))))
        assertEquals("a-claude-1", rows.single().project)
    }

    @Test
    fun duplicatesCollapseAndListIsCapped() {
        val dup = chatRows(listOf("a" to listOf(s("x", 5)), "a" to listOf(s("x", 5))))
        assertEquals(1, dup.size)
        val many = chatRows(listOf("a" to (1L..80L).map { s("s$it", it) }))
        assertEquals(MAX_CHAT_ROWS, many.size)
        assertEquals("s80", many.first().session.id)
    }
}
