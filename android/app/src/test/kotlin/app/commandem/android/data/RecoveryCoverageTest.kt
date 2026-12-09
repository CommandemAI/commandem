package app.commandem.android.data

import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.ServerSocket
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Recovery coverage (task t-4b87e364, Mission m-10ee9e67): a paired restart or
 * reconnect after a 503 or a dropped connection, and a denied (403) mutation,
 * proven through the real [HttpCommandemApi] against a real local server. Each
 * has a planted-bad control that proves the check can go red: a reader that
 * swallows failures, and a mutation helper that reports success on a 403.
 */
class RecoveryCoverageTest {
    private val statusBody = """{"attention":[],"active":[],"idle":[],"ts":"2026-12-03T00:00:00Z","refresh_ms":3000}"""
    private val healthBody =
        """{"ok":true,"app":"commandem","version":"fixture","now":"2026-12-03T00:00:00Z","allow_dispatch":true,"device_scope":"dispatch","claude_auth":{"configured":false,"kind":"none","age_days":0,"stale":false,"threshold_days":30}}"""

    private var server: FakeHttpServer? = null

    @After
    fun stop() {
        server?.stop()
    }

    private fun serverOn(port: Int = 0): FakeHttpServer {
        val s = FakeHttpServer {
            ServerSocket().apply {
                reuseAddress = true
                bind(InetSocketAddress(InetAddress.getByName("127.0.0.1"), port))
            }
        }
        server = s
        return s
    }

    private sealed class Outcome {
        object Data : Outcome()
        data class Failed(val statusCode: Int?) : Outcome()
    }

    /** What a screen sees from one read. */
    private suspend fun <T> read(call: suspend () -> T): Outcome =
        try {
            call(); Outcome.Data
        } catch (e: ApiException) {
            Outcome.Failed(e.statusCode)
        } catch (e: java.io.IOException) {
            Outcome.Failed(null)
        }

    /** Planted bad: swallows every failure and reports data. */
    private suspend fun <T> swallowingRead(call: suspend () -> T): Outcome {
        runCatching { call() }
        return Outcome.Data
    }

    /** ok, 503, a dropped connection (server gone), then a restart on the same port. */
    private suspend fun restartScenario(reader: suspend (suspend () -> Any) -> Outcome): List<String> {
        val problems = mutableListOf<String>()
        val auth = mutableListOf<String?>()
        var s = serverOn()
        val port = s.port
        val token = "paired-token-123"
        val api = HttpCommandemApi(Connection(baseUrl = "http://127.0.0.1:$port", token = token))

        s.onPath("/api/status") { r -> auth += r.authorization; FakeHttpServer.CannedResponse(200, statusBody) }
        if (reader { api.status() } != Outcome.Data) problems += "first read failed"

        s.onPath("/api/status") { r -> auth += r.authorization; FakeHttpServer.CannedResponse(503, """{"error":"starting"}""") }
        if (reader { api.status() } == Outcome.Data) problems += "a 503 was reported as data"

        s.stop()
        if (reader { api.status() } == Outcome.Data) problems += "a dropped connection was reported as data"

        s = serverOn(port)
        s.onPath("/api/status") { r -> auth += r.authorization; FakeHttpServer.CannedResponse(200, statusBody) }
        if (reader { api.status() } != Outcome.Data) problems += "the restart did not recover"

        // Every request that reached a server carried the one paired token.
        if (auth.isEmpty() || auth.any { it != "Bearer $token" }) problems += "the token changed across the restart: $auth"
        return problems
    }

    @Test
    fun restartAfter503AndADroppedConnectionRecoversWithTheSameToken() = runBlocking {
        assertEquals(emptyList<String>(), restartScenario { call -> read { call() } })
    }

    @Test
    fun a503IsAStatusErrorNotAnEmptyResult() = runBlocking {
        val s = serverOn()
        s.onPath("/api/status") { FakeHttpServer.CannedResponse(503, "{}") }
        val api = HttpCommandemApi(Connection(baseUrl = "http://127.0.0.1:${s.port}", token = "t"))
        assertEquals(Outcome.Failed(503), read { api.status() })
    }

    /** Planted-bad control: a reader that swallows failures is caught by the scenario. */
    @Test
    fun controlASwallowingReaderFailsTheRestartScenario() = runBlocking {
        val problems = restartScenario { call -> swallowingRead { call() } }
        assertTrue(problems.toString(), problems.contains("a 503 was reported as data"))
        assertTrue(problems.toString(), problems.contains("a dropped connection was reported as data"))
    }

    // --- denied mutation ---------------------------------------------------

    /** True only when the mutation threw a 403: it must never return normally. */
    private suspend fun wasDenied(call: suspend () -> Unit): Boolean =
        try {
            call(); false
        } catch (e: ApiException) {
            e.statusCode == 403
        }

    private fun deniedServer(): FakeHttpServer {
        val s = serverOn()
        s.onPath("/api/health") { FakeHttpServer.CannedResponse(200, healthBody) }
        s.onPath("/api/dispatch") { FakeHttpServer.CannedResponse(403, """{"error":"this paired device is read-only"}""") }
        s.onPath("/api/approvals/decision") { FakeHttpServer.CannedResponse(403, """{"error":"this paired device is read-only"}""") }
        s.onPath("/api/status") { FakeHttpServer.CannedResponse(200, statusBody) }
        return s
    }

    @Test
    fun a403OnDispatchAndOnAnApprovalDecisionIsAnErrorNeverASuccess() = runBlocking {
        val s = deniedServer()
        val api = HttpCommandemApi(Connection(baseUrl = "http://127.0.0.1:${s.port}", token = "t"))
        assertTrue("dispatch must throw a 403", wasDenied { api.dispatch(action = "ack", project = "aurora") })
        assertTrue("an approval decision must throw a 403", wasDenied { api.approvalDecision("a1", "allow") })
    }

    @Test
    fun a403KeepsTheServersWordsAndIsNotASignOut() = runBlocking {
        val s = deniedServer()
        val api = HttpCommandemApi(Connection(baseUrl = "http://127.0.0.1:${s.port}", token = "t"))
        try {
            api.dispatch(action = "ack", project = "aurora")
            throw AssertionError("expected a 403")
        } catch (e: ApiException) {
            assertEquals(403, e.statusCode)
            assertTrue(e.message!!.contains("read-only"))
            assertFalse("a 403 must not read as an invalid token", e.message!!.contains("Sign in again"))
        }
    }

    @Test
    fun afterA403TheDeviceStillReadsWithTheSameToken() = runBlocking {
        var sawAuth: String? = null
        val s = deniedServer()
        s.onPath("/api/status") { r -> sawAuth = r.authorization; FakeHttpServer.CannedResponse(200, statusBody) }
        val api = HttpCommandemApi(Connection(baseUrl = "http://127.0.0.1:${s.port}", token = "paired-token-123"))
        wasDenied { api.dispatch(action = "ack", project = "aurora") }
        assertEquals(Outcome.Data, read { api.status() })
        assertEquals("Bearer paired-token-123", sawAuth)
    }

    /** Planted-bad control: a mutation that returns normally (a false success) is not "denied". */
    @Test
    fun controlAFalseSuccessIsNotCountedAsDenied() = runBlocking {
        assertFalse(wasDenied { /* swallows the 403 and returns */ })
        assertNotNull(Outcome.Data)
        assertNull(null as Int?)
    }
}
