package app.commandem.android.data

/**
 * Parses a scanned `commandem://pair?u=<url>&c=<code>` QR payload --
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
 */
data class PairingPayload(val url: String, val code: String) {
    companion object {
        private const val PREFIX = "commandem://pair?"

        fun parse(scanned: String): PairingPayload? {
            val trimmed = scanned.trim()
            if (!trimmed.startsWith(PREFIX)) return null
            val query = trimmed.substring(PREFIX.length)
            if (query.isBlank()) return null
            var url: String? = null
            var code: String? = null
            for (pair in query.split("&")) {
                val idx = pair.indexOf('=')
                if (idx <= 0) continue
                when (pair.substring(0, idx)) {
                    "u" -> url = pair.substring(idx + 1)
                    "c" -> code = pair.substring(idx + 1)
                }
            }
            val u = url?.takeIf { it.isNotBlank() } ?: return null
            val c = code?.takeIf { it.isNotBlank() } ?: return null
            return PairingPayload(u, c)
        }
    }
}
