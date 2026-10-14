package app.commandem.android.data

import app.commandem.android.model.Bucket
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Conformance cases for GET /api/project?name=..., mirroring the other decoders. */
class ProjectDetailDecoderTest {
    @Test
    fun decodesSummaryGitAndChecks() {
        val raw = """
            {"name":"aurora-api","working_dir":"/Users/me/Code/aurora-api","bucket":"attention",
             "summary":"2 checks failing","suggest":"fix the build","git_branch":"main",
             "git_dirty":true,"git_ahead":1,"git_behind":0,
             "checks":[{"name":"build","ok":false},{"name":"lint","ok":true}]}
        """.trimIndent()
        val detail = ProjectDetailDecoder.decode(raw)
        assertEquals("aurora-api", detail.name)
        assertEquals(Bucket.ATTENTION, detail.bucket)
        assertEquals("main", detail.gitBranch)
        assertTrue(detail.gitDirty)
        assertEquals(1, detail.gitAhead)
        assertEquals(2, detail.checks.size)
        assertFalse(detail.checks.first { it.name == "build" }.ok)
        assertTrue(detail.checks.first { it.name == "lint" }.ok)
    }

    @Test
    fun aProjectWithNoGitRepoDefaultsCleanly() {
        // isla-research-shaped payload: no git_branch/git_dirty/git_ahead/
        // git_behind keys at all (p.Git == nil server-side), same case
        // StatusDecoderTest's `theRealFixtureAlreadyCoversAProjectWithNoGitRepo`
        // exercises for /api/status.
        val raw = """{"name":"isla-research","bucket":"idle","summary":"a folder workspace","checks":[]}"""
        val detail = ProjectDetailDecoder.decode(raw)
        assertNull(detail.gitBranch)
        assertFalse(detail.gitDirty)
        assertEquals(0, detail.gitAhead)
        assertEquals(0, detail.gitBehind)
        assertTrue(detail.checks.isEmpty())
    }

    @Test
    fun unrecognizedBucketDecodesToUnknown() {
        val raw = """{"name":"p","bucket":"some-future-bucket","summary":"s","checks":[]}"""
        assertEquals(Bucket.UNKNOWN, ProjectDetailDecoder.decode(raw).bucket)
    }

    @Test
    fun unknownTopLevelFieldIsIgnored() {
        val raw = """{"name":"p","bucket":"idle","summary":"s","checks":[],"future_field":42}"""
        assertEquals("p", ProjectDetailDecoder.decode(raw).name)
    }
}
