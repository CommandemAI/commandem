package app.commandem.android.data

import java.io.BufferedReader
import java.io.InputStreamReader
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket

/**
 * A minimal, hand-rolled single-threaded HTTP/1.1 server for
 * [CommandemApiTest], built on plain `java.net.ServerSocket` (`java.base`,
 * always available) rather than `com.sun.net.httpserver.HttpServer`:
 * that JDK-bundled server lives in the `jdk.httpserver` platform module,
 * which this project's AGP/Kotlin `--release 17`-style unit-test
 * compilation does not expose by default (confirmed by a real build
 * failure: `Unresolved reference 'HttpServer'` against
 * `com.sun.net.httpserver.*` even though the class is on a JDK 21
 * `JAVA_HOME`) -- a `ServerSocket` sidesteps that module-visibility
 * question entirely.
 *
 * Deliberately NOT general-purpose: it understands exactly the request
 * shapes [HttpCommandemApi] sends (a GET with an `Authorization` header
 * and no body, or a POST with a JSON body and a `Content-Length` header),
 * answers ONE request per accepted connection, and always closes the
 * connection afterward (`Connection: close`) so [HttpURLConnection]'s
 * keep-alive pooling never reuses a stale socket across test requests.
 *
 * Lives in src/sharedTest so the JVM unit tests and the on-device transport
 * test use the same server. Pass a TLS server socket factory for https.
 */
internal class FakeHttpServer(
    createServerSocket: () -> ServerSocket = { ServerSocket(0, 0, InetAddress.getByName("127.0.0.1")) },
) {
    data class RecordedRequest(
        val method: String,
        val path: String,
        val query: String?,
        val authorization: String?,
        val body: String,
    )

    data class CannedResponse(val status: Int, val body: String)

    private val serverSocket = createServerSocket()
    private val handlers = mutableMapOf<String, (RecordedRequest) -> CannedResponse>()
    private val thread = Thread(::acceptLoop, "fake-http-server").apply {
        isDaemon = true
        start()
    }

    val port: Int get() = serverSocket.localPort

    /** Registers a canned responder for an exact path (no query string). */
    fun onPath(path: String, handler: (RecordedRequest) -> CannedResponse) {
        handlers[path] = handler
    }

    fun stop() {
        runCatching { serverSocket.close() }
        thread.join(2_000)
    }

    private fun acceptLoop() {
        while (!serverSocket.isClosed) {
            val socket = try {
                serverSocket.accept()
            } catch (_: Exception) {
                return // serverSocket.close() during accept() lands here; expected on stop()
            }
            // A client that refuses the TLS handshake (a pin mismatch test)
            // fails this one connection; the server keeps accepting.
            runCatching { socket.use { handleOneRequest(it) } }
        }
    }

    private fun handleOneRequest(socket: Socket) {
        val reader = BufferedReader(InputStreamReader(socket.getInputStream(), Charsets.US_ASCII))
        val requestLine = reader.readLine() ?: return
        val parts = requestLine.split(" ")
        if (parts.size < 2) return
        val method = parts[0]
        val target = parts[1]

        var contentLength = 0
        var authorization: String? = null
        while (true) {
            val line = reader.readLine() ?: break
            if (line.isEmpty()) break
            val colon = line.indexOf(':')
            if (colon <= 0) continue
            val name = line.substring(0, colon).trim()
            val value = line.substring(colon + 1).trim()
            when {
                name.equals("Content-Length", ignoreCase = true) -> contentLength = value.toIntOrNull() ?: 0
                name.equals("Authorization", ignoreCase = true) -> authorization = value
            }
        }
        val bodyChars = CharArray(contentLength)
        var read = 0
        while (read < contentLength) {
            val n = reader.read(bodyChars, read, contentLength - read)
            if (n == -1) break
            read += n
        }
        val body = String(bodyChars, 0, read)

        val slashQ = target.indexOf('?')
        val path = if (slashQ >= 0) target.substring(0, slashQ) else target
        val query = if (slashQ >= 0) target.substring(slashQ + 1) else null

        val request = RecordedRequest(method, path, query, authorization, body)
        val response = handlers[path]?.invoke(request) ?: CannedResponse(404, """{"error":"not found"}""")
        writeResponse(socket, response)
    }

    private fun writeResponse(socket: Socket, response: CannedResponse) {
        val bodyBytes = response.body.toByteArray(Charsets.UTF_8)
        val header = buildString {
            append("HTTP/1.1 ${response.status} x\r\n")
            append("Content-Type: application/json\r\n")
            append("Content-Length: ${bodyBytes.size}\r\n")
            append("Connection: close\r\n")
            append("\r\n")
        }
        val output = socket.getOutputStream()
        output.write(header.toByteArray(Charsets.US_ASCII))
        output.write(bodyBytes)
        output.flush()
    }
}
