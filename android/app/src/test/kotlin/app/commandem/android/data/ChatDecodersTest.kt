package app.commandem.android.data

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Conformance cases against the checked-in API-contract fixtures
 * (contract/fixtures/{chat_sessions,chat_session_messages,chat_options}/normal.json --
 * docs/design-api-contract.md section 6.1), read from the repo root
 * rather than duplicated as string literals so these tests and the Go
 * schema drift test ([TestFixturesValidateAgainstSchema]) can never
 * silently diverge on what "normal" looks like. Gradle's `Test` task runs
 * with `android/app` as its working directory (see StatusDecoderTest's
 * doc comment for the precedent), so `../../contract/fixtures/...`
 * resolves to the repo-root `contract/fixtures/` directory.
 */
private fun contractFixture(payload: String, file: String = "normal.json"): String {
    val path = File("../../contract/fixtures/$payload/$file")
    check(path.exists()) { "fixture missing at ${path.absolutePath}" }
    return path.readText()
}

class SessionsDecoderTest {
    @Test
    fun decodesTheRealFixture() {
        val response = SessionsDecoder.decode(contractFixture("chat_sessions"))
        assertEquals("Commandem", response.project)
        assertEquals("claude", response.provider)
        assertEquals(2, response.sessions.size)
        val first = response.sessions[0]
        assertEquals("sess_8f3a21", first.id)
        assertEquals("Fix the dispatch 403 message", first.title)
        assertNotNull(first.lastActivity)
        assertEquals(42, first.messages)
        assertNull(first.sourceProject)
    }

    @Test
    fun foldsAWorkbenchLaneSessionAndResolvesEffectiveProject() {
        val response = SessionsDecoder.decode(contractFixture("chat_sessions"))
        val lane = response.sessions[1]
        assertEquals("Commandem-claude-805-web", lane.sourceProject)
        assertEquals("claude-805-web", lane.workbenchAgent)
        assertNull("no last_activity in the fixture's second entry", lane.lastActivity)
        assertEquals("Commandem-claude-805-web", lane.effectiveProject("Commandem"))
        assertEquals("Commandem", response.sessions[0].effectiveProject("Commandem"))
    }
}

class SessionMessagesDecoderTest {
    @Test
    fun decodesTheRealFixture() {
        val transcript = SessionMessagesDecoder.decode(contractFixture("chat_session_messages"))
        assertEquals("Commandem", transcript.project)
        assertEquals("sess_8f3a21", transcript.id)
        assertEquals("claude-opus-4-8", transcript.model)
        assertEquals("high", transcript.effort)
        assertEquals(2, transcript.messages.size)
        assertEquals("user", transcript.messages[0].role)
        assertTrue(transcript.hasMore)
        assertEquals(0, transcript.nextBefore)
        assertEquals(false, transcript.truncated)

        val assistant = transcript.messages[1]
        assertEquals(1, assistant.details.size)
        val detail = assistant.details[0]
        assertEquals("tool", detail.kind)
        assertEquals("Edit", detail.title)
        assertEquals("cmd/commandem/web.go", detail.filePath)
        assertEquals(false, detail.failed)
    }
}

class ChatOptionsDecoderTest {
    @Test
    fun decodesTheRealFixtureIncludingEffortsByModel() {
        val options = ChatOptionsDecoder.decode(contractFixture("chat_options"))
        assertEquals(2, options.providers.size)
        val claude = options.providers.first { it.id == "claude" }
        assertTrue(claude.isDefault)
        assertEquals(listOf("default", "sonnet", "opus", "haiku"), claude.models)
        assertEquals(listOf("low", "medium", "high"), claude.effortsByModel["sonnet"])
        assertEquals(listOf("medium", "high", "xhigh", "max"), claude.effortsByModel["opus"])

        val codex = options.providers.first { it.id == "codex" }
        assertEquals(false, codex.isDefault)
        assertTrue(codex.effortsByModel.isEmpty())
    }
}
