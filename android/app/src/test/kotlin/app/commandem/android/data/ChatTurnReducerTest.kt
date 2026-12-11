package app.commandem.android.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ChatTurnReducerTest {
    private fun event(
        event: String,
        text: String? = null,
        sessionId: String? = null,
        message: String? = null,
        confirmId: String? = null,
        tool: String? = null,
        toolInput: String? = null,
        capabilities: List<String>? = null,
        userMessageId: String? = null,
    ) = ChatEvent(
        event = event, ts = "2026-10-15T00:00:00Z", text = text, sessionID = sessionId, message = message,
        confirmID = confirmId, tool = tool, toolInput = toolInput,
        capabilities = capabilities, userMessageID = userMessageId,
    )

    @Test
    fun aConfirmEventRaisesAPendingApprovalAndResolvedClearsIt() {
        var state = ChatTurnState()
        state = state.fold(event("confirm", confirmId = "c-1", tool = "Bash", toolInput = "rm -rf build"))
        assertEquals(PendingApproval("c-1", "Bash", "rm -rf build"), state.pendingApproval)
        assertFalse(state.done)
        state = state.fold(event("confirm_resolved", confirmId = "other"))
        assertEquals("c-1", state.pendingApproval?.confirmId)
        state = state.fold(event("confirm_resolved", confirmId = "c-1"))
        assertNull(state.pendingApproval)
    }

    @Test
    fun steeringIsOfferedOnlyWhenTheServerAdvertisesMobileSteer() {
        val without = ChatTurnState().fold(event("hello", capabilities = listOf("images")))
        assertFalse(without.canSteer)
        val with = ChatTurnState().fold(event("hello", capabilities = listOf("steer", "mobile_steer")))
        assertTrue(with.canSteer)
        assertFalse(with.fold(event("result")).canSteer)
    }

    @Test
    fun aFailedSteerSurfacesItsReasonWithoutEndingTheTurn() {
        val state = ChatTurnState(canSteer = true)
            .fold(event("steer_failed", message = "the turn is not accepting corrections", userMessageId = "s-1"))
        assertFalse(state.done)
        assertEquals("the turn is not accepting corrections", state.steerError)
    }

    @Test
    fun aTerminalEventDropsAPendingApproval() {
        val raised = ChatTurnState().fold(event("confirm", confirmId = "c-2", tool = "Edit"))
        assertEquals("c-2", raised.pendingApproval?.confirmId)
        assertNull(raised.fold(event("result")).pendingApproval)
        assertNull(raised.fold(event("error", message = "boom")).pendingApproval)
    }

    @Test
    fun approvalChoicesOfferOnceProjectAllProjectsAndDeny() {
        assertEquals(
            listOf(
                ApprovalChoice("Allow once", "allow", ""),
                ApprovalChoice("Allow for this project", "allow", "project"),
                ApprovalChoice("Allow for all projects", "allow", "global"),
                ApprovalChoice("Deny", "deny", ""),
            ),
            approvalChoices(),
        )
    }

    @Test
    fun deltasAccumulateInOrder() {
        var state = ChatTurnState()
        state = state.fold(event("delta", text = "Hel"))
        state = state.fold(event("delta", text = "lo"))
        assertEquals("Hello", state.assistantText)
        assertFalse(state.done)
    }

    @Test
    fun anAssistantEventReplacesRatherThanAppends() {
        var state = ChatTurnState(assistantText = "partial")
        state = state.fold(event("assistant", text = "the full reply"))
        assertEquals("the full reply", state.assistantText)
    }

    @Test
    fun sessionIdUpdatesWhenPresentOnAnyEvent() {
        var state = ChatTurnState()
        state = state.fold(event("delta", text = "hi", sessionId = "sess_new"))
        assertEquals("sess_new", state.sessionId)
        assertEquals("hi", state.assistantText)
    }

    @Test
    fun resultMarksDoneWithoutAnError() {
        var state = ChatTurnState(assistantText = "done text")
        state = state.fold(event("result"))
        assertTrue(state.done)
        assertNull(state.error)
    }

    @Test
    fun errorMarksDoneWithTheServersMessage() {
        var state = ChatTurnState()
        state = state.fold(event("error", message = "claude is out of quota"))
        assertTrue(state.done)
        assertEquals("claude is out of quota", state.error)
    }

    @Test
    fun errorWithNoMessageGetsAFallback() {
        var state = ChatTurnState()
        state = state.fold(event("error", message = ""))
        assertTrue(state.done)
        assertEquals("The chat ended with an error.", state.error)
    }

    @Test
    fun anUnrecognizedEventIsIgnored() {
        var state = ChatTurnState(assistantText = "unchanged")
        state = state.fold(event("tool_use"))
        assertEquals("unchanged", state.assistantText)
        assertFalse(state.done)
    }

    @Test
    fun aSecondConfirmQueuesBehindTheFirstAndBothStayAnswerable() {
        var state = ChatTurnState()
        state = state.fold(event("confirm", confirmId = "c-1", tool = "Bash"))
        state = state.fold(event("confirm", confirmId = "c-2", tool = "Edit"))
        assertEquals("c-1", state.visibleApproval(emptySet())?.confirmId)
        assertEquals("c-2", state.visibleApproval(setOf("c-1"))?.confirmId)
        state = state.fold(event("confirm_resolved", confirmId = "c-1"))
        assertEquals("c-2", state.pendingApproval?.confirmId)
        assertNull(state.fold(event("confirm_resolved", confirmId = "c-2")).pendingApproval)
    }

    @Test
    fun anAnsweredConfirmIsNotShownAgainBeforeItsResolvedEventArrives() {
        val state = ChatTurnState().fold(event("confirm", confirmId = "c-1", tool = "Bash"))
        val answered = setOf("c-1")
        assertNull(state.visibleApproval(answered))
        // A later stream event re-folds the same state; the card must stay hidden.
        assertNull(state.fold(event("delta", text = "x")).visibleApproval(answered))
        // A replayed confirm for the same id is also hidden.
        assertNull(state.fold(event("confirm", confirmId = "c-1", tool = "Bash")).visibleApproval(answered))
    }

    @Test
    fun steerIdIsReusedForARetryOfTheSameTextOnly() {
        var n = 0
        val ids = SteerIdMemory(mint = { "id-${++n}" })
        val first = ids.idFor("use the other branch")
        assertEquals(first, ids.idFor("use the other branch"))
        assertTrue(first != ids.idFor("something else"))
        val third = ids.idFor("something else")
        ids.succeeded()
        assertTrue(third != ids.idFor("something else"))
    }

    @Test
    fun onlyAnAskModeClaudeOrCodexTurnAsksForApprovalAndSteering() {
        assertEquals(ChatTurnFlags(approve = true, steering = true), chatTurnFlags("claude", AccessModes.ASK))
        assertEquals(ChatTurnFlags(approve = true, steering = true), chatTurnFlags("", AccessModes.ASK))
        assertEquals(ChatTurnFlags(approve = true, steering = true), chatTurnFlags("Codex", AccessModes.ASK))
        for (mode in listOf(AccessModes.PLAN, AccessModes.ACCEPT_EDITS, AccessModes.AUTO, AccessModes.FULL)) {
            assertEquals(mode, ChatTurnFlags(approve = false, steering = false), chatTurnFlags("claude", mode))
        }
        // Approval is offered on other agents, but the server refuses steering for them.
        assertEquals(ChatTurnFlags(approve = true, steering = false), chatTurnFlags("gemini", AccessModes.ASK))
    }
}
