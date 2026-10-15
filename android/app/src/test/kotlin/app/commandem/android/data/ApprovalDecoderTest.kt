package app.commandem.android.data

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Test

class ApprovalsDecoderTest {
    @Test
    fun decodesTheRealFixture() {
        val path = File("../../contract/fixtures/approvals/normal.json")
        check(path.exists()) { "fixture missing at ${path.absolutePath}" }
        val response = ApprovalsDecoder.decode(path.readText())
        assertEquals(1, response.count)
        assertEquals(1, response.approvals.size)
        val approval = response.approvals[0]
        assertEquals("apv_8f3a21", approval.id)
        assertEquals("Commandem", approval.project)
        assertEquals("Bash", approval.tool)
        assertEquals("git push origin main", approval.preview)
        assertEquals("git push", approval.pattern)
        assertEquals("gate", approval.kind)
        assertNotNull(approval.createdAt)
    }
}
