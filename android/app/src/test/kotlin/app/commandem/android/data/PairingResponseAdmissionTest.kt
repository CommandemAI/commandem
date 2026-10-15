package app.commandem.android.data

import java.util.Collections
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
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

/** Pairing is the unauthenticated code exchange. Invalid success payloads must
 * fail in the actual HTTP function before Setup receives a credential to save. */
@RunWith(Parameterized::class)
class PairingResponseAdmissionTest(private val tokenCase: String) {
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
    fun incompleteSuccessCannotReturnACredentialWhileValidOpaqueTokenSurvivesExactly() = runBlocking {
        val opaque = "opaque-fixture+/=:.token"
        val requests = Collections.synchronizedList(mutableListOf<FakeHttpServer.RecordedRequest>())
        server.onPath("/api/pair") { request ->
            requests.add(request)
            val response = buildJsonObject {
                put("name", JsonPrimitive("Example phone"))
                put("scope", JsonPrimitive("read"))
                put("allow_dispatch", JsonPrimitive(true))
                when (tokenCase) {
                    "missing" -> Unit
                    "null" -> put("token", JsonNull)
                    "empty" -> put("token", JsonPrimitive(""))
                    "whitespace" -> put("token", JsonPrimitive(" \t\n "))
                    "valid" -> put("token", JsonPrimitive(opaque))
                    else -> error("unknown fixture token case")
                }
            }
            FakeHttpServer.CannedResponse(200, response.toString())
        }
        var credentialReturned = false
        var returnedToken: String? = null
        val failure = try {
            val result = pairDevice("http://127.0.0.1:${server.port}", "fixture-code", "Example phone")
            credentialReturned = true
            returnedToken = result.token
            null
        } catch (error: ApiException) {
            error
        }
        println("pair response $tokenCase: requests=${requests.size} credential_returned=$credentialReturned")
        assertEquals("fixture must reach the real pairing HTTP path", 1, requests.size)
        val request = requests.single()
        assertEquals("POST", request.method)
        assertNull("code exchange must not attach a bearer credential", request.authorization)
        val body = Json.parseToJsonElement(request.body).jsonObject
        assertEquals("fixture-code", body["code"]!!.jsonPrimitive.content)
        assertEquals("Example phone", body["name"]!!.jsonPrimitive.content)
        if (tokenCase == "valid") {
            assertNull("valid opposite must be admitted", failure)
            assertTrue(credentialReturned)
            assertEquals("opaque credential bytes were rewritten", opaque, returnedToken)
        } else {
            assertEquals("HTTP200 with $tokenCase token returned a credential that Setup could save", false, credentialReturned)
            assertNotNull("incomplete pairing must return an explanatory API error", failure)
            assertTrue(!failure!!.message.isNullOrBlank())
            assertNull(returnedToken)
        }
    }

    companion object {
        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun cases(): List<Array<String>> = listOf("missing", "null", "empty", "whitespace", "valid").map { arrayOf(it) }
    }
}
