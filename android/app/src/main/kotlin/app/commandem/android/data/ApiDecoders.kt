package app.commandem.android.data

import app.commandem.android.model.Bucket
import app.commandem.android.model.InboxItem
import app.commandem.android.model.InboxResponse
import app.commandem.android.model.ProjectCheck
import app.commandem.android.model.ProjectDetail
import app.commandem.android.model.QueueResponse
import app.commandem.android.model.Run
import kotlinx.serialization.json.Json

/**
 * The same tolerant-decode policy [StatusDecoder] documents in full --
 * ignore a field this client doesn't know about yet, and accept an
 * explicit JSON `null` for a field this client's wire type declares
 * non-nullable with a default. Shared across the P1 endpoints added
 * alongside /api/status so a future server change only needs the same
 * red/green proof once per new field, not once per decoder.
 */
internal val lenientApiJson = Json {
    ignoreUnknownKeys = true
    coerceInputValues = true
}

/** Decodes a raw GET /api/inbox JSON body into the domain [InboxResponse]. */
object InboxDecoder {
    fun decode(raw: String): InboxResponse {
        val wire = lenientApiJson.decodeFromString(WireInboxResponse.serializer(), raw)
        return InboxResponse(
            items = wire.items.map { it.toDomain() },
            total = wire.total,
            byKind = wire.byKind,
        )
    }

    private fun WireInboxItem.toDomain() = InboxItem(
        kind = kind,
        urgency = urgency,
        project = project,
        title = title,
        detail = detail,
        ref = ref,
        action = action,
        url = url,
        age = age,
        created = parseGoInstant(created),
        node = node,
        risk = risk,
        riskWhy = riskWhy,
    )
}

/** Decodes a raw GET /api/queue JSON body into the domain [QueueResponse]. */
object QueueDecoder {
    fun decode(raw: String): QueueResponse {
        val wire = lenientApiJson.decodeFromString(WireQueueResponse.serializer(), raw)
        return QueueResponse(
            runs = wire.runs.map { it.toDomain() },
            total = wire.total,
            counts = wire.counts,
        )
    }

    private fun WireRun.toDomain() = Run(
        runId = runId,
        project = project,
        task = task,
        phase = phase,
        kind = kind,
        account = account,
        err = err,
        outTokens = outTokens,
        startedAt = parseGoInstant(startedAt),
        live = live,
        node = node,
        swarmId = swarmId,
        swarmWorker = swarmWorker,
    )
}

/** Decodes a raw GET /api/project JSON body into the domain [ProjectDetail]. */
object ProjectDetailDecoder {
    fun decode(raw: String): ProjectDetail {
        val wire = lenientApiJson.decodeFromString(WireProjectDetail.serializer(), raw)
        return ProjectDetail(
            name = wire.name,
            workingDir = wire.workingDir,
            bucket = parseProjectDetailBucket(wire.bucket),
            summary = wire.summary,
            suggest = wire.suggest,
            gitBranch = wire.gitBranch,
            gitDirty = wire.gitDirty,
            gitAhead = wire.gitAhead,
            gitBehind = wire.gitBehind,
            checks = wire.checks.map { ProjectCheck(it.name, it.ok) },
        )
    }

    // /api/project has no array-membership fallback the way /api/status'
    // three buckets give StatusDecoder.parseBucket one -- this endpoint
    // returns exactly one project, so an empty/unrecognized bucket string
    // decodes to UNKNOWN rather than guessing a default.
    private fun parseProjectDetailBucket(raw: String): Bucket = when (raw) {
        "attention" -> Bucket.ATTENTION
        "active" -> Bucket.ACTIVE
        "idle" -> Bucket.IDLE
        else -> Bucket.UNKNOWN
    }
}
