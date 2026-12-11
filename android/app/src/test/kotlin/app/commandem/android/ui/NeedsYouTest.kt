package app.commandem.android.ui

import app.commandem.android.data.ApiException
import app.commandem.android.data.CommandemApi
import app.commandem.android.data.DemoData
import app.commandem.android.data.FakeOwnerAuthenticator
import app.commandem.android.data.InMemorySecuritySettingsStore
import app.commandem.android.data.OwnerAuthResult
import app.commandem.android.data.OwnerGate
import app.commandem.android.data.OwnerUnlockSession
import app.commandem.android.model.Bucket
import app.commandem.android.model.Project
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class NeedsYouTest {
    private fun project(name: String) = Project(name, null, Bucket.ATTENTION, "s", null, null, null, false, 0, 0)

    private val approvals = DemoData.approvals
    private val inbox = DemoData.inbox

    @Test
    fun approvalsFirstThenGoRankedProjectsThenInboxInServerOrder() {
        val rows = needsYouRows(approvals, listOf(project("zeta"), project("alpha")), inbox)
        val kinds = rows.map { it::class.simpleName }
        val firstProject = kinds.indexOf("AttentionProject")
        val firstInbox = kinds.indexOf("InboxEntry")
        assertTrue(kinds.take(approvals.size).all { it == "ToolApproval" })
        assertEquals(approvals.size, firstProject)
        assertEquals(approvals.size + 2, firstInbox)
        // Go's order is kept: zeta before alpha, not alphabetical.
        assertEquals(listOf("zeta", "alpha"), rows.filterIsInstance<NeedsYouRow.AttentionProject>().map { it.project.name })
    }

    @Test
    fun inboxApprovalItemsAreNotDuplicated() {
        val rows = needsYouRows(approvals, emptyList(), inbox)
        assertTrue(rows.filterIsInstance<NeedsYouRow.InboxEntry>().none { it.item.kind == "approval" })
        assertEquals(inbox.count { it.kind != "approval" }, rows.filterIsInstance<NeedsYouRow.InboxEntry>().size)
    }

    private class Recording : CommandemApi by demo() {
        val decisions = mutableListOf<Triple<String, String, String>>()
        val dispatches = mutableListOf<Pair<String, String>>()
        override suspend fun approvalDecision(id: String, decision: String, reason: String, scope: String) {
            decisions += Triple(id, decision, scope)
        }
        override suspend fun dispatch(action: String, project: String, flags: Map<String, String>) {
            dispatches += action to project
        }
        companion object {
            fun demo(): CommandemApi = object : CommandemApi {
                private fun no(): Nothing = throw ApiException("unused", 500)
                override suspend fun status() = no()
                override suspend fun project(name: String) = no()
                override suspend fun inbox() = no()
                override suspend fun queue(limit: Int) = no()
                override suspend fun dispatch(action: String, project: String, flags: Map<String, String>) = no()
                override suspend fun sessions(project: String, provider: String) = no()
                override suspend fun sessionMessages(project: String, id: String, provider: String, before: Int?, limit: Int?) = no()
                override suspend fun chatOptions(project: String?) = no()
                override suspend fun sendChatTurn(
                    project: String, resume: String, message: String, idempotencyKey: String, agent: String,
                    mode: String, model: String, effort: String,
                    approve: Boolean,
                    steering: Boolean,
                    onEvent: suspend (app.commandem.android.data.ChatEvent) -> Unit,
                ) = no()
                override suspend fun approvals() = no()
                override suspend fun approvalDecision(id: String, decision: String, reason: String, scope: String) = no()
                override suspend fun roadmap() = no()
                override suspend fun pairDevices() = no()
            }
        }
    }

    private fun gate(required: Boolean = false) = OwnerGate(
        InMemorySecuritySettingsStore(required),
        OwnerUnlockSession(FakeOwnerAuthenticator(), now = { 0L }),
    )

    @Test
    fun approveIsOneCallNoScopeNoPrompt() = runBlocking {
        val api = Recording()
        val result = approveOnce(api, gate(), "a1")
        assertEquals(OwnerAuthResult.Success, result)
        assertEquals(listOf(Triple("a1", "allow", "")), api.decisions)
    }

    @Test
    fun denyIsOneCall() = runBlocking {
        val api = Recording()
        denyOnce(api, gate(), "a2")
        assertEquals(listOf(Triple("a2", "deny", "")), api.decisions)
    }

    @Test
    fun projectActionsUseExistingDispatchVerbs() = runBlocking {
        val api = Recording()
        ProjectAction.entries.forEach { runProjectAction(api, it, "p") }
        assertEquals(listOf("ack", "snooze", "stop", "open").map { it to "p" }, api.dispatches)
    }
}
