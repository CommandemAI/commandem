package app.commandem.android.model

import java.time.Instant

/**
 * One registered project as the attention-bucketed status view renders it.
 *
 * Mirrors the Mac/CLI/iOS apps' shared view of a project (ios/Sources/
 * Models.swift's `Project`, itself decoding the Go core's `webProjectJSON`
 * in cmd/commandem/web.go). The bucket, summary and suggest string are all
 * computed GO-SIDE (rules.Bucket / rules.Suggest) -- this app, like the Mac
 * and iOS shells, renders what the core decided and owns no attention
 * policy of its own (CLAUDE.md: "the shell renders the grouping rather
 * than re-deriving it").
 *
 * This is a DOMAIN type, deliberately decoupled from the wire JSON shape
 * (see data/WireTypes.kt). That split is the "one small interface that
 * generated types can replace" boundary docs/design-client-architecture.md
 * calls for: once the versioned API contract generates real Kotlin types,
 * only the data layer needs to change -- every screen keeps reading this
 * shape.
 */
data class Project(
    val name: String,
    val workingDir: String?,
    val bucket: Bucket,
    val summary: String,
    val tags: String?,
    val suggest: String?,
    val gitBranch: String?,
    val gitDirty: Boolean,
    val gitAhead: Int,
    val gitBehind: Int,
)

/**
 * The three attention buckets the Go core sorts a project into
 * (`rules.Bucket`), plus UNKNOWN for a bucket string this client doesn't
 * recognize yet (a forward-compatible default, never a crash).
 */
enum class Bucket { ATTENTION, ACTIVE, IDLE, UNKNOWN }

/** Domain-level decode of a GET /api/status response (webStatusResponse). */
data class StatusResponse(
    val attention: List<Project>,
    val active: List<Project>,
    val idle: List<Project>,
    // Go's zero time.Time ("0001-01-01T00:00:00Z") decodes to null here,
    // same contract as ios/Sources/Models.swift's parseRFC3339.
    val fetchedAt: Instant?,
    val refreshMs: Long?,
)
