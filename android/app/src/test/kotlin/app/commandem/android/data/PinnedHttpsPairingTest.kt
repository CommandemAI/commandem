package app.commandem.android.data

import java.io.File
import java.net.InetAddress
import java.nio.file.Files
import java.security.KeyStore
import java.security.cert.X509Certificate
import java.util.Collections
import javax.net.ssl.KeyManagerFactory
import javax.net.ssl.SSLContext
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.AfterClass
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Before
import org.junit.BeforeClass
import org.junit.Test

/**
 * The real [pairDevice] and [HttpCommandemApi] against an https server with
 * a self-signed certificate, which is what the Mac serves. The certificate
 * is a throwaway made by the JDK's keytool in a temp directory for each
 * run. Nothing here is a signing key and nothing is written to the repo.
 */
class PinnedHttpsPairingTest {
    private lateinit var server: FakeHttpServer
    private val requests = Collections.synchronizedList(mutableListOf<FakeHttpServer.RecordedRequest>())

    @Before
    fun startServer() {
        requests.clear()
        server = FakeHttpServer {
            serverContext.serverSocketFactory.createServerSocket(0, 0, InetAddress.getByName("127.0.0.1"))
        }
        server.onPath("/api/pair") { request ->
            requests.add(request)
            FakeHttpServer.CannedResponse(
                200,
                """{"token":"fixture-device-token","name":"Example phone","scope":"read","allow_dispatch":false}""",
            )
        }
        server.onPath("/api/status") { request ->
            requests.add(request)
            FakeHttpServer.CannedResponse(
                200,
                """{"attention":[],"active":[],"idle":[],"ts":"2026-10-14T00:00:00Z","refresh_ms":3000}""",
            )
        }
    }

    @After
    fun stopServer() {
        server.stop()
    }

    private val baseUrl: String get() = "https://127.0.0.1:${server.port}"

    @Test
    fun theMatchingPinPairsAndReadsStatus() = runBlocking {
        val paired = pairDevice(baseUrl, "123456", "Example phone", serverPin)
        assertEquals("fixture-device-token", paired.token)
        HttpCommandemApi(Connection(baseUrl, paired.token, serverPin)).status()
        assertEquals(listOf("/api/pair", "/api/status"), requests.map { it.path })
        assertEquals("Bearer fixture-device-token", requests[1].authorization)
    }

    @Test
    fun aDifferentKeyIsRefusedBeforeTheCodeOrTokenIsSent() = runBlocking {
        val failure = failureOf { pairDevice(baseUrl, "123456", "Example phone", otherPin) }
        assertEquals(SpkiPin.PIN_MISMATCH, failure)
        val readFailure = failureOf { HttpCommandemApi(Connection(baseUrl, "fixture-device-token", otherPin)).status() }
        assertEquals(SpkiPin.PIN_MISMATCH, readFailure)
        assertEquals("no request may reach a server that failed the pin", 0, requests.size)
    }

    @Test
    fun aSelfSignedServerWithoutAPinIsRefused() = runBlocking {
        val failure = failureOf { pairDevice(baseUrl, "123456", "Example phone") }
        assertEquals(SpkiPin.UNTRUSTED_CERTIFICATE, failure)
        assertEquals(0, requests.size)
    }

    @Test
    fun aMalformedPinIsRefusedInsteadOfFallingBackToNoPin() = runBlocking {
        val failure = failureOf { pairDevice(baseUrl, "123456", "Example phone", "sha256/AAAA") }
        assertEquals(SpkiPin.INVALID_PIN, failure)
        assertEquals(0, requests.size)
    }

    private suspend fun failureOf(call: suspend () -> Unit): String? = try {
        call()
        null
    } catch (error: ApiException) {
        error.message
    }

    companion object {
        private lateinit var directory: File
        private lateinit var serverContext: SSLContext
        private lateinit var serverPin: String
        private lateinit var otherPin: String

        @BeforeClass
        @JvmStatic
        fun makeThrowawayCertificates() {
            directory = Files.createTempDirectory("commandem-tls-fixture").toFile()
            val serverStore = throwawayStore("server")
            val otherStore = throwawayStore("other")
            val keys = KeyManagerFactory.getInstance(KeyManagerFactory.getDefaultAlgorithm())
            keys.init(serverStore, FIXTURE_PASSWORD)
            serverContext = SSLContext.getInstance("TLS").apply { init(keys.keyManagers, null, null) }
            serverPin = SpkiPin.format(SpkiPin.of(serverStore.getCertificate("fixture") as X509Certificate))
            otherPin = SpkiPin.format(SpkiPin.of(otherStore.getCertificate("fixture") as X509Certificate))
            assertNotEquals(serverPin, otherPin)
        }

        @AfterClass
        @JvmStatic
        fun removeThrowawayCertificates() {
            directory.deleteRecursively()
        }

        private val FIXTURE_PASSWORD = "fixture-only".toCharArray()

        private fun throwawayStore(name: String): KeyStore {
            val file = File(directory, "$name.p12")
            val keytool = File(System.getProperty("java.home"), "bin/keytool").path
            val process = ProcessBuilder(
                keytool, "-genkeypair", "-alias", "fixture", "-keyalg", "EC", "-groupname", "secp256r1",
                "-dname", "CN=commandem test fixture", "-validity", "2",
                "-storetype", "PKCS12", "-keystore", file.path,
                "-storepass", String(FIXTURE_PASSWORD), "-keypass", String(FIXTURE_PASSWORD),
            ).redirectErrorStream(true).start()
            val output = process.inputStream.bufferedReader().readText()
            check(process.waitFor() == 0) { "keytool failed: $output" }
            return KeyStore.getInstance("PKCS12").apply { file.inputStream().use { load(it, FIXTURE_PASSWORD) } }
        }
    }
}
