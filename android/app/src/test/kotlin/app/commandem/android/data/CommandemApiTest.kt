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
}
