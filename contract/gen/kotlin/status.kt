// To parse the JSON, install kotlin's serialization plugin and do:
//
// val json   = Json { allowStructuredMapKeys = true }
// val status = json.parse(Status.serializer(), jsonString)

package app.commandem.contract

import kotlinx.serialization.*
import kotlinx.serialization.json.*
import kotlinx.serialization.descriptors.*
import kotlinx.serialization.encoding.*

/**
 * Body of GET /api/status: every registered project, attention-bucketed. Generated from
 * internal/contract.StatusResponse by `go generate ./internal/contract/...`; do not
 * hand-edit.
 */
@Serializable
data class Status (
    val active: List<Active>? = null,
    val attention: List<Attention>? = null,
    val idle: List<Idle>? = null,

    @SerialName("refresh_ms")
    val refreshMS: Long,

    val ts: String
)

@Serializable
data class Active (
    val action: ActiveAction? = null,
    val bucket: String,

    @SerialName("git_ahead")
    val gitAhead: Long? = null,

    @SerialName("git_behind")
    val gitBehind: Long? = null,

    @SerialName("git_branch")
    val gitBranch: String? = null,

    @SerialName("git_dirty")
    val gitDirty: Boolean? = null,

    val name: String,
    val suggest: String,

    @SerialName("suggestion_text")
    val suggestionText: String? = null,

    val summary: String,
    val tags: String,

    @SerialName("working_dir")
    val workingDir: String
)

@Serializable
data class ActiveAction (
    val kind: String,
    val label: String? = null,
    val ref: String? = null
)

@Serializable
data class Attention (
    val action: AttentionAction? = null,
    val bucket: String,

    @SerialName("git_ahead")
    val gitAhead: Long? = null,

    @SerialName("git_behind")
    val gitBehind: Long? = null,

    @SerialName("git_branch")
    val gitBranch: String? = null,

    @SerialName("git_dirty")
    val gitDirty: Boolean? = null,

    val name: String,
    val suggest: String,

    @SerialName("suggestion_text")
    val suggestionText: String? = null,

    val summary: String,
    val tags: String,

    @SerialName("working_dir")
    val workingDir: String
)

@Serializable
data class AttentionAction (
    val kind: String,
    val label: String? = null,
    val ref: String? = null
)

@Serializable
data class Idle (
    val action: IdleAction? = null,
    val bucket: String,

    @SerialName("git_ahead")
    val gitAhead: Long? = null,

    @SerialName("git_behind")
    val gitBehind: Long? = null,

    @SerialName("git_branch")
    val gitBranch: String? = null,

    @SerialName("git_dirty")
    val gitDirty: Boolean? = null,

    val name: String,
    val suggest: String,

    @SerialName("suggestion_text")
    val suggestionText: String? = null,

    val summary: String,
    val tags: String,

    @SerialName("working_dir")
    val workingDir: String
)

@Serializable
data class IdleAction (
    val kind: String,
    val label: String? = null,
    val ref: String? = null
)
