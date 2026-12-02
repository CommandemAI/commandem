package app.commandem.android.data

import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class DemoDataTest {
    private val api = DemoCommandemApi { StatusDecoder.decode("""{"attention":[],"active":[],"idle":[]}""") }

    @Test
    fun inboxIsVariedAndFull() = runBlocking {
        val inbox = api.inbox()
        assertTrue(inbox.items.size in 4..6)
        assertEquals(inbox.items.size, inbox.total)
        val kinds = inbox.items.map { it.kind }.toSet()
        assertTrue("kinds=$kinds", kinds.containsAll(listOf("approval", "plan", "blocked", "review", "run")))
        assertEquals(inbox.items.size, inbox.byKind.values.sum())
    }

    @Test
    fun bridgeDecisionsTileMatchesApprovalsAndPlansOnTheInbox() = runBlocking {
        val tile = api.bridge().tiles.first { it.id == "waiting" }
        assertEquals("Decisions", tile.label)
        val decisions = api.inbox().items.count { it.kind == "approval" || it.kind == "plan" }
        assertEquals(decisions, tile.value)
    }

    @Test
    fun approvalsSpanProjectsAndKinds() = runBlocking {
        val approvals = api.approvals()
        assertTrue(approvals.approvals.size in 3..4)
        assertTrue(approvals.approvals.map { it.project }.toSet().size >= 3)
        assertTrue(approvals.approvals.map { it.kind }.toSet().size >= 2)
    }

    @Test
    fun queueHasMixedStates() = runBlocking {
        val queue = api.queue(50)
        assertTrue(queue.runs.size in 4..6)
        assertTrue(queue.counts.keys.containsAll(listOf("executing", "awaiting-approval", "queued", "done", "failed")))
        assertEquals(queue.runs.size, queue.counts.values.sum())
    }

    @Test
    fun roadmapHasNowAndNextWithPartialTasks() = runBlocking {
        val roadmap = api.roadmap()
        val statuses = roadmap.missions.map { it.status }.toSet()
        assertTrue(statuses.containsAll(listOf("now", "next")))
        assertTrue(roadmap.missions.any { (it.tasksDone ?: 0) > 0 && (it.tasksDone ?: 0) < (it.tasksTotal ?: 0) })
        assertEquals(roadmap.projects.sumOf { it.total }, roadmap.missionsTotal)
    }

    @Test
    fun chatTranscriptIsLongAndAlternates() = runBlocking {
        val transcript = api.sessionMessages("aurora-api", DemoData.SESSION, "claude", null, null)
        assertTrue(transcript.messages.size in 6..10)
        assertTrue(transcript.messages.any { it.role == "user" })
        assertTrue(transcript.messages.any { it.role == "assistant" })
        assertTrue(transcript.messages.any { it.details.isNotEmpty() })
    }

    @Test
    fun demoStaysReadOnly() = runBlocking {
        assertEquals("Demo data is read-only.", api.mutationAccess().reason)
    }
}
