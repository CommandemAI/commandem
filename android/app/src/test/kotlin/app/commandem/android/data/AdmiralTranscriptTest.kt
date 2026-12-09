package app.commandem.android.data

import java.util.Collections
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/**
 * Reading the Admiral's replies. GET /api/admiral names the project whose
 * chat thread holds the Admiral session (`project`) and its `session_id`;
 * the transcript is read through the ordinary session route.
 */
class AdmiralTranscriptTest {
    private lateinit var server: FakeHttpServer
    private val requests = Collections.synchronizedList(mutableListOf<FakeHttpServer.RecordedRequest>())

    @Before
    fun start() {
        server = FakeHttpServer()
    }

    @After
    fun stop() = server.stop()

    private fun api() = HttpCommandemApi(Connection("http://127.0.0.1:${server.port}", "synthetic-admiral-token"))

    private fun serve(path: String, status: Int, body: String) {
        server.onPath(path) { request ->
            requests.add(request)
            FakeHttpServer.CannedResponse(status, body)
        }
    }

    @Test
    fun theLaneCarriesTheProjectOfTheAdmiralThread() {
        serve("/api/admiral", 200, """{"schema_version":1,"registered":true,"project":"Fixture","session_id":"sess-1","live":true,"busy":false}""")
        val lane = runBlocking { api().admiral() }
        assertEquals("Fixture", lane.project)
        assertEquals("sess-1", lane.sessionId)
    }

    @Test
    fun anOlderServerWithoutProjectDecodesToNull() {
        serve("/api/admiral", 200, """{"schema_version":1,"registered":true,"session_id":"sess-1","live":true,"busy":false}""")
        assertNull(runBlocking { api().admiral() }.project)
    }

    @Test
    fun theTranscriptIsReadFromThatProjectsSessionRoute() {
        serve(
            "/api/session", 200,
            """{"project":"Fixture","provider":"claude","id":"sess-1","messages":[{"role":"user","text":"status?"},{"role":"assistant","text":"All lanes are green."}],"has_more":false}""",
        )
        val lane = app.commandem.android.model.AdmiralLane(true, true, false, "sess-1", "Fixture")
        val messages = runBlocking { api().admiralTranscript(lane) }
        assertEquals(listOf("status?", "All lanes are green."), messages.map { it.text })
        val request = requests.single { it.path == "/api/session" }
        assertEquals("GET", request.method)
        assertTrue(request.query.orEmpty().contains("project=Fixture"))
        assertTrue(request.query.orEmpty().contains("id=sess-1"))
        assertEquals("Bearer synthetic-admiral-token", request.authorization)
    }

    @Test
    fun withoutAProjectOrSessionNothingIsRequested() {
        serve("/api/session", 200, """{"messages":[{"role":"user","text":"x"}]}""")
        val noProject = app.commandem.android.model.AdmiralLane(true, true, false, "sess-1", null)
        val noSession = app.commandem.android.model.AdmiralLane(true, true, false, null, "Fixture")
        assertTrue(runBlocking { api().admiralTranscript(noProject) }.isEmpty())
        assertTrue(runBlocking { api().admiralTranscript(noSession) }.isEmpty())
        assertTrue(requests.none { it.path == "/api/session" })
    }

    @Test
    fun aFailedTranscriptReadShowsPlainWordsNotTheCrashBody() {
        serve("/api/session", 500, "panic: runtime error goroutine 9 /Users/someone/x.go:3")
        val lane = app.commandem.android.model.AdmiralLane(true, true, false, "sess-1", "Fixture")
        val error = try {
            runBlocking { api().admiralTranscript(lane) }
            null
        } catch (e: ApiException) {
            e
        }
        assertNotNull(error)
        val text = error!!.message.orEmpty()
        assertTrue(text.isNotBlank() && !text.contains("panic") && !text.contains("/Users/"))
    }
}
