package app.commandem.android.data

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

/**
 * Wire shapes for GET /api/status, mirroring `cmd/commandem/web.go`'s
 * `webProjectJSON` / `webStatusResponse` field-for-field (and the iOS app's
 * already-reverse-engineered ios/Sources/Models.swift `Project` /
 * `StatusResponse`, which decodes the same payload).
 *
 * These are NOT the domain model the UI renders (see model/StatusModels.kt)
 * -- keeping the wire shape in its own file, with every field defaulted, is
 * the seam the versioned API contract Mission replaces wholesale with
 * generated types, without the UI or the decoder's callers changing.
 *
 * Every field carries a Kotlin default so a server that omits a key (Go's
 * `omitempty` on git_branch/git_dirty/git_ahead/git_behind -- a project with
 * no git repo, e.g. a folder-scoped Documents/Simple workspace, sends none
 * of those four keys at all) decodes cleanly instead of failing.
 */
@Serializable
internal data class WireProject(
    val name: String,
    @SerialName("working_dir") val workingDir: String? = null,
    val bucket: String = "",
    val summary: String = "",
    val tags: String? = null,
    val suggest: String? = null,
    @SerialName("git_branch") val gitBranch: String? = null,
    @SerialName("git_dirty") val gitDirty: Boolean = false,
    @SerialName("git_ahead") val gitAhead: Int = 0,
    @SerialName("git_behind") val gitBehind: Int = 0,
)

@Serializable
internal data class WireStatusResponse(
    val attention: List<WireProject> = emptyList(),
    val active: List<WireProject> = emptyList(),
    val idle: List<WireProject> = emptyList(),
    val ts: String? = null,
    @SerialName("refresh_ms") val refreshMs: Long? = null,
)

/**
 * Wire shape for one GET /api/inbox item, mirroring `cmd/commandem/
 * inbox.go`'s `inboxItem` (and the already-reverse-engineered
 * ios/Sources/ChatModels.swift `RemoteInboxItem`, which decodes the same
 * payload). `created` carries the same Go zero-time sentinel as /api/status'
 * `ts` -- Go's `encoding/json` `omitempty` does not actually omit a
 * non-pointer `time.Time` field (a well-known stdlib gotcha: the
 * reflect-based omitempty check only applies to strings/slices/maps/
 * pointers/interfaces/basic types), so a zero `created` is sent as the
 * literal string `"0001-01-01T00:00:00Z"` and must go through
 * [parseGoInstant] like every other timestamp field in this app.
 */
@Serializable
internal data class WireInboxItem(
    val kind: String = "",
    val urgency: Int = 0,
    val project: String = "",
    val title: String = "",
    val detail: String? = null,
    val ref: String = "",
    val action: String = "",
    val url: String? = null,
    val age: String? = null,
    val created: String? = null,
    val node: String? = null,
    val risk: Int? = null,
    @SerialName("risk_why") val riskWhy: String? = null,
)

@Serializable
internal data class WireInboxResponse(
    val items: List<WireInboxItem> = emptyList(),
    val total: Int = 0,
    @SerialName("by_kind") val byKind: Map<String, Int> = emptyMap(),
)

/** Wire shape for one GET /api/queue run, mirroring `webRunJSON`. */
@Serializable
internal data class WireRun(
    @SerialName("run_id") val runId: String = "",
    val project: String = "",
    val task: String = "",
    val phase: String = "",
    val kind: String? = null,
    val account: String? = null,
    val err: String? = null,
    @SerialName("out_tokens") val outTokens: Long = 0,
    @SerialName("started_at") val startedAt: String? = null,
    val live: String? = null,
    val node: String? = null,
    @SerialName("swarm_id") val swarmId: String? = null,
    @SerialName("swarm_worker") val swarmWorker: String? = null,
)

/** Wire shape for GET /api/queue, mirroring `webQueueResponse`. */
@Serializable
internal data class WireQueueResponse(
    val runs: List<WireRun> = emptyList(),
    val total: Int = 0,
    val counts: Map<String, Int> = emptyMap(),
)

/** Wire shape for one `checks` entry on GET /api/project. */
@Serializable
internal data class WireCheck(
    val name: String = "",
    val ok: Boolean = false,
)

/** Wire shape for GET /api/project, mirroring `webProjectDetailJSON`. */
@Serializable
internal data class WireProjectDetail(
    val name: String = "",
    @SerialName("working_dir") val workingDir: String? = null,
    val bucket: String = "",
    val summary: String = "",
    val suggest: String? = null,
    @SerialName("git_branch") val gitBranch: String? = null,
    @SerialName("git_dirty") val gitDirty: Boolean = false,
    @SerialName("git_ahead") val gitAhead: Int = 0,
    @SerialName("git_behind") val gitBehind: Int = 0,
    val checks: List<WireCheck> = emptyList(),
)

/** Wire shape POSTed to /api/dispatch, mirroring `webDispatchRequest`. */
@Serializable
internal data class WireDispatchRequest(
    val action: String,
    val project: String? = null,
    val flags: Map<String, String>? = null,
)

/**
 * Wire shape of a /api/dispatch (and /api/inbox/decision) response,
 * mirroring `webDispatchResponse`. A non-OK response with no `error` body
 * (rare; `handleDispatch` always sets one on failure) still decodes
 * cleanly via the field defaults below.
 */
@Serializable
internal data class WireDispatchResponse(
    val ok: Boolean = false,
    val error: String? = null,
)
