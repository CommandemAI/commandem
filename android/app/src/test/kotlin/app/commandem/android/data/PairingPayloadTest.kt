package app.commandem.android.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PairingPayloadTest {
    @Test
    fun parsesARealPayload() {
        val payload = PairingPayload.parse("commandem://pair?u=http://mac.tailnet.ts.net:7375&c=123456789")
        assertEquals("http://mac.tailnet.ts.net:7375", payload!!.url)
        assertEquals("123456789", payload.code)
    }

    @Test
    fun trimsSurroundingWhitespaceFromAScannedString() {
        val payload = PairingPayload.parse("  commandem://pair?u=http://h:7375&c=999  \n")
        assertEquals("http://h:7375", payload!!.url)
        assertEquals("999", payload.code)
    }

    @Test
    fun rejectsAnUnrelatedUrl() {
        assertNull(PairingPayload.parse("https://example.com/pair?u=x&c=y"))
    }

    @Test
    fun rejectsAMissingCode() {
        assertNull(PairingPayload.parse("commandem://pair?u=http://h:7375"))
    }

    @Test
    fun rejectsAMissingUrl() {
        assertNull(PairingPayload.parse("commandem://pair?c=123"))
    }

    @Test
    fun rejectsAnEmptyQuery() {
        assertNull(PairingPayload.parse("commandem://pair?"))
    }
}
