package app.commandem.android.data

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * The network security config has to permit cleartext app-wide, because it
 * cannot express Tailscale's address ranges. The host policy in Transport.kt
 * is therefore the only gate, and it only holds while every connection is
 * opened through it.
 */
class TransportGateTest {
    private val main = File("src/main")

    @Test
    fun everyConnectionIsOpenedThroughTheTransportGate() {
        val sources = File(main, "kotlin").walkTopDown().filter { it.isFile && it.extension == "kt" }.toList()
        assertTrue("main sources not found from ${File("").absolutePath}", sources.size > 10)
        val direct = Regex("""openConnection\s*\(|\bSocket\s*\(|OkHttpClient|\bWebView\b""")
        val offenders = sources
            .filter { it.name != "Transport.kt" }
            .filter { file -> file.readLines().any { direct.containsMatchIn(it.substringBefore("//")) } }
            .map { it.name }
        assertEquals("open connections with withCommandemConnection", emptyList<String>(), offenders)
    }

    @Test
    fun theManifestUsesTheNetworkSecurityConfigAndItTrustsOnlySystemAuthorities() {
        val manifest = File(main, "AndroidManifest.xml").readText()
        assertTrue(manifest.contains("""android:networkSecurityConfig="@xml/network_security_config""""))
        val config = File(main, "res/xml/network_security_config.xml").readText().replace(Regex("<!--.*?-->", RegexOption.DOT_MATCHES_ALL), "")
        assertTrue(config.contains("""cleartextTrafficPermitted="true""""))
        assertTrue(config.contains("""<certificates src="system""""))
        assertFalse("user-installed authorities must not be trusted", config.contains("""src="user""""))
    }
}
