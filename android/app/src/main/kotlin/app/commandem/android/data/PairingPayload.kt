package app.commandem.android.data

/**
 * Parses a scanned `commandem://pair?u=<url>&c=<code>` QR payload (or the
 * `<url>/pair?c=<code>` web form of `commandem pair --web`) --
 * exactly what `commandem pair` encodes into its QR (cmd/commandem/pair.go's
 * cmdPair: `fmt.Sprintf("commandem://pair?u=%s&c=%s", url, code)`, NOT
 * percent-encoded). Mirrors ios/Sources/ChatModels.swift's `PairingPayload`,
 * pure so it is testable without a camera.
 *
 * Deliberately hand-parsed rather than `java.net.URI`: the embedded `url`
 * value is itself a full `http://host:port` URL and is not percent-encoded
 * by the Go side, which a strict URI parser can reject or mis-split on the
 * nested "://". A plain `key=value` split over `&` matches what is actually
 * on the wire.
 *
 * `pin=sha256/<base64>` is optional: the SPKI SHA-256 of the Mac's
 * self-signed certificate. Pairing links made before it existed have none.
 * Only the first `=` splits a pair, so base64 padding survives.
 */
data class PairingPayload(val url: String, val code: String, val pin: String? = null) {
    companion object {
        private const val PREFIX = "commandem://pair?"

        private const val WEB_MARKER = "/pair?"

        fun parse(scanned: String): PairingPayload? {
            val trimmed = scanned.trim()
            if (trimmed.startsWith(PREFIX)) return fromQuery(trimmed.substring(PREFIX.length), null)
            // The web form `commandem pair --web` prints: <url>/pair?c=<code>
            // [&pin=...]. The server address is everything before "/pair?".
            if (trimmed.startsWith("https://") || trimmed.startsWith("http://")) {
                val at = trimmed.indexOf(WEB_MARKER)
                if (at < 0) return null
                val base = trimmed.substring(0, at)
                if (base.substringAfter("://").isBlank()) return null
                return fromQuery(trimmed.substring(at + WEB_MARKER.length), base)
            }
            return null
        }

        private fun fromQuery(query: String, webBase: String?): PairingPayload? {
            if (query.isBlank()) return null
            var url: String? = null
            var code: String? = null
            var pin: String? = null
            for (pair in query.split("&")) {
                val idx = pair.indexOf('=')
                if (idx <= 0) continue
                when (pair.substring(0, idx)) {
                    "u" -> url = pair.substring(idx + 1)
                    "c" -> code = pair.substring(idx + 1)
                    "pin" -> pin = pair.substring(idx + 1)
                }
            }
            if (webBase != null) url = webBase
            val u = url?.takeIf { it.isNotBlank() } ?: return null
            val c = code?.takeIf { it.isNotBlank() } ?: return null
            return PairingPayload(u, c, pin?.takeIf { it.isNotBlank() })
        }
    }
}
