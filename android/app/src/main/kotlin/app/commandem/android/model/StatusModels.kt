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
 * This is a presentation type, deliberately decoupled from the canonical
 * generated wire records. The data layer converts timestamps and buckets;
 * screens keep using these domain values instead of duplicating payloads.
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
    val reviewTotal: Int = 0,
)

/**
 * One item in the unified review inbox (GET /api/inbox, mirroring
 * `commandem inbox --json` / cmd/commandem/web_inbox.go's `gatherInbox`).
 * [age] is already a human-readable string the Go core formats
 * server-side ("2h ago") -- this client renders it, it does not
 * re-derive it (the same "shell owns no business logic" contract
 * [Project.suggest] follows).
 */
data class InboxItem(
    val kind: String,
    val urgency: Int,
    val project: String,
    val title: String,
    val detail: String?,
    val ref: String,
    val action: String,
    val url: String?,
    val age: String?,
    val created: Instant?,
    val node: String?,
    val risk: Int?,
    val riskWhy: String?,
)

/** Domain-level decode of a GET /api/inbox response. */
data class InboxResponse(
    val items: List<InboxItem>,
    val total: Int,
    val byKind: Map<String, Int>,
)

/**
 * One agent run as the queue monitor renders it (GET /api/queue,
 * `webRunJSON` in cmd/commandem/web.go). [phase] is one of the Go core's
 * `agents.Phase` wire strings (queued/planning/awaiting-approval/
 * awaiting_context_review/executing/waiting_quota/done/failed/killed);
 * an unrecognized value is rendered via its raw string rather than
 * dropped (forward-compatible, same discipline as [Bucket.UNKNOWN]).
 */
data class Run(
    val runId: String,
    val project: String,
    val task: String,
    val phase: String,
    val kind: String?,
    val account: String?,
    val err: String?,
    val outTokens: Long,
    val startedAt: Instant?,
    val live: String?,
    val node: String?,
    val swarmId: String?,
    val swarmWorker: String?,
)

/**
 * Domain-level decode of a GET /api/queue response. [total]/[counts] are
 * the FULL fleet-wide counts (local + remote, every phase) even though
 * [runs] itself is capped server-side to the requested `?limit=N` of
 * terminal (done/failed/killed) runs -- in-flight runs are never capped.
 * See android/README.md's paging note.
 */
data class QueueResponse(
    val runs: List<Run>,
    val total: Int,
    val counts: Map<String, Int>,
    /** Finished-run receipts (GET /api/queue `receipts`); the Diff section lists their branches. */
    val receipts: List<RunReceipt> = emptyList(),
)

/** One named check result on a project's detail view. */
data class ProjectCheck(val name: String, val ok: Boolean)

/** Domain-level decode of a GET /api/project?name=... response. */
data class ProjectDetail(
    val name: String,
    val workingDir: String?,
    val bucket: Bucket,
    val summary: String,
    val suggest: String?,
    val gitBranch: String?,
    val gitDirty: Boolean,
    val gitAhead: Int,
    val gitBehind: Int,
    val checks: List<ProjectCheck>,
)
