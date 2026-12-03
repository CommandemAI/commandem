package app.commandem.android.ui

import app.commandem.android.data.ApiException
import java.io.File
import java.net.ConnectException
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test

/**
 * No screen shows a raw Exception.message: every user-facing failure goes
 * through ReadFailure (the shared plain words). The scan covers the ui
 * package; ReadFailure.kt is the one place that reads a message.
 */
class ReadFailureSitesTest {
    private val ui = listOf("src/main/kotlin/app/commandem/android/ui", "app/src/main/kotlin/app/commandem/android/ui")
        .map(::File).first { it.isDirectory }

    @Test
    fun noScreenReadsARawExceptionMessage() {
        val offenders = ui.walkTopDown().filter { it.isFile && it.extension == "kt" && it.name != "ReadFailure.kt" }
            .flatMap { f ->
                f.readLines().mapIndexedNotNull { n, line ->
                    if (Regex("\\be\\.message\\b").containsMatchIn(line)) "${f.name}:${n + 1}" else null
                }
            }.toList()
        assertEquals(emptyList<String>(), offenders)
    }

    @Test
    fun aRawSocketErrorNeverReachesTheOwner() {
        val reason = ReadFailure.reason(ConnectException("Failed to connect to /10.0.0.2:8443"), "Could not read Bots.")
        assertFalse(reason, reason.contains("10.0.0.2"))
        assertEquals(ReadFailure.words(ReadFailure.Kind.REFUSED), reason)
    }

    @Test
    fun pairingKeepsTheServersInvalidTokenText() {
        assertEquals("Invalid token.", ReadFailure.reason(ApiException("Invalid token.", 401), "Could not pair.", pairing = true))
        assertEquals(
            ReadFailure.words(ReadFailure.Kind.UNAUTHORIZED),
            ReadFailure.reason(ApiException("Invalid token.", 401), "Could not read."),
        )
    }
}
