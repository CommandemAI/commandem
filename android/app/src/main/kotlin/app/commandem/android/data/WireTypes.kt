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
