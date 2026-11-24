package app.commandem.android.data

import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Pairs through the real [pairDevice] and [HttpCommandemApi] against an
 * `http://` server on the device's own loopback, under the platform's real
 * network security policy. The JVM unit tests cannot see that policy: a
 * desktop JVM never blocks cleartext, so before the transport fix every
 * JVM test passed while a phone refused the same request.
 */
@RunWith(AndroidJUnit4::class)
class LoopbackPairingDeviceTest {
    private lateinit var server: FakeHttpServer

    @Before
    fun startServer() {
        server = FakeHttpServer()
    }

    @After
    fun stopServer() {
        server.stop()
    }

    @Test
    fun pairsAndReadsStatusOverPlainHttpOnLoopback() = runBlocking {
        server.onPath("/api/pair") {
            FakeHttpServer.CannedResponse(
                200,
                """{"token":"fixture-device-token","name":"Example phone","scope":"read","allow_dispatch":false}""",
            )
        }
        var seenAuthorization: String? = null
        server.onPath("/api/status") { request ->
            seenAuthorization = request.authorization
            FakeHttpServer.CannedResponse(200, """{"attention":[],"active":[],"idle":[],"ts":"2026-10-14T00:00:00Z","refresh_ms":3000}""")
        }
        val baseUrl = "http://127.0.0.1:${server.port}"

        val paired = pairDevice(baseUrl, "123456", "Example phone")
        assertEquals("fixture-device-token", paired.token)

        HttpCommandemApi(Connection(baseUrl = baseUrl, token = paired.token)).status()
        assertEquals("Bearer fixture-device-token", seenAuthorization)
    }

    @Test
    fun plainHttpToAnAddressOutsideTailscaleIsRefusedOnTheDevice() = runBlocking {
        // 10.0.2.2 is the emulator's route to its host: reachable, and not
        // Tailscale, so only the host policy stands between it and the code.
        val failure = try {
            pairDevice("http://10.0.2.2:${server.port}", "123456", "Example phone")
            null
        } catch (error: ApiException) {
            error.message
        }
        assertEquals(HostPolicy.CLEARTEXT_REFUSED, failure)
    }

    @Test
    fun theCertificatePinSurvivesTheEncryptedStore() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val store = KeystoreCredentialStore(context, prefsName = "transport_test_prefs", keyAlias = "transport_test_key")
        try {
            val pin = SpkiPin.format(ByteArray(32) { it.toByte() })
            store.save(Connection("https://127.0.0.1:7375", "fixture-device-token", pin))
            assertEquals(Connection("https://127.0.0.1:7375", "fixture-device-token", pin), store.load())
            store.save(Connection("http://127.0.0.1:7375", "fixture-device-token"))
            assertNull("a connection saved without a pin must not inherit the old one", store.load()?.pin)
        } finally {
            store.clear()
        }
    }
}
