package app.commandem.android.data

import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/** The chat's Access mode: gating, the Full check, persistence, and the wire. */
class ChatAccessControllerTest {
    private val clock = FakeClock()
    private val auth = FakeOwnerAuthenticator()
    private val unlock = OwnerUnlockSession(auth, now = { clock.nowMs })
    private val settings = InMemorySecuritySettingsStore(required = true)
    private val gate = OwnerGate(settings, unlock)
    private val store = InMemoryAccessModeStore()
    private lateinit var server: FakeHttpServer

    @Before fun setUp() {
        server = FakeHttpServer()
        server.onPath("/api/health") { FakeHttpServer.CannedResponse(200, HEALTH) }
    }
    @After fun tearDown() { server.stop() }

    private fun controller(agent: String = "claude", project: String = "p", session: String? = "s1") =
        ChatAccessController(agent, project, session, store, gate)

    private fun sentBody(mode: String): String = runBlocking {
        var body = ""
        server.onPath("/api/chat") { request ->
            body = request.body
            FakeHttpServer.CannedResponse(200, """{"event":"result","ts":"2026-10-14T00:00:02Z","session_id":"s1"}""")
        }
        HttpCommandemApi(Connection(baseUrl = "http://127.0.0.1:${server.port}", token = "t")).sendChatTurn(
            project = "p", resume = "s1", message = "hi", idempotencyKey = "k", mode = mode, onEvent = {},
        )
        body
    }

    @Test
    fun aNewChatStartsInAsk() {
        assertEquals("default", controller(session = null).mode)
        assertTrue(sentBody(controller().mode).contains("\"mode\":\"default\""))
    }

    @Test
    fun theRequestCarriesTheChosenMode() = runBlocking {
        val c = controller()
        assertEquals(AccessSwitchResult.Applied("acceptEdits"), c.select("acceptEdits"))
        assertTrue(sentBody(c.mode).contains("\"mode\":\"acceptEdits\""))
        c.select("plan")
        assertTrue(sentBody(c.mode).contains("\"mode\":\"plan\""))
        c.select("bypassPermissions")
        assertTrue(sentBody(c.mode).contains("\"mode\":\"bypassPermissions\""))
        assertEquals(1, auth.prompts)
    }

    @Test
    fun autoIsSentAsTheModeAndNeverAsksForTheCheck() = runBlocking {
        auth.next = OwnerAuthResult.Failed("would fail")
        for (agent in listOf("claude", "codex")) {
            val c = controller(agent = agent, session = "auto-$agent")
            assertEquals(AccessSwitchResult.Applied("auto"), c.select("auto"))
            assertTrue(sentBody(c.mode).contains("\"mode\":\"auto\""))
            assertEquals("auto", controller(agent = agent, session = "auto-$agent").mode)
        }
        assertEquals(0, auth.prompts)
    }

    @Test
    fun fullIsNotSetWhenTheCheckFails() = runBlocking {
        val c = controller()
        c.select("acceptEdits")
        auth.next = OwnerAuthResult.Failed("Too many attempts.")
        assertEquals(AccessSwitchResult.Refused("Too many attempts."), c.select("bypassPermissions"))
        assertEquals("acceptEdits", c.mode)
        assertEquals("acceptEdits", store.load(accessChatKey("p", "s1")))
        assertFalse(sentBody(c.mode).contains("bypassPermissions"))
    }

    @Test
    fun fullIsNotSetWhenTheCheckIsCanceled() = runBlocking {
        val c = controller()
        auth.next = OwnerAuthResult.Canceled
        assertEquals(AccessSwitchResult.Canceled, c.select("bypassPermissions"))
        assertEquals("default", c.mode)
        assertEquals(null, store.load(accessChatKey("p", "s1")))
    }

    @Test
    fun onlyFullAsksForTheCheck() = runBlocking {
        val c = controller()
        for (m in listOf("plan", "default", "acceptEdits", "auto")) c.select(m)
        assertEquals(0, auth.prompts)
    }

    @Test
    fun aSecondSwitchToFullInsideTheWindowDoesNotPrompt() = runBlocking {
        val c = controller()
        c.select("bypassPermissions")
        c.select("default")
        assertEquals(AccessSwitchResult.Applied("bypassPermissions"), c.select("bypassPermissions"))
        val other = controller(project = "q", session = "s9")
        assertEquals(AccessSwitchResult.Applied("bypassPermissions"), other.select("bypassPermissions"))
        assertEquals(1, auth.prompts)
        unlock.lockNow()
        other.select("default")
        other.select("bypassPermissions")
        assertEquals(2, auth.prompts)
    }

    @Test
    fun unavailableModesCannotBeChosen() = runBlocking {
        val gemini = controller(agent = "gemini")
        val refused = gemini.select("plan")
        assertTrue(refused is AccessSwitchResult.Refused)
        assertTrue((refused as AccessSwitchResult.Refused).reason.startsWith("Plan is unavailable for Gemini"))
        assertEquals("default", gemini.mode)
        assertTrue(controller(agent = "acp:copilot").select("plan") is AccessSwitchResult.Refused)
        assertTrue(gemini.select("auto") is AccessSwitchResult.Refused)
        assertTrue(controller().select("nonsense") is AccessSwitchResult.Refused)
        assertEquals("default", gemini.mode)
        assertEquals(null, store.load(accessChatKey("p", "s1")))
    }

    @Test
    fun theModeIsSavedPerChat() = runBlocking {
        controller(session = "s1").select("acceptEdits")
        controller(session = "s2").select("plan")
        assertEquals("acceptEdits", controller(session = "s1").mode)
        assertEquals("plan", controller(session = "s2").mode)
        assertEquals("default", controller(session = "s3").mode)
        assertEquals("default", controller(project = "other", session = "s1").mode)
    }

    @Test
    fun aSavedFullSurvivesARestartWithoutANewCheck() = runBlocking {
        controller().select("bypassPermissions")
        val restarted = ChatAccessController("claude", "p", "s1", store, OwnerGate(settings, OwnerUnlockSession(auth, now = { clock.nowMs })))
        assertEquals("bypassPermissions", restarted.mode)
        assertEquals(1, auth.prompts)
    }

    @Test
    fun aSavedModeTheAgentCannotRunLoadsAsAsk() {
        store.save(accessChatKey("p", "s1"), "plan")
        assertEquals("default", controller(agent = "gemini").mode)
    }

    @Test
    fun aNewChatKeepsItsModeOnceTheServerNamesIt() = runBlocking {
        val fresh = controller(session = null)
        fresh.select("acceptEdits")
        assertEquals("default", controller(session = null).mode) // an unnamed chat is not saved
        fresh.bindSession("s-new")
        assertEquals("acceptEdits", controller(session = "s-new").mode)
        fresh.select("plan")
        assertEquals("plan", controller(session = "s-new").mode)
    }

    @Test
    fun withTheSettingOffFullNeedsNoCheck() = runBlocking {
        val open = OwnerGate(InMemorySecuritySettingsStore(), unlock)
        val c = ChatAccessController("claude", "p", "s1", store, open)
        auth.next = OwnerAuthResult.Failed("would fail")
        assertEquals(AccessSwitchResult.Applied("bypassPermissions"), c.select("bypassPermissions"))
        assertEquals(0, auth.prompts)
        assertTrue(sentBody(c.mode).contains("\"mode\":\"bypassPermissions\""))
    }

    companion object {
        const val HEALTH = """{"ok":true,"app":"commandem","version":"fixture","now":"2026-10-15T12:00:00Z","allow_dispatch":true,"device_scope":"dispatch","claude_auth":{"configured":false,"kind":"none","age_days":0,"stale":false,"threshold_days":30}}"""
    }
}
