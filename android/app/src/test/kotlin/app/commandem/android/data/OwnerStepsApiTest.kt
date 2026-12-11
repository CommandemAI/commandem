package app.commandem.android.data

import java.util.Collections
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/**
 * Owner steps and the Admiral over the paired-server routes (Mission
 * m-5ff993a5). Wire shapes follow cmd/commandem/web_steps.go and
 * web_admiral.go; every case runs a real HTTP round trip against the fake
 * server, after the eligible health probe the mutating calls require.
 */
class OwnerStepsApiTest {
    private lateinit var server: FakeHttpServer
    private val requests = Collections.synchronizedList(mutableListOf<FakeHttpServer.RecordedRequest>())

    @Before
    fun start() {
        server = FakeHttpServer()
        server.onPath("/api/health") { request ->
            requests.add(request)
            FakeHttpServer.CannedResponse(
                200,
                """{"ok":true,"app":"commandem","version":"fixture","now":"2026-12-04T12:00:00Z","allow_dispatch":true,"device_scope":"dispatch"}""",
            )
        }
    }

    @After
    fun stop() = server.stop()

    private fun api() = HttpCommandemApi(Connection("http://127.0.0.1:${server.port}", "synthetic-steps-token"))

    private fun serve(path: String, status: Int, body: String) {
        server.onPath(path) { request ->
            requests.add(request)
            FakeHttpServer.CannedResponse(status, body)
        }
    }

    private fun failure(block: suspend () -> Unit): ApiException? = try {
        runBlocking { block() }
        null
    } catch (e: ApiException) {
        e
    }

    private val stepsBody = """
        {"count":2,"awaiting":1,"next_id":"t-1111",
         "steps":[
          {"id":"t-1111","project":"Fixture","task_id":"t-1111","mission_id":"m-1","mission_title":"Fixture mission",
           "title":"Pick a tier","note":"Which tier?\n\n```options\nFast\nCareful\n```","options":["Fast","Careful"],
           "options_hash":"abc123","kind":"decision","status":"ask","age":"2h","asked_by":"claude"},
          {"id":"t-2222","project":"Fixture","task_id":"t-2222","mission_id":"m-1","title":"Sign in to the store",
           "options":[],"options_hash":"e3b0","kind":"task","status":"ask","future_field":true}
         ]}
    """.trimIndent()

    @Test
    fun decodesTheStepsList() {
        serve("/api/steps", 200, stepsBody)
        val response = runBlocking { api().ownerSteps() }
        assertEquals(2, response.count)
        assertEquals(1, response.awaiting)
        assertEquals("t-1111", response.nextId)
        val first = response.steps[0]
        assertEquals("Pick a tier", first.title)
        assertEquals("Fixture", first.project)
        assertEquals("Fixture mission", first.missionTitle)
        assertEquals(listOf("Fast", "Careful"), first.options)
        assertEquals("abc123", first.optionsHash)
        assertEquals("decision", first.kind)
        assertEquals("2h", first.age)
        val second = response.steps[1]
        assertEquals("task", second.kind)
        assertTrue(second.options.isEmpty())
        assertNull(second.missionTitle)
        assertEquals("GET", requests.last { it.path == "/api/steps" }.method)
    }

    @Test
    fun aMalformedStepRowIsDroppedNotFatal() {
        serve("/api/steps", 200, """{"count":2,"awaiting":2,"steps":[{"id":7},{"id":"t-9","title":"Keep me","kind":"task","options":[]}]}""")
        val response = runBlocking { api().ownerSteps() }
        assertEquals(listOf("t-9"), response.steps.map { it.id })
    }

    @Test
    fun chipsComeFromTheNoteBlockAndKeepTheServerIndexes() {
        val step = OwnerStepsDecoder.decode(stepsBody).steps[0]
        val chips = OwnerStepChoice.chips(step)
        assertNotNull(chips)
        assertFalse(chips!!.multi)
        assertEquals(listOf("Fast", "Careful"), chips.options)
        assertEquals("the prose above the block, without the machine block", "Which tier?", OwnerStepChoice.prose(step))
    }

    @Test
    fun multiBlockIsFlaggedAndTaskStepsHaveNoChips() {
        val multi = OwnerStepsDecoder.decode(
            """{"steps":[{"id":"t-3","title":"x","kind":"decision","note":"Pick\n```options-multi\nA\nB\n```","options":["A","B"],"options_hash":"h"}]}""",
        ).steps[0]
        assertTrue(OwnerStepChoice.chips(multi)!!.multi)
        val task = OwnerStepsDecoder.decode(stepsBody).steps[1]
        assertNull(OwnerStepChoice.chips(task))
    }

    @Test
    fun chipsFallBackToTheServerOptionsWhenTheNoteHasNoBlock() {
        val step = OwnerStepsDecoder.decode(
            """{"steps":[{"id":"t-4","title":"x","kind":"decision","note":"plain","options":["Yes","No"],"options_hash":"h"}]}""",
        ).steps[0]
        assertEquals(listOf("Yes", "No"), OwnerStepChoice.chips(step)!!.options)
    }

    @Test
    fun answerPostsIndexAndHashNeverText() {
        serve("/api/steps/answer", 200, """{"ok":true,"id":"t-1111","recorded":true,"closed":true,"relay":"delivered"}""")
        val result = runBlocking { api().answerOwnerStep("t-1111", 2, "abc123") }
        assertTrue(result.closed)
        assertEquals("delivered", result.relay)
        val post = requests.last { it.path == "/api/steps/answer" }
        assertEquals("POST", post.method)
        assertEquals("Bearer synthetic-steps-token", post.authorization)
        val body = Json.parseToJsonElement(post.body).jsonObject
        assertEquals("t-1111", body["id"]!!.jsonPrimitive.content)
        assertEquals("2", body["option_index"]!!.jsonPrimitive.content)
        assertEquals("abc123", body["options_hash"]!!.jsonPrimitive.content)
        assertEquals(setOf("id", "option_index", "options_hash"), body.keys)
    }

    @Test
    fun aStaleOptionsHashShowsTheServersReloadMessage() {
        serve("/api/steps/answer", 409, """{"ok":false,"id":"t-1111","error":"the options changed; reload the step and choose again"}""")
        val error = failure { api().answerOwnerStep("t-1111", 1, "old") }
        assertNotNull(error)
        assertEquals(409, error!!.statusCode)
        assertEquals("the options changed; reload the step and choose again", error.message)
    }

    @Test
    fun anAnswerThatIsNotOkIsAnErrorEvenOnHttp200() {
        serve("/api/steps/answer", 200, """{"ok":false}""")
        val error = failure { api().answerOwnerStep("t-1111", 1, "h") }
        assertNotNull(error)
        assertFalse(error!!.message.isNullOrBlank())
    }

    @Test
    fun markDonePostsOnlyTheId() {
        serve("/api/steps/done", 200, """{"ok":true,"id":"t-2222","closed":true}""")
        val result = runBlocking { api().markOwnerStepDone("t-2222") }
        assertTrue(result.closed)
        val post = requests.last { it.path == "/api/steps/done" }
        assertEquals(setOf("id"), Json.parseToJsonElement(post.body).jsonObject.keys)
        assertEquals("t-2222", Json.parseToJsonElement(post.body).jsonObject["id"]!!.jsonPrimitive.content)
    }

    @Test
    fun readsTheAdmiralLaneState() {
        serve("/api/admiral", 200, """{"schema_version":1,"registered":true,"session_id":"sess-1","live":true,"busy":false}""")
        val lane = runBlocking { api().admiral() }
        assertTrue(lane.registered)
        assertTrue(lane.live)
        assertFalse(lane.busy)
        assertEquals("sess-1", lane.sessionId)
    }

    @Test
    fun anUnregisteredAdmiralDecodesWithDefaults() {
        serve("/api/admiral", 200, """{"schema_version":1,"registered":false,"live":false,"busy":false}""")
        val lane = runBlocking { api().admiral() }
        assertFalse(lane.registered)
        assertNull(lane.sessionId)
    }

    @Test
    fun sayPostsTheTrimmedTextAndReturnsTheNoteId() {
        serve("/api/admiral/say", 200, """{"schema_version":1,"ok":true,"id":"a-77"}""")
        val id = runBlocking { api().admiralSay("  what is next?  ") }
        assertEquals("a-77", id)
        val post = requests.last { it.path == "/api/admiral/say" }
        assertEquals("what is next?", Json.parseToJsonElement(post.body).jsonObject["text"]!!.jsonPrimitive.content)
    }

    @Test
    fun aBlankSayIsRefusedBeforeAnyRequest() {
        serve("/api/admiral/say", 200, """{"ok":true,"id":"x"}""")
        val error = failure { api().admiralSay("   ") }
        assertNotNull(error)
        assertTrue(requests.none { it.path == "/api/admiral/say" })
    }

    @Test
    fun anUnregisteredAdmiralSayShowsTheServersPlainWords() {
        serve("/api/admiral/say", 409, """{"ok":false,"error":"the Admiral chat is not registered; open it in the Commandem app first"}""")
        val error = failure { api().admiralSay("hello") }
        assertEquals(409, error!!.statusCode)
        assertEquals("the Admiral chat is not registered; open it in the Commandem app first", error.message)
    }

    @Test
    fun aRawServerCrashBodyIsNeverShown() {
        val crash = "panic: runtime error: index out of range goroutine 41 [running]:\nmain.handle(0xc000)\n\t/Users/someone/Code/x.go:12"
        serve("/api/steps", 500, crash)
        serve("/api/steps/answer", 500, crash)
        serve("/api/steps/done", 500, "<html>Internal Server Error /Users/someone/x.go</html>")
        serve("/api/admiral/say", 500, crash)
        val errors = listOf(
            failure { api().ownerSteps() },
            failure { api().answerOwnerStep("t-1", 1, "h") },
            failure { api().markOwnerStepDone("t-1") },
            failure { api().admiralSay("hi") },
        )
        for (error in errors) {
            assertNotNull(error)
            val text = error!!.message.orEmpty()
            assertFalse("leaked: $text", text.contains("panic") || text.contains("/Users/") || text.contains("goroutine") || text.contains("<html"))
            assertTrue(text.isNotBlank())
        }
    }

    @Test
    fun aNonJsonSuccessBodyIsAPlainUnexpectedResponse() {
        serve("/api/steps/done", 200, "<html>proxy login</html>")
        val error = failure { api().markOwnerStepDone("t-1") }
        assertEquals("Unexpected response from the server.", error!!.message)
    }

    @Test
    fun aReadOnlyDeviceNeverSendsAnAnswer() {
        server.onPath("/api/health") { request ->
            requests.add(request)
            FakeHttpServer.CannedResponse(200, """{"ok":true,"allow_dispatch":true,"device_scope":"read"}""")
        }
        serve("/api/steps/answer", 200, """{"ok":true,"id":"t-1","closed":true}""")
        val error = failure { api().answerOwnerStep("t-1", 1, "h") }
        assertNotNull(error)
        assertTrue(requests.none { it.path == "/api/steps/answer" })
    }
}

class OwnerStepOutcomeTest {
    private fun result(relay: String?) = app.commandem.android.model.OwnerStepActionResult("t-1", true, true, relay)

    @Test
    fun everyRelayStatusHasPlainWordsAndNoCodes() {
        for (relay in listOf("staged", "delivered", "failed", "gave_up", "none", null)) {
            val words = OwnerStepOutcome.answered(result(relay))
            assertTrue(words.startsWith("Answer saved"))
            assertFalse(words.contains("gave_up") || words.contains("staged"))
        }
        assertEquals("Answer saved and sent to the agent.", OwnerStepOutcome.answered(result("delivered")))
        assertEquals("Answer saved, but it could not reach the agent.", OwnerStepOutcome.answered(result("gave_up")))
    }
}

class AdmiralWordsTest {
    private fun lane(registered: Boolean, live: Boolean, busy: Boolean) =
        app.commandem.android.model.AdmiralLane(registered, live, busy, null)

    @Test
    fun theAdmiralStateReadsInPlainWords() {
        val words = listOf(
            app.commandem.android.ui.admiralStatusWords(lane(false, false, false)),
            app.commandem.android.ui.admiralStatusWords(lane(true, false, false)),
            app.commandem.android.ui.admiralStatusWords(lane(true, true, true)),
            app.commandem.android.ui.admiralStatusWords(lane(true, true, false)),
        )
        assertEquals(4, words.toSet().size)
        assertEquals("The Admiral is ready.", words[3])
        assertTrue(words.none { it.contains("—") })
    }
}

class AdmiralComposerTest {
    private class FakeApi(private val fail: Boolean) : CommandemApi {
        var said = 0
        override suspend fun status() = throw NotImplementedError()
        override suspend fun project(name: String) = throw NotImplementedError()
        override suspend fun inbox() = throw NotImplementedError()
        override suspend fun queue(limit: Int) = throw NotImplementedError()
        override suspend fun dispatch(action: String, project: String, flags: Map<String, String>) = throw NotImplementedError()
        override suspend fun sessions(project: String, provider: String) = throw NotImplementedError()
        override suspend fun sessionMessages(project: String, id: String, provider: String, before: Int?, limit: Int?) = throw NotImplementedError()
        override suspend fun chatOptions(project: String?) = throw NotImplementedError()
        override suspend fun sendChatTurn(
            project: String, resume: String, message: String, idempotencyKey: String, agent: String,
            mode: String, model: String, effort: String, approve: Boolean, steering: Boolean, onEvent: suspend (ChatEvent) -> Unit,
        ) = throw NotImplementedError()
        override suspend fun approvals() = throw NotImplementedError()
        override suspend fun approvalDecision(id: String, decision: String, reason: String, scope: String) = throw NotImplementedError()
        override suspend fun roadmap() = throw NotImplementedError()
        override suspend fun pairDevices() = throw NotImplementedError()
        override suspend fun admiralSay(text: String): String {
            said++
            if (fail) throw ApiException("the Admiral chat is not registered; open it in the Commandem app first", 409)
            return "a-1"
        }
    }

    @Test
    fun aFailedSendKeepsTheDraftAndShowsTheError() = runBlocking {
        val composer = AdmiralComposer(FakeApi(fail = true)) { it.message.orEmpty() }
        composer.draft = "what is next?"
        assertFalse(composer.send())
        assertEquals("what is next?", composer.draft)
        assertEquals("the Admiral chat is not registered; open it in the Commandem app first", composer.error)
        assertTrue(composer.sent.isEmpty())
    }

    @Test
    fun aSuccessfulSendClearsTheDraftAndClearsOldErrors() = runBlocking {
        val composer = AdmiralComposer(FakeApi(fail = false)) { it.message.orEmpty() }
        composer.draft = "  hello  "
        assertTrue(composer.send())
        assertEquals("", composer.draft)
        assertNull(composer.error)
        assertEquals(listOf("hello"), composer.sent)
    }
}
