package app.commandem.android.data

import java.util.Collections
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/** A tolerant display decoder cannot establish that the requested approval
 * decision was accepted. Every case delivers a real synthetic HTTP200 response
 * after an eligible health probe, including exact allow/deny opposites. */
@RunWith(Parameterized::class)
class ApprovalResponseAdmissionTest(
    private val caseName: String,
    private val requestedDecision: String,
    private val responseBody: String,
    private val accepted: Boolean,
) {
    private lateinit var server: FakeHttpServer

    @Before
    fun startServer() {
        server = FakeHttpServer()
    }

    @After
    fun stopServer() {
        server.stop()
    }

    @Test
    fun approvalSuccessMustIdentifyTheRequestedDecision() = runBlocking {
        val requests = Collections.synchronizedList(mutableListOf<FakeHttpServer.RecordedRequest>())
        server.onPath("/api/health") { request ->
            requests.add(request)
            FakeHttpServer.CannedResponse(
                200,
                """{"ok":true,"app":"commandem","version":"fixture","now":"2026-10-15T12:00:00Z","allow_dispatch":true,"device_scope":"dispatch","claude_auth":{"configured":false,"kind":"none","age_days":0,"stale":false,"threshold_days":30}}""",
            )
        }
        server.onPath("/api/approvals/decision") { request ->
            requests.add(request)
            FakeHttpServer.CannedResponse(200, responseBody)
        }
        val api = HttpCommandemApi(Connection("http://127.0.0.1:${server.port}", "synthetic-approval-token"))
        val failure = try {
            api.approvalDecision("requested-approval", requestedDecision)
            null
        } catch (error: ApiException) {
            error
        }
        println("approval-response control $caseName: requests=${requests.size} accepted=${failure == null}")
        assertEquals("the exact eligible-probe and mutation path was not delivered", 2, requests.size)
        assertEquals("GET", requests[0].method)
        assertEquals("/api/health", requests[0].path)
        assertEquals("POST", requests[1].method)
        assertEquals("/api/approvals/decision", requests[1].path)
        for (request in requests) {
            assertEquals("Bearer synthetic-approval-token", request.authorization)
        }
        val body = Json.parseToJsonElement(requests[1].body).jsonObject
        assertEquals("requested-approval", body["id"]!!.jsonPrimitive.content)
        assertEquals(requestedDecision, body["decision"]!!.jsonPrimitive.content)
        if (accepted) {
            assertNull("exact approval response must succeed", failure)
        } else {
            assertNotNull("incomplete or mismatched approval receipt was accepted: $caseName", failure)
            assertTrue("invalid approval response omitted an explanation", !failure!!.message.isNullOrBlank())
            assertNull("a malformed HTTP200 receipt is not a server HTTP rejection", failure.statusCode)
        }
    }

    companion object {
        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun cases(): List<Array<Any>> = listOf(
            arrayOf<Any>("missing-both", "allow", """{"ok":true}""", false),
            arrayOf<Any>("null-both", "allow", """{"ok":true,"id":null,"decision":null}""", false),
            arrayOf<Any>("missing-id", "allow", """{"ok":true,"decision":"allow"}""", false),
            arrayOf<Any>("missing-decision", "allow", """{"ok":true,"id":"requested-approval"}""", false),
            arrayOf<Any>("null-id", "allow", """{"ok":true,"id":null,"decision":"allow"}""", false),
            arrayOf<Any>("null-decision", "allow", """{"ok":true,"id":"requested-approval","decision":null}""", false),
            arrayOf<Any>("wrong-id", "allow", """{"ok":true,"id":"another-approval","decision":"allow"}""", false),
            arrayOf<Any>("wrong-decision", "allow", """{"ok":true,"id":"requested-approval","decision":"deny"}""", false),
            arrayOf<Any>("blank-id", "allow", """{"ok":true,"id":"","decision":"allow"}""", false),
            arrayOf<Any>("blank-decision", "allow", """{"ok":true,"id":"requested-approval","decision":""}""", false),
            arrayOf<Any>("matching-allow", "allow", """{"ok":true,"id":"requested-approval","decision":"allow"}""", true),
            arrayOf<Any>("matching-deny", "deny", """{"ok":true,"id":"requested-approval","decision":"deny"}""", true),
        )
    }
}
