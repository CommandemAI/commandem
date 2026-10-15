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

    @SerialName("fleet_attention")
    val fleetAttention: List<FleetAttention>? = null,

    @SerialName("generated_at")
    val generatedAt: String,

    val idle: List<Idle>? = null,

    @SerialName("refresh_ms")
    val refreshMS: Long,

    @SerialName("review_total")
    val reviewTotal: Long,

    val stale: Boolean? = null,

    @SerialName("stale_seconds")
    val staleSeconds: Long? = null,

    val ts: String
)

@Serializable
data class Active (
    val action: ActiveAction? = null,

    @SerialName("attention_reason")
    val attentionReason: String? = null,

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

    @SerialName("pending_approvals")
    val pendingApprovals: Long? = null,

    val suggest: String,

    @SerialName("suggestion_text")
    val suggestionText: String? = null,

    val summary: String,
    val tags: String,
    val urgency: Long? = null,

    @SerialName("workbench_of")
    val workbenchOf: String? = null,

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

    @SerialName("attention_reason")
    val attentionReason: String? = null,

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

    @SerialName("pending_approvals")
    val pendingApprovals: Long? = null,

    val suggest: String,

    @SerialName("suggestion_text")
    val suggestionText: String? = null,

    val summary: String,
    val tags: String,
    val urgency: Long? = null,

    @SerialName("workbench_of")
    val workbenchOf: String? = null,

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
data class FleetAttention (
    val err: String? = null,
    val node: String,
    val phase: String,
    val project: String,
    val reason: String,
    val run: String,
    val task: String? = null
)

@Serializable
data class Idle (
    val action: IdleAction? = null,

    @SerialName("attention_reason")
    val attentionReason: String? = null,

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

    @SerialName("pending_approvals")
    val pendingApprovals: Long? = null,

    val suggest: String,

    @SerialName("suggestion_text")
    val suggestionText: String? = null,

    val summary: String,
    val tags: String,
    val urgency: Long? = null,

    @SerialName("workbench_of")
    val workbenchOf: String? = null,

    @SerialName("working_dir")
    val workingDir: String
)

@Serializable
data class IdleAction (
    val kind: String,
    val label: String? = null,
    val ref: String? = null
)
