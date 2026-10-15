package app.commandem.android.data

import java.util.Collections
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/** Every authority case crosses the real HttpURLConnection path. A permissive
 * fake mutation endpoint makes a missing local gate observable as an actual
 * POST, while the dispatch-scoped opposite proves the fixture can accept one. */
@RunWith(Parameterized::class)
class MutationScopeApiTest(private val operation: String, private val authority: String) {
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
    fun actualMutationHonorsTheCallingCredentialsCurrentAuthority() = runBlocking {
        val healthCalls = AtomicInteger()
        val healthMethods = Collections.synchronizedList(mutableListOf<String>())
        val posts = Collections.synchronizedList(mutableListOf<FakeHttpServer.RecordedRequest>())
        val advertised = AtomicReference(if (authority == "revoked") "eligible" else authority)
        server.onPath("/api/health") { request ->
            healthCalls.incrementAndGet()
            healthMethods.add(request.method)
            val policy = advertised.get()
            when (policy) {
                "unavailable" -> FakeHttpServer.CannedResponse(503, """{"error":"synthetic capability unavailable"}""")
                "malformed" -> FakeHttpServer.CannedResponse(200, "not-json")
                else -> FakeHttpServer.CannedResponse(200, healthBody(policy))
            }
        }
        val path = when (operation) {
            "kill", "enqueue" -> "/api/dispatch"
            "approval" -> "/api/approvals/decision"
            "chat" -> "/api/chat"
            else -> error("unknown fixture operation")
        }
        val serverReason = "synthetic authority was revoked after the capability probe"
        server.onPath(path) { request ->
            posts.add(request)
            if (authority == "post-forbidden") {
                FakeHttpServer.CannedResponse(403, """{"error":"$serverReason"}""")
            } else {
                FakeHttpServer.CannedResponse(200, when (operation) {
                    "approval" -> """{"ok":true,"id":"fixture-approval","decision":"allow"}"""
                    "chat" -> """{"event":"result","ts":"2026-10-15T12:00:00Z","session_id":"fixture-session"}""" + "\n"
                    else -> """{"ok":true}"""
                })
            }
        }
        val api = HttpCommandemApi(Connection(baseUrl = "http://127.0.0.1:${server.port}", token = "fixture-token"))
        var events = 0
        suspend fun mutate() {
            when (operation) {
                "kill" -> api.dispatch("kill", flags = mapOf("run" to "fixture-run"))
                "enqueue" -> api.dispatch("enqueue", "fixture-project", mapOf("task" to "fixture task"))
                "approval" -> api.approvalDecision("fixture-approval", "allow")
                "chat" -> api.sendChatTurn("fixture-project", "", "fixture message", "fixture-idempotency", onEvent = { events++ })
            }
        }
        if (authority == "revoked") {
            mutate()
            assertEquals("eligible opposite did not reach the endpoint", 1, posts.size)
            advertised.set("read")
        }
        val failure = try {
            mutate()
            null
        } catch (error: ApiException) {
            error
        }
        println("capability control $operation/$authority: health=${healthCalls.get()} posts=${posts.size} events=$events")
        when (authority) {
            "eligible" -> {
                assertEquals("eligible mutation must not fail", null, failure)
                assertEquals("eligible mutation must issue exactly one POST", 1, posts.size)
                assertEquals(if (operation == "chat") 1 else 0, events)
            }
            "post-forbidden" -> {
                assertNotNull("server denial must remain an error", failure)
                assertEquals(403, failure!!.statusCode)
                assertEquals("server's actual 403 reason changed", serverReason, failure.message)
                assertEquals(1, posts.size)
                assertEquals(0, events)
            }
            else -> {
                val expectedPosts = if (authority == "revoked") 1 else 0
                assertEquals("$operation posted under $authority authority; health probes=${healthCalls.get()}", expectedPosts, posts.size)
                assertNotNull("a local refusal must explain why the mutation was not sent", failure)
                assertTrue("local refusal omitted its reason", !failure!!.message.isNullOrBlank())
                assertEquals(if (authority == "revoked" && operation == "chat") 1 else 0, events)
            }
        }
        // The permissive opposite must already pass on a client missing the
        // local gate. Denied/revoked controls require a current probe, and
        // every case records its exact probe/POST counts for GREEN grading.
        if (authority != "eligible" && authority != "post-forbidden") {
            assertEquals("each mutation attempt must fetch current calling-device authority", if (authority == "revoked") 2 else 1, healthCalls.get())
        }
        assertTrue("capability probe must be read-only", healthMethods.all { it == "GET" })
        for (request in posts) {
            assertEquals("POST", request.method)
            assertEquals("Bearer fixture-token", request.authorization)
            val body = Json.parseToJsonElement(request.body).jsonObject
            when (operation) {
                "kill" -> {
                    assertEquals("kill", body["action"]!!.jsonPrimitive.content)
                    assertEquals("fixture-run", body["flags"]!!.jsonObject["run"]!!.jsonPrimitive.content)
                }
                "enqueue" -> {
                    assertEquals("enqueue", body["action"]!!.jsonPrimitive.content)
                    assertEquals("fixture task", body["flags"]!!.jsonObject["task"]!!.jsonPrimitive.content)
                }
                "approval" -> {
                    assertEquals("fixture-approval", body["id"]!!.jsonPrimitive.content)
                    assertEquals("allow", body["decision"]!!.jsonPrimitive.content)
                }
                "chat" -> {
                    assertEquals("fixture message", body["message"]!!.jsonPrimitive.content)
                    assertEquals("fixture-idempotency", body["idempotency_key"]!!.jsonPrimitive.content)
                }
            }
        }
    }

    private fun healthBody(policy: String): String {
        val scope = when (policy) {
            "read" -> ",\"device_scope\":\"read\""
            "missing-scope" -> ""
            "blank-scope" -> ",\"device_scope\":\"\""
            "unknown-scope" -> ",\"device_scope\":\"future-scope\""
            else -> ",\"device_scope\":\"dispatch\""
        }
        val allow = when (policy) {
            "disabled-server" -> ",\"allow_dispatch\":false"
            "missing-server" -> ""
            else -> ",\"allow_dispatch\":true"
        }
        return """{"ok":true,"app":"commandem","version":"fixture","now":"2026-10-15T12:00:00Z","claude_auth":{"configured":false,"kind":"none","age_days":0,"stale":false,"threshold_days":30}$scope$allow}"""
    }

    companion object {
        @JvmStatic
        @Parameterized.Parameters(name = "{0}-{1}")
        fun cases(): List<Array<String>> = listOf("kill", "enqueue", "approval", "chat").flatMap { operation ->
            listOf("read", "missing-scope", "blank-scope", "unknown-scope", "disabled-server", "missing-server", "unavailable", "malformed", "eligible", "post-forbidden", "revoked").map { authority ->
                arrayOf(operation, authority)
            }
        }
    }
}
