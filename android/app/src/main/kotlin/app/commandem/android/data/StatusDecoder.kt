package app.commandem.android.data

import app.commandem.android.contract.status.Active
import app.commandem.android.contract.status.Attention
import app.commandem.android.contract.status.Idle
import app.commandem.android.contract.status.Status
import app.commandem.android.model.Bucket
import app.commandem.android.model.Project
import app.commandem.android.model.StatusResponse

/** Canonical generated wire records, mapped into presentation buckets. */
object StatusDecoder {
    fun decode(raw: String): StatusResponse {
        val wire = lenientApiJson.decodeFromString(Status.serializer(), raw)
        return StatusResponse(
            attention = wire.attention.orEmpty().map { it.toDomain() },
            active = wire.active.orEmpty().map { it.toDomain() },
            idle = wire.idle.orEmpty().map { it.toDomain() },
            fetchedAt = parseGoInstant(wire.ts),
            refreshMs = wire.refreshMS,
            reviewTotal = wire.reviewTotal?.toInt() ?: 0,
        )
    }

    private fun Attention.toDomain() = project(
        name, workingDir, bucket, summary, tags, suggest, gitBranch,
        gitDirty, gitAhead, gitBehind, Bucket.ATTENTION,
    )

    private fun Active.toDomain() = project(
        name, workingDir, bucket, summary, tags, suggest, gitBranch,
        gitDirty, gitAhead, gitBehind, Bucket.ACTIVE,
    )

    private fun Idle.toDomain() = project(
        name, workingDir, bucket, summary, tags, suggest, gitBranch,
        gitDirty, gitAhead, gitBehind, Bucket.IDLE,
    )

    private fun project(
        name: String?, workingDir: String?, bucket: String?, summary: String?,
        tags: String?, suggest: String?, gitBranch: String?, gitDirty: Boolean?,
        gitAhead: Long?, gitBehind: Long?, fallback: Bucket,
    ) = Project(
        name = name.orEmpty(), workingDir = workingDir,
        bucket = when (bucket.orEmpty()) {
            "attention" -> Bucket.ATTENTION
            "active" -> Bucket.ACTIVE
            "idle" -> Bucket.IDLE
            "" -> fallback
            else -> Bucket.UNKNOWN
        },
        summary = summary.orEmpty(), tags = tags, suggest = suggest,
        gitBranch = gitBranch, gitDirty = gitDirty ?: false,
        gitAhead = gitAhead?.toInt() ?: 0, gitBehind = gitBehind?.toInt() ?: 0,
    )
}
