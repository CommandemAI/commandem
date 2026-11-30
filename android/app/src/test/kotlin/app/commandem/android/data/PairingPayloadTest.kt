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
        assertNull(PairingPayload.parse("https://example.com/other?u=x&c=y"))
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

    @Test
    fun readsTheOptionalCertificatePinWithItsBase64Padding() {
        val pin = "sha256/q83vEjRWeJCrze8SNFZ4kKvN7xI0VniQq83vEjRWeJA="
        val payload = PairingPayload.parse("commandem://pair?u=https://mac.tailnet.ts.net:7375&c=123456&pin=$pin")
        assertEquals("https://mac.tailnet.ts.net:7375", payload?.url)
        assertEquals("123456", payload?.code)
        assertEquals(pin, payload?.pin)
        assertEquals(32, SpkiPin.parse(payload?.pin)?.size)
    }

    @Test
    fun anOlderPairingLinkWithoutAPinStillParses() {
        val payload = PairingPayload.parse("commandem://pair?u=http://100.101.102.103:7375&c=123456")
        assertEquals("http://100.101.102.103:7375", payload?.url)
        assertNull(payload?.pin)
        assertNull(PairingPayload.parse("commandem://pair?u=http://h:7375&c=1&pin=")?.pin)
    }

    @Test
    fun parsesTheWebPairLinkFromPairWeb() {
        val payload = PairingPayload.parse("https://mac.example.test:7375/pair?c=424242")
        assertEquals("https://mac.example.test:7375", payload?.url)
        assertEquals("424242", payload?.code)
        assertNull(payload?.pin)
    }

    @Test
    fun parsesAWebPairLinkWithItsPin() {
        val pin = "sha256/q83vEjRWeJCrze8SNFZ4kKvN7xI0VniQq83vEjRWeJA="
        val payload = PairingPayload.parse("https://mac.example.test:7375/pair?c=424242&pin=$pin")
        assertEquals("https://mac.example.test:7375", payload?.url)
        assertEquals("424242", payload?.code)
        assertEquals(pin, payload?.pin)
    }

    @Test
    fun parsesAPlainHttpWebLinkAndAPathPrefix() {
        assertEquals("http://100.64.0.9:7375", PairingPayload.parse("http://100.64.0.9:7375/pair?c=7")?.url)
        assertEquals("https://h.example.test/commandem", PairingPayload.parse("https://h.example.test/commandem/pair?c=7")?.url)
    }

    @Test
    fun rejectsAWebLinkThatIsNotAPairLinkOrLacksACode() {
        assertNull(PairingPayload.parse("https://mac.example.test:7375/status?c=1"))
        assertNull(PairingPayload.parse("https://mac.example.test:7375/pair"))
        assertNull(PairingPayload.parse("https://mac.example.test:7375/pair?x=1"))
        assertNull(PairingPayload.parse("https:///pair?c=1"))
        assertNull(PairingPayload.parse("ftp://mac.example.test/pair?c=1"))
    }
}
