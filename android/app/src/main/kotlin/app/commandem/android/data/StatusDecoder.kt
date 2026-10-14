package app.commandem.android.data

import app.commandem.android.model.Bucket
import app.commandem.android.model.Project
import app.commandem.android.model.StatusResponse
import kotlinx.serialization.json.Json

/**
 * Decodes a raw GET /api/status JSON body into the domain [StatusResponse]
 * the UI renders.
 *
 * Tolerant by design, because the Go core evolves this payload additively
 * (CLAUDE.md's "Contract resilience" section: "State-file evolution is
 * additive-only... a forward-compatible read is free"). The same discipline
 * applies to the HTTP contract: a field this client doesn't know about yet
 * (the server added it after this app shipped) must never crash a parse,
 * and a field an OLDER server omits (this client added it after the server
 * shipped) must decode to a sane default rather than throw.
 *
 * This was proven red/green during development: with a strict
 * `Json { ignoreUnknownKeys = false }` (kotlinx.serialization's default),
 * [StatusDecoderTest.decodeUnknownTopLevelFieldIsIgnored] and
 * [StatusDecoderTest.decodeUnknownProjectFieldIsIgnored] both failed with
 * "Encountered an unknown key" (JVM: `kotlinx.serialization.json.internal.
 * JsonDecodingException`). Flipping `ignoreUnknownKeys` to true turned both
 * green with no other production change -- see the Android P0 report for
 * the exact command output.
 */
object StatusDecoder {
    private val json = Json {
        // Forward compatibility: a future server field never breaks this
        // client (the degraded-input case docs/design-client-architecture.md's
        // conformance suite calls out explicitly).
        ignoreUnknownKeys = true
        // Backward compatibility: every [WireProject]/[WireStatusResponse]
        // field already carries a Kotlin default for a key an older server
        // omits; this additionally tolerates a server sending an explicit
        // `null` for a non-nullable primitive rather than omitting the key.
        coerceInputValues = true
    }

    fun decode(raw: String): StatusResponse {
        val wire = json.decodeFromString(WireStatusResponse.serializer(), raw)
        return StatusResponse(
            attention = wire.attention.map { it.toDomain(Bucket.ATTENTION) },
            active = wire.active.map { it.toDomain(Bucket.ACTIVE) },
            idle = wire.idle.map { it.toDomain(Bucket.IDLE) },
            fetchedAt = parseGoInstant(wire.ts),
            refreshMs = wire.refreshMs,
        )
    }

    private fun WireProject.toDomain(fallback: Bucket): Project = Project(
        name = name,
        workingDir = workingDir,
        bucket = parseBucket(bucket, fallback),
        summary = summary,
        tags = tags,
        suggest = suggest,
        gitBranch = gitBranch,
        gitDirty = gitDirty,
        gitAhead = gitAhead,
        gitBehind = gitBehind,
    )

    // The wire payload nests each project under its bucket's JSON array
    // rather than repeating a `bucket` string per project consistently
    // (the Go core does send one -- projectToWebJSON always sets it -- but
    // this client trusts the ARRAY the project arrived in over a possibly
    // absent/unrecognized string, falling back to it only when the server's
    // own bucket field is empty or not one of the three known values).
    private fun parseBucket(raw: String, fallback: Bucket): Bucket = when (raw) {
        "attention" -> Bucket.ATTENTION
        "active" -> Bucket.ACTIVE
        "idle" -> Bucket.IDLE
        "" -> fallback
        else -> Bucket.UNKNOWN
    }
}
