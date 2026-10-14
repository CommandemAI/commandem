package app.commandem.android.data

import java.time.Instant
import java.time.format.DateTimeParseException

/**
 * Go's zero `time.Time` marshals to RFC3339 as `"0001-01-01T00:00:00Z"`
 * (year 1, not JSON `null`) -- e.g. a timestamp field the server hasn't
 * populated yet. [parseGoInstant] treats that sentinel, and any blank or
 * absent value, as "unknown" rather than as a real (nonsensical) point in
 * time.
 *
 * This mirrors the iOS app's `parseRFC3339` (ios/Sources/Models.swift),
 * whose own comment states the identical contract: "a missing/zero time
 * ... -> nil". CLAUDE.md's contract-resilience section documents the same
 * Go-side fact for every RFC3339 field the core emits, so this helper is
 * meant to be reused by every future wire type that carries a timestamp,
 * not just the status response.
 */
internal fun parseGoInstant(raw: String?): Instant? {
    if (raw.isNullOrBlank() || raw.startsWith("0001-01-01")) return null
    return try {
        Instant.parse(raw)
    } catch (_: DateTimeParseException) {
        null
    }
}
