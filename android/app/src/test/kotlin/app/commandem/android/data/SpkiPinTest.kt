package app.commandem.android.data

import java.util.Base64
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.fail
import org.junit.Test

class SpkiPinTest {
    private val digest = ByteArray(32) { (it * 7 + 251).toByte() }
    private val standard = Base64.getEncoder().encodeToString(digest)

    @Test
    fun parsesEveryEncodingAPairingLinkCanCarry() {
        val urlSafe = Base64.getUrlEncoder().withoutPadding().encodeToString(digest)
        val percent = standard.replace("+", "%2B").replace("/", "%2F").replace("=", "%3D")
        assertEquals("fixture must exercise the + and / alphabet", true, standard.contains('+') || standard.contains('/'))
        for (form in listOf("sha256/$standard", "sha256/${standard.trimEnd('=')}", "sha256/$urlSafe", "sha256/$percent", "sha256%2F$percent", "  sha256/$standard ")) {
            assertArrayEquals(form, digest, SpkiPin.parse(form))
        }
        assertEquals("sha256/$standard", SpkiPin.format(digest))
    }

    @Test
    fun anAbsentPinIsNoPin() {
        assertNull(SpkiPin.parse(null))
        assertNull(SpkiPin.parse(""))
        assertNull(SpkiPin.parse("   "))
    }

    @Test
    fun aMalformedPinFailsClosedInsteadOfBecomingNoPin() {
        val short = Base64.getEncoder().encodeToString(ByteArray(20))
        for (bad in listOf("sha256/", "sha256/$short", "sha1/$standard", standard, "sha256/not base64 !!", "sha256/$standard$standard")) {
            try {
                SpkiPin.parse(bad)
                fail("$bad parsed")
            } catch (error: ApiException) {
                assertEquals(SpkiPin.INVALID_PIN, error.message)
            }
        }
    }
}
