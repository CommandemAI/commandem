package app.commandem.android.data

import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/** The Security setting, and remembered approval scopes behind it. */
class OwnerGateTest {
    private val clock = FakeClock()
    private val auth = FakeOwnerAuthenticator()
    private val settings = InMemorySecuritySettingsStore()
    private val session = OwnerUnlockSession(auth, now = { clock.nowMs })
    private fun gate() = OwnerGate(settings, session)
    private lateinit var server: FakeHttpServer
    private val decisions = mutableListOf<String>()

    @Before fun setUp() {
        server = FakeHttpServer()
        server.onPath("/api/health") { FakeHttpServer.CannedResponse(200, ChatAccessControllerTest.HEALTH) }
        server.onPath("/api/approvals/decision") { request ->
            decisions.add(request.body)
            val id = Regex("\"id\":\"([^\"]+)\"").find(request.body)!!.groupValues[1]
            val decision = Regex("\"decision\":\"([^\"]+)\"").find(request.body)!!.groupValues[1]
            FakeHttpServer.CannedResponse(200, """{"ok":true,"id":"$id","decision":"$decision"}""")
        }
    }
    @After fun tearDown() { server.stop() }
    private fun api() = HttpCommandemApi(Connection(baseUrl = "http://127.0.0.1:${server.port}", token = "t"))

    @Test
    fun theSettingIsOffByDefault() = runBlocking {
        assertFalse(InMemorySecuritySettingsStore().requireOwnerCheck())
        val g = gate()
        assertFalse(g.required.value)
        auth.next = OwnerAuthResult.Failed("would fail")
        assertEquals(OwnerAuthResult.Success, g.authorize("r"))
        assertEquals(0, auth.prompts)
    }

    @Test
    fun turningItOnNeedsNoCheckAndThenTheWindowApplies() = runBlocking {
        val g = gate()
        assertEquals(OwnerAuthResult.Success, g.setRequired(true, "r"))
        assertEquals(0, auth.prompts)
        assertTrue(g.required.value)
        assertTrue(settings.requireOwnerCheck())
        assertEquals(OwnerAuthResult.Success, g.authorize("r"))
        assertEquals(OwnerAuthResult.Success, g.authorize("r"))
        assertEquals(1, auth.prompts)
        session.onBackgrounded()
        clock.advanceMinutes(11)
        session.onForegrounded()
        g.authorize("r")
        assertEquals(2, auth.prompts)
        session.onDeviceLocked()
        g.authorize("r")
        assertEquals(3, auth.prompts)
    }

    @Test
    fun whenOnAFailedCheckRefuses() = runBlocking {
        settings.setRequireOwnerCheck(true)
        val g = gate()
        auth.next = OwnerAuthResult.Failed("no match")
        assertEquals(OwnerAuthResult.Failed("no match"), g.authorize("r"))
        auth.next = OwnerAuthResult.Canceled
        assertEquals(OwnerAuthResult.Canceled, g.authorize("r"))
    }

    @Test
    fun turningItOffNeedsOneSuccessfulCheck() = runBlocking {
        settings.setRequireOwnerCheck(true)
        val g = gate()
        g.authorize("r") // an open window is not enough to turn the check off
        auth.next = OwnerAuthResult.Canceled
        assertEquals(OwnerAuthResult.Canceled, g.setRequired(false, "r"))
        assertTrue(g.required.value)
        assertTrue(settings.requireOwnerCheck())
        auth.next = OwnerAuthResult.Failed("no match")
        assertEquals(OwnerAuthResult.Failed("no match"), g.setRequired(false, "r"))
        assertTrue(settings.requireOwnerCheck())
        auth.next = OwnerAuthResult.Success
        assertEquals(OwnerAuthResult.Success, g.setRequired(false, "r"))
        assertFalse(g.required.value)
        assertFalse(settings.requireOwnerCheck())
        assertEquals(4, auth.prompts)
    }

    @Test
    fun turningItBackOnStartsLocked() = runBlocking {
        settings.setRequireOwnerCheck(true)
        val g = gate()
        g.setRequired(false, "r")
        g.setRequired(true, "r")
        assertFalse(session.unlocked.value)
        g.authorize("r")
        assertEquals(2, auth.prompts)
    }

    @Test
    fun theSettingSurvivesARestart() = runBlocking {
        gate().setRequired(true, "r")
        assertTrue(OwnerGate(settings, OwnerUnlockSession(auth, now = { clock.nowMs })).required.value)
    }

    @Test
    fun scopeLabelsMatchTheMac() {
        assertEquals(listOf("session", "project", "global"), ApprovalScopes.remembered)
        assertEquals("This session", ApprovalScopes.label("session"))
        assertEquals("This project", ApprovalScopes.label("project"))
        assertEquals("All projects", ApprovalScopes.label("global"))
    }

    @Test
    fun allowOnceNeverPrompts() = runBlocking {
        settings.setRequireOwnerCheck(true)
        auth.next = OwnerAuthResult.Failed("would fail")
        assertEquals(OwnerAuthResult.Success, decideApproval(api(), gate(), "a1", "allow"))
        assertEquals(OwnerAuthResult.Success, decideApproval(api(), gate(), "a2", "deny"))
        assertEquals(0, auth.prompts)
        assertEquals(2, decisions.size)
        assertFalse(decisions[0].contains("\"scope\":\""))
    }

    @Test
    fun aRememberedScopeIsNotSentWithoutAnUnlock() = runBlocking {
        settings.setRequireOwnerCheck(true)
        for (scope in listOf("session", "project", "global")) {
            auth.next = OwnerAuthResult.Canceled
            assertEquals(OwnerAuthResult.Canceled, decideApproval(api(), gate(), "a1", "allow", scope))
            auth.next = OwnerAuthResult.Failed("no match")
            assertEquals(OwnerAuthResult.Failed("no match"), decideApproval(api(), gate(), "a1", "allow", scope))
        }
        assertEquals(emptyList<String>(), decisions)
        auth.next = OwnerAuthResult.Success
        assertEquals(OwnerAuthResult.Success, decideApproval(api(), gate(), "a1", "allow", "project"))
        assertEquals(OwnerAuthResult.Success, decideApproval(api(), gate(), "a2", "allow", "global"))
        assertEquals(7, auth.prompts) // the second remembered scope rides the open window
        assertEquals(2, decisions.size)
        assertTrue(decisions[0].contains("\"scope\":\"project\""))
    }

    @Test
    fun withTheSettingOffARememberedScopeNeedsNoCheck() = runBlocking {
        auth.next = OwnerAuthResult.Failed("would fail")
        assertEquals(OwnerAuthResult.Success, decideApproval(api(), gate(), "a1", "allow", "session"))
        assertEquals(0, auth.prompts)
        assertTrue(decisions.single().contains("\"scope\":\"session\""))
    }

    @Test
    fun anUnknownScopeIsNeverSent() = runBlocking {
        val result = decideApproval(api(), gate(), "a1", "allow", "forever")
        assertTrue(result is OwnerAuthResult.Failed)
        assertTrue(decideApproval(api(), gate(), "a1", "deny", "project") is OwnerAuthResult.Failed)
        assertEquals(emptyList<String>(), decisions)
    }
}
