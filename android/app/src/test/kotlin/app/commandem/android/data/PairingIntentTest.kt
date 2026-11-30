package app.commandem.android.data

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PairingIntentTest {
    @Test
    fun aCommandemLinkRoutesToTheForm() {
        val link = PairingIntent.linkFrom(PairingIntent.ACTION_VIEW, "commandem://pair?u=http://100.64.0.9:7375&c=123456")
        assertEquals(PairingPayload("http://100.64.0.9:7375", "123456"), link)
    }

    @Test
    fun anHttpsPairLinkRoutesToTheForm() {
        val link = PairingIntent.linkFrom(PairingIntent.ACTION_VIEW, "https://mac.example.test:7375/pair?c=424242")
        assertEquals(PairingPayload("https://mac.example.test:7375", "424242"), link)
    }

    @Test
    fun otherIntentsAreIgnored() {
        assertNull(PairingIntent.linkFrom("android.intent.action.MAIN", "commandem://pair?u=http://h:1&c=1"))
        assertNull(PairingIntent.linkFrom(PairingIntent.ACTION_VIEW, null))
        assertNull(PairingIntent.linkFrom(PairingIntent.ACTION_VIEW, "commandem://other?u=http://h:1&c=1"))
        assertNull(PairingIntent.linkFrom(PairingIntent.ACTION_VIEW, "https://mac.example.test/status"))
    }

    // The manifest is what makes Android hand these links to the app, so
    // pin it: the commandem scheme with host pair, and https /pair, with no
    // autoVerify (the app does not claim any domain).
    @Test
    fun theManifestDeclaresBothPairingFiltersWithoutAutoVerify() {
        val manifest = File("src/main/AndroidManifest.xml").readText()
        assertTrue(manifest.contains("android:scheme=\"commandem\""))
        assertTrue(manifest.contains("android:host=\"pair\""))
        assertTrue(manifest.contains("android:scheme=\"https\""))
        assertTrue(manifest.contains("android:path=\"/pair\""))
        assertTrue(manifest.contains("android.intent.category.BROWSABLE"))
        assertTrue(!manifest.contains("autoVerify"))
    }
}
