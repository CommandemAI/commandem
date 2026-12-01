package app.commandem.android.data

import app.commandem.android.model.RunReceipt
import app.commandem.android.ui.DiffTargets
import app.commandem.android.ui.splitDiffFiles
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** GET /api/queue receipts -> branch targets, GET /api/run/diff -> files and hunks. */
class RunDiffTest {
    private val twoFiles = """
        diff --git a/a.txt b/a.txt
        index 1..2 100644
        --- a/a.txt
        +++ b/a.txt
        @@ -1 +1 @@
        -old
        +new
        diff --git a/dir/b.go b/dir/b.go
        new file mode 100644
        --- /dev/null
        +++ b/dir/b.go
        @@ -0,0 +1 @@
        +package b
    """.trimIndent() + "\n"

    @Test
    fun queueDecoderKeepsReceiptsWithTheirBranches() {
        val raw = """{"runs":[],"total":0,"counts":{},
            "receipts":[{"project":"aurora","branch":"agent/x","task":"t"},{"project":"aurora","task":"no branch"}]}"""
        val q = QueueDecoder.decode(raw)
        assertEquals(
            listOf(RunReceipt("aurora", "agent/x", "t"), RunReceipt("aurora", null, "no branch")),
            q.receipts,
        )
    }

    @Test
    fun targetsAreDistinctBranchesOfThatProjectOnly() {
        val receipts = listOf(
            RunReceipt("aurora", "agent/x", "1"),
            RunReceipt("other", "agent/y", "2"),
            RunReceipt("aurora", "agent/x", "3"),
            RunReceipt("aurora", null, "4"),
            RunReceipt("aurora", "", "5"),
            RunReceipt("aurora", "agent/z", "6"),
        )
        assertEquals(listOf("agent/x", "agent/z"), DiffTargets.forProject(receipts, "aurora"))
    }

    @Test
    fun runDiffDecoderReadsTheEndpointBody() {
        val d = RunDiffDecoder.decode(
            """{"project":"aurora","branch":"agent/x","stat":"2 files changed","diff":"d","truncated":true}""",
        )
        assertEquals("agent/x", d.branch)
        assertEquals("2 files changed", d.stat)
        assertEquals("d", d.diff)
        assertTrue(d.truncated)
    }

    @Test
    fun runDiffDecoderToleratesMissingFields() {
        val d = RunDiffDecoder.decode("{}")
        assertEquals("", d.diff)
        assertFalse(d.truncated)
    }

    @Test
    fun diffSplitsIntoFilesAndHunks() {
        val files = splitDiffFiles(twoFiles)
        assertEquals(listOf("a.txt", "dir/b.go"), files.map { it.path })
        assertEquals(1, files[0].additions)
        assertEquals(1, files[0].deletions)
        assertEquals(1, files[1].additions)
        assertTrue(files[0].patch.startsWith("diff --git a/a.txt"))
        assertFalse(files[0].patch.contains("b.go"))
        assertEquals(1, files[0].hunks)
    }

    @Test
    fun emptyDiffHasNoFiles() {
        assertTrue(splitDiffFiles("").isEmpty())
    }
}
