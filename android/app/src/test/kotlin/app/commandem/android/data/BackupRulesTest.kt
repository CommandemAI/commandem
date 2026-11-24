package app.commandem.android.data

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.w3c.dom.Element

/**
 * The encrypted pairing token lives in the `commandem_secure_prefs`
 * SharedPreferences file. Empty backup rules mean "include everything", so
 * both rule files must exclude it explicitly for cloud backup and device
 * transfer. Parses the real XML under src/main/res/xml.
 */
class BackupRulesTest {
    private val credentialFile = "commandem_secure_prefs.xml"

    private fun root(name: String): Element {
        val f = listOf("src/main/res/xml/$name", "app/src/main/res/xml/$name").map(::File).first { it.exists() }
        return DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(f).documentElement
    }

    private fun excludes(parent: Element): List<Pair<String, String>> {
        val nodes = parent.getElementsByTagName("exclude")
        return (0 until nodes.length).map { (nodes.item(it) as Element).let { e -> e.getAttribute("domain") to e.getAttribute("path") } }
    }

    private fun section(r: Element, tag: String): Element {
        val n = r.getElementsByTagName(tag)
        assertEquals("exactly one <$tag>", 1, n.length)
        return n.item(0) as Element
    }

    @Test fun fullBackupContentExcludesCredentialPrefs() {
        assertTrue(excludes(root("backup_rules.xml")).contains("sharedpref" to credentialFile))
    }

    @Test fun cloudBackupExcludesCredentialPrefs() {
        val r = root("data_extraction_rules.xml")
        assertTrue(excludes(section(r, "cloud-backup")).contains("sharedpref" to credentialFile))
    }

    @Test fun deviceTransferExcludesCredentialPrefs() {
        val r = root("data_extraction_rules.xml")
        assertTrue(excludes(section(r, "device-transfer")).contains("sharedpref" to credentialFile))
    }

    @Test fun excludedFileMatchesTheStoreDefault() {
        // Guards against renaming the prefs file without updating the rules.
        val src = listOf("src/main/kotlin/app/commandem/android/data/SecureCredentialStore.kt",
            "app/src/main/kotlin/app/commandem/android/data/SecureCredentialStore.kt").map(::File).first { it.exists() }.readText()
        assertTrue(src.contains("\"commandem_secure_prefs\""))
    }

    // The Access-mode and Security-setting file must not ride a backup
    // either: a restore must not arrive with a chat already in Full.
    private val accessFile = "commandem_access_prefs.xml"

    @Test fun accessPrefsAreExcludedEverywhere() {
        assertTrue(excludes(root("backup_rules.xml")).contains("sharedpref" to accessFile))
        val r = root("data_extraction_rules.xml")
        assertTrue(excludes(section(r, "cloud-backup")).contains("sharedpref" to accessFile))
        assertTrue(excludes(section(r, "device-transfer")).contains("sharedpref" to accessFile))
        val src = listOf("src/main/kotlin/app/commandem/android/data/AndroidOwnerCheck.kt",
            "app/src/main/kotlin/app/commandem/android/data/AndroidOwnerCheck.kt").map(::File).first { it.exists() }.readText()
        assertTrue(src.contains("\"commandem_access_prefs\""))
    }
}
