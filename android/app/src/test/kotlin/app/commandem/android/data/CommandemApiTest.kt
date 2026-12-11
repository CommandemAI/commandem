package app.commandem.android.data

import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test

/**
 * [normalizeBaseUrl]/[clampQueueLimit]/[dispatchRequestJson] are pure
 * (no I/O), tested directly below. [HttpCommandemApi] itself is proven
 * against a REAL local HTTP server ([FakeHttpServer], a minimal hand-rolled
 * `ServerSocket`-based server written for this test -- see its doc comment
 * for why `com.sun.net.httpserver.HttpServer` doesn't work in this unit
 * test's compile step), so the Authorization header, the dispatch JSON
 * body shape, and the 401/403/200-with-ok:false error mapping are
 * exercised through the exact `HttpURLConnection` code path production
 * uses, the same "prove the wiring, not just the decoder" standard
 * StatusDecoderTest's fixture-file read already follows for /api/status.
 */
class CommandemApiTest {
    private lateinit var server: FakeHttpServer

    @Before
    fun startServer() {
        server = FakeHttpServer()
        // Existing success/error controls exercise their original endpoint
        // after a real, eligible capability response; no mutation is exempt.
        server.onPath("/api/health") {
            FakeHttpServer.CannedResponse(200, """{"ok":true,"app":"commandem","version":"fixture","now":"2026-10-15T12:00:00Z","allow_dispatch":true,"device_scope":"dispatch","claude_auth":{"configured":false,"kind":"none","age_days":0,"stale":false,"threshold_days":30}}""")
        }
    }

    @After
    fun stopServer() {
        server.stop()
    }

    private val baseUrl: String get() = "http://127.0.0.1:${server.port}"

    // --- pure helpers ---------------------------------------------------

    @Test
    fun normalizeBaseUrlTrimsWhitespaceAndOneOrMoreTrailingSlashes() {
        assertEquals("http://host:7375", normalizeBaseUrl(" http://host:7375 "))
        assertEquals("http://host:7375", normalizeBaseUrl("http://host:7375/"))
        assertEquals("http://host:7375", normalizeBaseUrl("http://host:7375///"))
        assertEquals("", normalizeBaseUrl(""))
    }

    @Test
    fun clampQueueLimitMirrorsTheServersOwnDefaultAndCeiling() {
        // Mirrors cmd/commandem/web.go's queueLimitFromRequest: non-positive
        // falls back to the default, anything above the ceiling is capped.
        assertEquals(QueueDefaults.DEFAULT_LIMIT, clampQueueLimit(0))
        assertEquals(QueueDefaults.DEFAULT_LIMIT, clampQueueLimit(-5))
        assertEquals(25, clampQueueLimit(25))
        assertEquals(QueueDefaults.MAX_LIMIT, clampQueueLimit(QueueDefaults.MAX_LIMIT + 1000))
        assertEquals(QueueDefaults.MAX_LIMIT, clampQueueLimit(QueueDefaults.MAX_LIMIT))
    }

    @Test
    fun queueUrlEmbedsTheClampedLimit() {
        assertEquals("http://h/api/queue?limit=50", queueUrl("http://h", 0))
        assertEquals("http://h/api/queue?limit=500", queueUrl("http://h", 999999))
        assertEquals("http://h/api/queue?limit=10", queueUrl("http://h", 10))
    }

    @Test
    fun projectUrlEncodesTheProjectName() {
        assertEquals("http://h/api/project?name=my+project", projectUrl("http://h", "my project"))
    }

    @Test
    fun dispatchRequestJsonOmitsAnEmptyProjectAndEmptyFlags() {
        // kill-by-run/kill-all dispatch with no project; mirrors
        // ios/Sources/CommandemAPI.swift's `dispatch`: project is omitted
        // entirely from the body, not sent as an empty string.
        val json = dispatchRequestJson("kill", "", mapOf("all" to "true"))
        assertFalse("blank project must be omitted, not sent as \"\"", json.contains("\"project\""))
        assertTrue(json.contains("\"action\":\"kill\""))
        assertTrue(json.contains("\"all\":\"true\""))
    }

    @Test
    fun dispatchRequestJsonIncludesANonBlankProjectAndOmitsEmptyFlags() {
        val json = dispatchRequestJson("ack", "aurora-api", emptyMap())
        assertTrue(json.contains("\"action\":\"ack\""))
        assertTrue(json.contains("\"project\":\"aurora-api\""))
        assertFalse(json.contains("\"flags\""))
    }

    // --- real HTTP round-trips ------------------------------------------

    @Test
    fun statusSendsTheBearerTokenAndDecodesTheResponse() = runBlocking {
        var sawAuthHeader: String? = null
        server.onPath("/api/status") { request ->
            sawAuthHeader = request.authorization
            FakeHttpServer.CannedResponse(
                200,
                """{"attention":[],"active":[],"idle":[],"ts":"2026-10-14T00:00:00Z","refresh_ms":3000}""",
            )
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "test-token-123"))
        val status = api.status()
        assertEquals("Bearer test-token-123", sawAuthHeader)
        assertEquals(3000L, status.refreshMs)
    }

    @Test
    fun queuePassesTheRequestedLimitAsAQueryParameter() = runBlocking {
        var sawQuery: String? = null
        server.onPath("/api/queue") { request ->
            sawQuery = request.query
            FakeHttpServer.CannedResponse(200, """{"runs":[],"total":0,"counts":{}}""")
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        api.queue(limit = 25)
        assertEquals("limit=25", sawQuery)
    }

    @Test
    fun a401ThrowsAnApiExceptionWithoutRetrying() = runBlocking {
        server.onPath("/api/status") { FakeHttpServer.CannedResponse(401, "{}") }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "wrong-token"))
        try {
            api.status()
            fail("expected an ApiException on 401")
        } catch (e: ApiException) {
            assertEquals(401, e.statusCode)
        }
    }

    @Test
    fun a403OnDispatchSurfacesTheServersOwnDisabledMessage() = runBlocking {
        server.onPath("/api/dispatch") {
            FakeHttpServer.CannedResponse(
                403,
                """{"error":"dispatch is disabled; start `commandem web` with --allow-dispatch to enable it"}""",
            )
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        try {
            api.dispatch(action = "ack", project = "aurora-api")
            fail("expected an ApiException on 403")
        } catch (e: ApiException) {
            assertEquals(403, e.statusCode)
            assertTrue(e.message!!.contains("--allow-dispatch"))
        }
    }

    @Test
    fun dispatchOkFalseThrowsEvenThoughHttpStatusIs200() = runBlocking {
        // handleDispatch always responds 200; a failed dispatch COMMAND is
        // distinguished by {"ok":false,"error":"..."} in the body, not the
        // status code -- see HttpCommandemApi.dispatch's own comment.
        server.onPath("/api/dispatch") {
            FakeHttpServer.CannedResponse(200, """{"ok":false,"error":"project is required"}""")
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        try {
            api.dispatch(action = "ack", project = "")
            fail("expected an ApiException when ok=false")
        } catch (e: ApiException) {
            assertEquals("project is required", e.message)
            assertNull("ok:false with HTTP 200 is not an HTTP-level failure", e.statusCode)
        }
    }

    @Test
    fun dispatchOkTrueSucceedsSilentlyAndSendsTheProjectInTheBody() = runBlocking {
        var sawBody: String? = null
        server.onPath("/api/dispatch") { request ->
            sawBody = request.body
            FakeHttpServer.CannedResponse(200, """{"ok":true}""")
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        api.dispatch(action = "ack", project = "aurora-api") // must not throw
        assertTrue(sawBody!!.contains("\"action\":\"ack\""))
        assertTrue(sawBody!!.contains("\"project\":\"aurora-api\""))
    }

    @Test
    fun projectDecodesChecksAndEncodesTheNameInTheQuery() = runBlocking {
        var sawQuery: String? = null
        server.onPath("/api/project") { request ->
            sawQuery = request.query
            FakeHttpServer.CannedResponse(
                200,
                """{"name":"aurora api","working_dir":"/w","bucket":"attention","summary":"s",
                     "suggest":"fix it","checks":[{"name":"build","ok":true},{"name":"lint","ok":false}]}""",
            )
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        val detail = api.project("aurora api")
        assertEquals("name=aurora+api", sawQuery)
        assertEquals(2, detail.checks.size)
        assertTrue(detail.checks.first { it.name == "build" }.ok)
        assertFalse(detail.checks.first { it.name == "lint" }.ok)
    }

    // --- Phase 2: chat/approvals/roadmap/pair pure helpers ---------------

    @Test
    fun sessionsUrlEncodesProjectAndProvider() {
        assertEquals("http://h/api/sessions?project=my+project&provider=claude", sessionsUrl("http://h", "my project", "claude"))
    }

    @Test
    fun sessionUrlOmitsPagingParamsWhenAbsentAndIncludesThemWhenGiven() {
        assertEquals(
            "http://h/api/session?project=p&id=s1&provider=claude",
            sessionUrl("http://h", "p", "s1", "claude", before = null, limit = null),
        )
        assertEquals(
            "http://h/api/session?project=p&id=s1&provider=claude&before=10&limit=50",
            sessionUrl("http://h", "p", "s1", "claude", before = 10, limit = 50),
        )
    }

    @Test
    fun chatOptionsUrlOmitsAnAbsentProjectAndIncludesAGivenOne() {
        assertEquals("http://h/api/chat/options", chatOptionsUrl("http://h", null))
        assertEquals("http://h/api/chat/options", chatOptionsUrl("http://h", ""))
        assertEquals("http://h/api/chat/options?project=aurora-api", chatOptionsUrl("http://h", "aurora-api"))
    }

    @Test
    fun chatTurnRequestJsonCarriesEveryField() {
        val json = chatTurnRequestJson(
            project = "aurora-api", agent = "claude", resume = "sess1", message = "hi",
            mode = "default", model = "sonnet", effort = "medium", idempotencyKey = "idem-1",
        )
        assertTrue(json.contains("\"project\":\"aurora-api\""))
        assertTrue(json.contains("\"resume\":\"sess1\""))
        assertTrue(json.contains("\"message\":\"hi\""))
        assertTrue(json.contains("\"idempotency_key\":\"idem-1\""))
    }

    @Test
    fun approvalDecisionRequestJsonOmitsBlankReasonAndScope() {
        val json = approvalDecisionRequestJson(id = "apv1", decision = "allow", reason = "", scope = "")
        assertTrue(json.contains("\"id\":\"apv1\""))
        assertTrue(json.contains("\"decision\":\"allow\""))
        assertFalse(json.contains("\"reason\""))
        assertFalse(json.contains("\"scope\""))
        assertTrue(json.contains("\"source\":\"mobile\""))
    }

    @Test
    fun approvalDecisionRequestJsonIncludesANonBlankReasonAndScope() {
        val json = approvalDecisionRequestJson(id = "apv1", decision = "allow", reason = "looks safe", scope = "project")
        assertTrue(json.contains("\"reason\":\"looks safe\""))
        assertTrue(json.contains("\"scope\":\"project\""))
    }

    // --- Phase 2: real HTTP round-trips -----------------------------------

    @Test
    fun sessionsSendsProviderAndDecodesTheList() = runBlocking {
        var sawQuery: String? = null
        server.onPath("/api/sessions") { request ->
            sawQuery = request.query
            FakeHttpServer.CannedResponse(
                200,
                """{"project":"aurora-api","provider":"claude","sessions":[{"id":"s1","provider":"claude","messages":3}]}""",
            )
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        val response = api.sessions("aurora-api")
        assertEquals("project=aurora-api&provider=claude", sawQuery)
        assertEquals(1, response.sessions.size)
        assertEquals("s1", response.sessions[0].id)
    }

    @Test
    fun sessionMessagesDecodesThePagedTranscript() = runBlocking {
        server.onPath("/api/session") {
            FakeHttpServer.CannedResponse(
                200,
                """{"project":"p","provider":"claude","id":"s1","model":"sonnet","effort":"high",
                     "messages":[{"role":"user","text":"hi"}],"has_more":false}""",
            )
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        val transcript = api.sessionMessages("p", "s1")
        assertEquals(1, transcript.messages.size)
        assertEquals("hi", transcript.messages[0].text)
        assertFalse(transcript.hasMore)
    }

    @Test
    fun chatOptionsDecodesTheCatalog() = runBlocking {
        server.onPath("/api/chat/options") {
            FakeHttpServer.CannedResponse(
                200,
                """{"providers":[{"id":"claude","label":"Claude","models":["default"],"efforts":["default"],
                     "default_model":"default","default_effort":"default","is_default":true}]}""",
            )
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        val options = api.chatOptions()
        assertEquals(1, options.providers.size)
        assertTrue(options.providers[0].isDefault)
    }

    @Test
    fun approvalsDecodesTheList() = runBlocking {
        server.onPath("/api/approvals") {
            FakeHttpServer.CannedResponse(
                200,
                """{"approvals":[{"id":"a1","project":"p","tool":"Bash","preview":"ls","created_at":"2026-10-14T00:00:00Z"}],"count":1}""",
            )
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        val response = api.approvals()
        assertEquals(1, response.count)
        assertEquals("a1", response.approvals[0].id)
    }

    @Test
    fun approvalDecisionThrowsWhenOkIsFalse() = runBlocking {
        server.onPath("/api/approvals/decision") {
            FakeHttpServer.CannedResponse(200, """{"ok":false,"id":"a1","decision":"allow"}""")
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        try {
            api.approvalDecision("a1", "allow")
            fail("expected an ApiException when ok=false")
        } catch (e: ApiException) {
            assertTrue(e.message!!.contains("not accepted"))
        }
    }

    @Test
    fun approvalDecisionSucceedsSilentlyWhenOkIsTrue() = runBlocking {
        var sawBody: String? = null
        server.onPath("/api/approvals/decision") { request ->
            sawBody = request.body
            FakeHttpServer.CannedResponse(200, """{"ok":true,"id":"a1","decision":"deny"}""")
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        api.approvalDecision("a1", "deny") // must not throw
        assertTrue(sawBody!!.contains("\"decision\":\"deny\""))
    }

    @Test
    fun roadmapDecodesTheResponse() = runBlocking {
        server.onPath("/api/roadmap") {
            FakeHttpServer.CannedResponse(
                200,
                """{"active":1,"missions_done":2,"missions_total":5,
                     "projects":[{"project":"p","missions_done":2,"missions_total":5}],
                     "missions":[],"campaigns":[]}""",
            )
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        val roadmap = api.roadmap()
        assertEquals(1, roadmap.active)
        assertEquals(1, roadmap.projects.size)
    }

    @Test
    fun pairDevicesDecodesTheRoster() = runBlocking {
        server.onPath("/api/pair/devices") {
            FakeHttpServer.CannedResponse(
                200,
                """{"schema_version":1,"devices":[{"name":"Phone","created":"2026-10-14T00:00:00Z","scope":"read"}]}""",
            )
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        val response = api.pairDevices()
        assertEquals(1, response.devices.size)
        assertEquals("Phone", response.devices[0].name)
    }

    @Test
    fun sendChatTurnInvokesOnEventForEachNdjsonLineInOrder() = runBlocking {
        var sawBody: String? = null
        server.onPath("/api/chat") { request ->
            sawBody = request.body
            FakeHttpServer.CannedResponse(
                200,
                listOf(
                    """{"event":"delta","ts":"2026-10-14T00:00:00Z","text":"Hel"}""",
                    """{"event":"delta","ts":"2026-10-14T00:00:01Z","text":"lo"}""",
                    """{"event":"result","ts":"2026-10-14T00:00:02Z","session_id":"sess_new"}""",
                ).joinToString("\n"),
            )
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        val seen = mutableListOf<ChatEvent>()
        api.sendChatTurn(
            project = "p", resume = "", message = "hi", idempotencyKey = "idem-1",
            onEvent = { seen.add(it) },
        )
        assertEquals(3, seen.size)
        assertEquals("delta", seen[0].event)
        assertEquals("Hel", seen[0].text)
        assertEquals("result", seen[2].event)
        assertEquals("sess_new", seen[2].sessionID)
        assertTrue(sawBody!!.contains("\"idempotency_key\":\"idem-1\""))
        assertTrue(sawBody!!.contains("\"resume\":\"\""))
    }

    @Test
    fun sendChatTurnThrowsBeforeAnyEventOnANon200Response() = runBlocking {
        server.onPath("/api/chat") { FakeHttpServer.CannedResponse(403, """{"error":"dispatch is disabled"}""") }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        var eventCount = 0
        try {
            api.sendChatTurn(project = "p", resume = "", message = "hi", idempotencyKey = "idem-1", onEvent = { eventCount++ })
            fail("expected an ApiException on 403")
        } catch (e: ApiException) {
            assertEquals(403, e.statusCode)
        }
        assertEquals(0, eventCount)
    }

    @Test
    fun chatDecisionPostsTheKeyConfirmIdDecisionAndRememberScope() = runBlocking {
        var seen: FakeHttpServer.RecordedRequest? = null
        server.onPath("/api/chat/decision") { request ->
            seen = request
            FakeHttpServer.CannedResponse(200, """{"ok":true}""")
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        api.chatDecision(key = "idem-1", confirmId = "c-1", decision = "allow", scope = "project")
        assertEquals("POST", seen!!.method)
        val body = seen!!.body
        assertTrue(body, body.contains("\"key\":\"idem-1\""))
        assertTrue(body, body.contains("\"confirm_id\":\"c-1\""))
        assertTrue(body, body.contains("\"decision\":\"allow\""))
        assertTrue(body, body.contains("\"scope\":\"project\""))
        assertTrue(body, body.contains("\"source\":\"mobile\""))
    }

    @Test
    fun aOneTimeDenyOmitsTheScopeAndAServerRefusalSurfaces() = runBlocking {
        var body = ""
        server.onPath("/api/chat/decision") { request ->
            body = request.body
            FakeHttpServer.CannedResponse(404, """{"error":"no pending approval turn for that key"}""")
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        try {
            api.chatDecision(key = "idem-1", confirmId = "c-1", decision = "deny")
            fail("expected an ApiException on 404")
        } catch (e: ApiException) {
            assertEquals(404, e.statusCode)
            assertTrue(e.message.orEmpty(), e.message.orEmpty().contains("no pending approval turn"))
        }
        assertFalse(body, body.contains("\"scope\":\"project\""))
        assertFalse(body, body.contains("\"scope\":\"global\""))
    }

    @Test
    fun anApprovingTurnOptsInWithApproveAndTheSameKey() = runBlocking {
        var sawBody = ""
        server.onPath("/api/chat") { request ->
            sawBody = request.body
            FakeHttpServer.CannedResponse(200, """{"event":"result","ts":"2026-10-14T00:00:02Z"}""")
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        api.sendChatTurn(
            project = "p", resume = "", message = "hi", idempotencyKey = "idem-9",
            mode = "default", approve = true, onEvent = {},
        )
        assertTrue(sawBody, sawBody.contains("\"approve\":true"))
        assertTrue(sawBody, sawBody.contains("\"idempotency_key\":\"idem-9\""))
    }

    @Test
    fun chatSteerPostsKeyIdAndPlainText() = runBlocking {
        var seen: FakeHttpServer.RecordedRequest? = null
        server.onPath("/api/chat/steer") { request ->
            seen = request
            FakeHttpServer.CannedResponse(202, """{"status":"submitted","id":"s-1"}""")
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        api.chatSteer(key = "idem-1", id = "s-1", text = "use the other branch")
        assertEquals("POST", seen!!.method)
        val body = seen!!.body
        assertTrue(body, body.contains("\"key\":\"idem-1\""))
        assertTrue(body, body.contains("\"id\":\"s-1\""))
        assertTrue(body, body.contains("\"text\":\"use the other branch\""))
    }

    @Test
    fun aRefusedSteerSurfacesTheServersReason() = runBlocking {
        server.onPath("/api/chat/steer") {
            FakeHttpServer.CannedResponse(409, """{"error":"the turn is not accepting corrections"}""")
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        try {
            api.chatSteer(key = "idem-1", id = "s-1", text = "stop")
            fail("expected an ApiException on 409")
        } catch (e: ApiException) {
            assertEquals(409, e.statusCode)
            assertTrue(e.message.orEmpty(), e.message.orEmpty().contains("not accepting corrections"))
        }
    }

    @Test
    fun aSteeringTurnOptsInWithSteering() = runBlocking {
        var sawBody = ""
        server.onPath("/api/chat") { request ->
            sawBody = request.body
            FakeHttpServer.CannedResponse(200, """{"event":"result","ts":"2026-10-14T00:00:02Z"}""")
        }
        val api = HttpCommandemApi(Connection(baseUrl = baseUrl, token = "t"))
        api.sendChatTurn(project = "p", resume = "", message = "hi", idempotencyKey = "idem-9", steering = true, onEvent = {})
        assertTrue(sawBody, sawBody.contains("\"steering\":true"))
    }
}
