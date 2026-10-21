package app.commandem.android.data

import app.commandem.android.model.Bucket
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

/**
 * These are the Android client's FIRST conformance cases against the Go
 * core's /api/status contract (docs/design-client-architecture.md: "A
 * conformance suite: recorded server fixtures that every client's decoder
 * ... must pass, including degraded inputs [unknown fields, missing
 * optionals, zero times]").
 *
 * [fixture] reads the SAME file the app ships
 * (app/src/main/assets/fixtures/status_sample.json) from disk rather than
 * duplicating its JSON as a string literal, so the fixture the screen
 * renders and the fixture these tests decode can never drift apart. Gradle's
 * `Test` task runs with the module directory (android/app) as its working
 * directory, which is what makes the relative path below resolve.
 *
 * Seen RED: before `ignoreUnknownKeys = true` was set on StatusDecoder's
 * Json instance, [decodeUnknownTopLevelFieldIsIgnored] and
 * [decodeUnknownProjectFieldIsIgnored] both failed with
 * kotlinx.serialization.json.internal.JsonDecodingException
 * ("Encountered an unknown key"). Flipping that one flag turned both green
 * with no other production change -- the exact command output is recorded
 * in the Android P0 task report.
 */
class StatusDecoderTest {

    private val fixture: String by lazy {
        val file = File("src/main/assets/fixtures/status_sample.json")
        check(file.exists()) {
            "fixture missing at ${file.absolutePath}; this test reads the SAME file the app ships"
        }
        file.readText()
    }

    @Test
    fun decodesTheRealFixtureIntoAllThreeBuckets() {
        val status = StatusDecoder.decode(fixture)
        assertTrue("attention bucket should not be empty in the sample fixture", status.attention.isNotEmpty())
        assertTrue("active bucket should not be empty in the sample fixture", status.active.isNotEmpty())
        assertTrue("idle bucket should not be empty in the sample fixture", status.idle.isNotEmpty())
        assertTrue(status.attention.map { it.name }.contains("aurora-api"))
    }

    @Test
    fun decodedProjectsCarryTheBucketTheySortedUnder() {
        val status = StatusDecoder.decode(fixture)
        assertTrue(status.attention.all { it.bucket == Bucket.ATTENTION })
        assertTrue(status.active.all { it.bucket == Bucket.ACTIVE })
        assertTrue(status.idle.all { it.bucket == Bucket.IDLE })
    }

    @Test
    fun theRealFixtureAlreadyCoversAProjectWithNoGitRepo() {
        // isla-research in the checked-in fixture has NO git_branch/
        // git_dirty/git_ahead/git_behind keys at all -- the real shape Go's
        // omitempty produces for a project with no git repo (p.Git == nil in
        // cmd/commandem/web.go's projectToWebJSON), e.g. a folder-scoped
        // Documents/Simple workspace. This asserts the fixture itself still
        // exercises that case, not just the synthetic strings below.
        val status = StatusDecoder.decode(fixture)
        val project = status.idle.single { it.name == "isla-research" }
        assertNull(project.gitBranch)
        assertFalse(project.gitDirty)
        assertEquals(0, project.gitAhead)
        assertEquals(0, project.gitBehind)
    }

    @Test
    fun decodeUnknownTopLevelFieldIsIgnored() {
        val raw = """
            {"attention":[],"active":[],"idle":[],"ts":"2026-10-14T00:00:00Z",
             "refresh_ms":3000,"experimental_future_field":{"nested":true}}
        """.trimIndent()
        val status = StatusDecoder.decode(raw)
        assertEquals(0, status.attention.size)
        assertEquals(3000L, status.refreshMs)
    }

    @Test
    fun decodeUnknownProjectFieldIsIgnored() {
        val raw = """
            {"attention":[{"name":"ghost-project","bucket":"attention","summary":"ok",
              "tags":"","suggest":"","owner_note":"server added this field later"}],
             "active":[],"idle":[],"ts":"2026-10-14T00:00:00Z","refresh_ms":3000}
        """.trimIndent()
        val status = StatusDecoder.decode(raw)
        assertEquals(1, status.attention.size)
        assertEquals("ghost-project", status.attention.first().name)
    }

    @Test
    fun decodeMissingOptionalFieldsOnASyntheticPayloadDefaultCleanly() {
        val raw = """
            {"attention":[{"name":"no-git-project","bucket":"attention",
              "summary":"a folder workspace, no git repo"}],
             "active":[],"idle":[],"ts":"2026-10-14T00:00:00Z","refresh_ms":3000}
        """.trimIndent()
        val status = StatusDecoder.decode(raw)
        val project = status.attention.single()
        assertNull(project.tags)
        assertNull(project.suggest)
        assertNull(project.gitBranch)
        assertFalse(project.gitDirty)
        assertEquals(0, project.gitAhead)
        assertEquals(0, project.gitBehind)
    }

    @Test
    fun decodeZeroGoTimeIsTreatedAsUnknown() {
        // Go's zero time.Time marshals as "0001-01-01T00:00:00Z" (year 1),
        // never JSON null -- the exact sentinel CLAUDE.md's contract-
        // resilience section and ios/Sources/Models.swift's parseRFC3339
        // both document ("a missing/zero time ... -> nil").
        val raw = """{"attention":[],"active":[],"idle":[],"ts":"0001-01-01T00:00:00Z","refresh_ms":3000}"""
        val status = StatusDecoder.decode(raw)
        assertNull("a Go zero time must decode to null, not a valid year-1 Instant", status.fetchedAt)
    }

    @Test
    fun decodeRealTimestampParses() {
        val raw = """{"attention":[],"active":[],"idle":[],"ts":"2026-10-14T12:34:56Z","refresh_ms":3000}"""
        val status = StatusDecoder.decode(raw)
        assertEquals("2026-10-14T12:34:56Z", status.fetchedAt.toString())
    }

    @Test
    fun decodeMissingTsFieldIsUnknownRatherThanCrashing() {
        val raw = """{"attention":[],"active":[],"idle":[]}"""
        val status = StatusDecoder.decode(raw)
        assertNull(status.fetchedAt)
        assertNull(status.refreshMs)
    }

    @Test
    fun decodeUnrecognizedBucketStringFallsBackToTheArrayItArrivedIn() {
        val raw = """
            {"attention":[{"name":"future-bucket-project","bucket":"escalated",
              "summary":"a bucket value this client doesn't know yet"}],
             "active":[],"idle":[],"ts":"2026-10-14T00:00:00Z","refresh_ms":3000}
        """.trimIndent()
        val status = StatusDecoder.decode(raw)
        assertEquals(Bucket.UNKNOWN, status.attention.single().bucket)
    }

    // -- Coordinator reconciliation, 2026-10-21 (Mission m-de50a0d6, task
    // t-d4d95bd5): "a bad item drops one row not the screen". Seen RED
    // against the pre-fix decoder (one `decodeFromString(Status.
    // serializer(), raw)` call): both cases below threw
    // kotlinx.serialization.SerializationException ("Expected class
    // Attention as the serial name ... but input is a JsonPrimitive")
    // and surfaced as a whole-screen LoadState.Error, dropping the
    // SIBLING valid projects in the same bucket along with the one
    // malformed element. Green after StatusDecoder.decode started
    // sanitizing each bucket via sanitizeListField before the single
    // whole-object typed decode (LenientListDecoding.kt).

    @Test
    fun decodeDropsOneMalformedAttentionItemButKeepsItsSiblings() {
        val raw = """
            {"attention":[
                {"name":"good-project-1","bucket":"attention","summary":"fine"},
                "this element is not even an object -- a drifted server bug",
                {"name":"good-project-2","bucket":"attention","summary":"also fine"}
              ],
             "active":[],"idle":[],"ts":"2026-10-14T00:00:00Z","refresh_ms":3000}
        """.trimIndent()
        val status = StatusDecoder.decode(raw)
        assertEquals(listOf("good-project-1", "good-project-2"), status.attention.map { it.name })
    }

    @Test
    fun decodeMalformedItemInOneBucketNeverAffectsAnotherBucket() {
        val raw = """
            {"attention":["not-an-object"],
             "active":[{"name":"active-project","bucket":"active","summary":"fine"}],
             "idle":[{"name":"idle-project","bucket":"idle","summary":"fine"}],
             "ts":"2026-10-14T00:00:00Z","refresh_ms":3000}
        """.trimIndent()
        val status = StatusDecoder.decode(raw)
        assertEquals(0, status.attention.size)
        assertEquals(listOf("active-project"), status.active.map { it.name })
        assertEquals(listOf("idle-project"), status.idle.map { it.name })
    }
}
