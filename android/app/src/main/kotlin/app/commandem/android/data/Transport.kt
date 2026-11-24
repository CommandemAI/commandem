package app.commandem.android.data

import java.net.HttpURLConnection
import java.net.Inet4Address
import java.net.Inet6Address
import java.net.InetAddress
import java.net.URI
import java.net.URL
import java.net.URLDecoder
import java.net.UnknownHostException
import java.security.MessageDigest
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import java.util.Base64
import javax.net.ssl.HostnameVerifier
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLException
import javax.net.ssl.X509TrustManager

/**
 * The one place this app opens a network connection.
 *
 * Policy (owner decision, 2026-11-24):
 *  - https is the default and is allowed to any host. When the pairing
 *    carried a certificate pin, the server's key must match it. The Mac
 *    serves a self-signed certificate, so the pin is the trust anchor.
 *    Without a pin the system certificate authorities decide.
 *  - Plain http is allowed only to a Tailscale address (100.64.0.0/10 or
 *    fd7a:115c:a1e0::/48, where WireGuard already encrypts the traffic) or
 *    to this device (loopback). Anything else is refused before a socket
 *    opens, because the bearer token would cross the network readable.
 *
 * Android's network security config cannot express an address range, so
 * res/xml/network_security_config.xml permits cleartext app-wide and this
 * file is the gate. TransportGateTest fails if any other main source opens
 * a connection itself.
 */
internal object HostPolicy {
    const val CLEARTEXT_REFUSED =
        "Plain http is only allowed to a Tailscale address (100.x.y.z) or to this device. " +
            "Use an https address, or connect to your Mac over Tailscale."
    const val INVALID_ADDRESS = "The server address must start with https:// or http:// and name a host."

    private val dottedQuad = Regex("""^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$""")
    private val ipv6Characters = Regex("""^[0-9a-fA-F:.]+$""")

    /**
     * Parses a strict IP literal without ever asking DNS. Short, decimal or
     * hex IPv4 forms ("127.1", "2130706433") are not literals here; they go
     * to the resolver like any other name and are judged by what it returns.
     */
    fun parseLiteral(host: String): InetAddress? {
        val bare = host.removePrefix("[").removeSuffix("]")
        dottedQuad.matchEntire(bare)?.let { match ->
            val parts = match.groupValues.drop(1).map { it.toInt() }
            if (parts.any { it > 255 }) return null
            return InetAddress.getByAddress(ByteArray(4) { parts[it].toByte() })
        }
        if (!bare.contains(':') || !ipv6Characters.matches(bare)) return null
        return try {
            InetAddress.getByName(bare)
        } catch (_: Exception) {
            null
        }
    }

    fun isCleartextAllowed(address: InetAddress): Boolean {
        val b = address.address
        return when (address) {
            is Inet4Address -> {
                val first = b[0].toInt() and 0xff
                val second = b[1].toInt() and 0xff
                first == 127 || (first == 100 && (second and 0xc0) == 0x40)
            }
            is Inet6Address -> {
                val loopback = b.take(15).all { it.toInt() == 0 } && b[15].toInt() == 1
                val tailscale = TAILSCALE_V6_PREFIX.indices.all { b[it] == TAILSCALE_V6_PREFIX[it] }
                loopback || tailscale
            }
            else -> false
        }
    }

    // fd7a:115c:a1e0::/48
    private val TAILSCALE_V6_PREFIX = byteArrayOf(0xfd.toByte(), 0x7a, 0x11, 0x5c, 0xa1.toByte(), 0xe0.toByte())
}

/**
 * Applies [HostPolicy] to [address] and returns the URL to dial. A plain
 * http name (a Tailscale MagicDNS name, for example) is resolved here and
 * every answer must be an allowed address; the returned URL then names the
 * checked address itself, so a second DNS answer cannot redirect the
 * connection after the check.
 */
internal fun resolveRoute(
    address: String,
    resolver: (String) -> List<InetAddress> = { InetAddress.getAllByName(it).toList() },
): URL {
    val uri = try {
        URI(address.trim())
    } catch (_: Exception) {
        throw ApiException(HostPolicy.INVALID_ADDRESS)
    }
    val host = uri.host?.takeIf { it.isNotBlank() } ?: throw ApiException(HostPolicy.INVALID_ADDRESS)
    when (uri.scheme?.lowercase()) {
        "https" -> return uri.toURL()
        "http" -> Unit
        else -> throw ApiException(HostPolicy.INVALID_ADDRESS)
    }
    val literal = HostPolicy.parseLiteral(host)
    if (literal != null) {
        if (!HostPolicy.isCleartextAllowed(literal)) throw ApiException(HostPolicy.CLEARTEXT_REFUSED)
        return uri.toURL()
    }
    val resolved = try {
        resolver(host)
    } catch (_: UnknownHostException) {
        throw ApiException("Could not find $host. Check the address, and that Tailscale is connected on this device.")
    }
    if (resolved.isEmpty() || !resolved.all(HostPolicy::isCleartextAllowed)) {
        throw ApiException(HostPolicy.CLEARTEXT_REFUSED)
    }
    val file = (uri.rawPath ?: "") + (uri.rawQuery?.let { "?$it" } ?: "")
    return URL("http", resolved.first().hostAddress, uri.port, file)
}

/**
 * A certificate pin in the pairing form `sha256/<base64>`: the SHA-256 of
 * the server certificate's SubjectPublicKeyInfo, the same value as an
 * HTTP public key pin.
 */
internal object SpkiPin {
    const val INVALID_PIN = "The certificate pin is not valid. Pair again with a new code from your Mac."
    const val PIN_MISMATCH =
        "This server's certificate does not match the Mac this device paired with. " +
            "Nothing was sent. Pair again with a new code from your Mac."
    const val UNTRUSTED_CERTIFICATE =
        "This server's certificate is not trusted and no certificate pin is saved for it. " +
            "Nothing was sent. Pair again with a new code from your Mac."
    const val TLS_FAILED = "The secure connection failed. Check the address and try again."

    private const val PREFIX = "sha256/"

    /**
     * Null for an absent pin. A pin that is present but malformed throws:
     * silently treating it as "no pin" would drop the check the pairing
     * asked for. Accepts standard or URL-safe base64, with or without
     * padding, percent-encoded or not.
     */
    fun parse(raw: String?): ByteArray? {
        val trimmed = raw?.trim().orEmpty()
        if (trimmed.isEmpty()) return null
        val decoded = if (trimmed.contains('%')) {
            try {
                // '+' is a base64 character here, not an encoded space.
                URLDecoder.decode(trimmed.replace("+", "%2B"), "UTF-8")
            } catch (_: Exception) {
                throw ApiException(INVALID_PIN)
            }
        } else {
            trimmed
        }
        if (!decoded.startsWith(PREFIX)) throw ApiException(INVALID_PIN)
        val body = decoded.substring(PREFIX.length).replace('-', '+').replace('_', '/').trimEnd('=')
        val bytes = try {
            Base64.getDecoder().decode(body)
        } catch (_: IllegalArgumentException) {
            throw ApiException(INVALID_PIN)
        }
        if (bytes.size != 32) throw ApiException(INVALID_PIN)
        return bytes
    }

    /** Canonical text for storage, or null when there is no pin. */
    fun normalize(raw: String?): String? = parse(raw)?.let(::format)

    fun format(digest: ByteArray): String = PREFIX + Base64.getEncoder().encodeToString(digest)

    fun of(certificate: X509Certificate): ByteArray =
        MessageDigest.getInstance("SHA-256").digest(certificate.publicKey.encoded)

    fun matches(certificate: X509Certificate, pin: ByteArray): Boolean = MessageDigest.isEqual(of(certificate), pin)
}

/** Trusts exactly the server whose leaf key matches the pin, and nothing else. */
private class PinnedTrustManager(private val pin: ByteArray) : X509TrustManager {
    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) {
        throw CertificateException("client certificates are not used")
    }

    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
        val leaf = chain?.firstOrNull() ?: throw CertificateException(SpkiPin.PIN_MISMATCH)
        if (!SpkiPin.matches(leaf, pin)) throw CertificateException(SpkiPin.PIN_MISMATCH)
    }

    override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
}

/**
 * Opens a connection to [address] under the transport policy. Callers use
 * [withCommandemConnection]; this is separate only so the policy can be
 * read in one place. Redirects are not followed: a redirect could name a
 * host the policy never checked.
 */
internal fun openCommandemConnection(address: String, pin: String?): HttpURLConnection {
    val pinBytes = SpkiPin.parse(pin)
    val connection = resolveRoute(address).openConnection() as HttpURLConnection
    connection.instanceFollowRedirects = false
    if (connection is HttpsURLConnection && pinBytes != null) {
        val context = SSLContext.getInstance("TLS")
        context.init(null, arrayOf(PinnedTrustManager(pinBytes)), null)
        connection.sslSocketFactory = context.socketFactory
        // A self-signed certificate for a Mac reached by a changing address
        // cannot carry a stable name, so identity is the pinned key. The
        // verifier checks that key again instead of accepting blindly.
        connection.hostnameVerifier = HostnameVerifier { _, session ->
            val leaf = try {
                session.peerCertificates.firstOrNull() as? X509Certificate
            } catch (_: Exception) {
                null
            }
            leaf != null && SpkiPin.matches(leaf, pinBytes)
        }
    }
    return connection
}

/**
 * Runs [block] on a policy-checked connection, closes it, and turns a TLS
 * failure into an [ApiException] that says what happened in plain words.
 */
internal inline fun <T> withCommandemConnection(
    address: String,
    pin: String?,
    block: (HttpURLConnection) -> T,
): T {
    val connection = openCommandemConnection(address, pin)
    try {
        return block(connection)
    } catch (error: SSLException) {
        throw ApiException(tlsFailureMessage(error, pinned = !pin.isNullOrBlank()))
    } finally {
        connection.disconnect()
    }
}

internal fun tlsFailureMessage(error: Throwable, pinned: Boolean): String {
    var cause: Throwable? = error
    var certificateProblem = false
    var depth = 0
    while (cause != null && depth < 8) {
        if (cause.message?.contains(SpkiPin.PIN_MISMATCH) == true) return SpkiPin.PIN_MISMATCH
        if (cause is CertificateException || cause is javax.net.ssl.SSLHandshakeException ||
            cause is javax.net.ssl.SSLPeerUnverifiedException
        ) {
            certificateProblem = true
        }
        cause = cause.cause
        depth++
    }
    return when {
        certificateProblem && pinned -> SpkiPin.PIN_MISMATCH
        certificateProblem -> SpkiPin.UNTRUSTED_CERTIFICATE
        else -> SpkiPin.TLS_FAILED
    }
}
