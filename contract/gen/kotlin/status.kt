// To parse the JSON, install kotlin's serialization plugin and do:
//
// val json   = Json { allowStructuredMapKeys = true }
// val status = json.parse(Status.serializer(), jsonString)

package app.commandem.android.contract.status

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
    val generatedAt: String? = null,

    val idle: List<Idle>? = null,

    @SerialName("refresh_ms")
    val refreshMS: Long? = null,

    @SerialName("review_total")
    val reviewTotal: Long? = null,

    val stale: Boolean? = null,

    @SerialName("stale_seconds")
    val staleSeconds: Long? = null,

    val ts: String? = null
)

@Serializable
data class Active (
    val action: ActiveAction? = null,

    @SerialName("attention_reason")
    val attentionReason: String? = null,

    val bucket: String? = null,

    @SerialName("git_ahead")
    val gitAhead: Long? = null,

    @SerialName("git_behind")
    val gitBehind: Long? = null,

    @SerialName("git_branch")
    val gitBranch: String? = null,

    @SerialName("git_dirty")
    val gitDirty: Boolean? = null,

    val name: String? = null,

    @SerialName("pending_approvals")
    val pendingApprovals: Long? = null,

    val suggest: String? = null,

    @SerialName("suggestion_text")
    val suggestionText: String? = null,

    val summary: String? = null,
    val tags: String? = null,
    val urgency: Long? = null,

    @SerialName("workbench_of")
    val workbenchOf: String? = null,

    @SerialName("working_dir")
    val workingDir: String? = null
)

@Serializable
data class ActiveAction (
    val kind: String? = null,
    val label: String? = null,
    val ref: String? = null
)

@Serializable
data class Attention (
    val action: AttentionAction? = null,

    @SerialName("attention_reason")
    val attentionReason: String? = null,

    val bucket: String? = null,

    @SerialName("git_ahead")
    val gitAhead: Long? = null,

    @SerialName("git_behind")
    val gitBehind: Long? = null,

    @SerialName("git_branch")
    val gitBranch: String? = null,

    @SerialName("git_dirty")
    val gitDirty: Boolean? = null,

    val name: String? = null,

    @SerialName("pending_approvals")
    val pendingApprovals: Long? = null,

    val suggest: String? = null,

    @SerialName("suggestion_text")
    val suggestionText: String? = null,

    val summary: String? = null,
    val tags: String? = null,
    val urgency: Long? = null,

    @SerialName("workbench_of")
    val workbenchOf: String? = null,

    @SerialName("working_dir")
    val workingDir: String? = null
)

@Serializable
data class AttentionAction (
    val kind: String? = null,
    val label: String? = null,
    val ref: String? = null
)

@Serializable
data class FleetAttention (
    val err: String? = null,
    val node: String? = null,
    val phase: String? = null,
    val project: String? = null,
    val reason: String? = null,
    val run: String? = null,
    val task: String? = null
)

@Serializable
data class Idle (
    val action: IdleAction? = null,

    @SerialName("attention_reason")
    val attentionReason: String? = null,

    val bucket: String? = null,

    @SerialName("git_ahead")
    val gitAhead: Long? = null,

    @SerialName("git_behind")
    val gitBehind: Long? = null,

    @SerialName("git_branch")
    val gitBranch: String? = null,

    @SerialName("git_dirty")
    val gitDirty: Boolean? = null,

    val name: String? = null,

    @SerialName("pending_approvals")
    val pendingApprovals: Long? = null,

    val suggest: String? = null,

    @SerialName("suggestion_text")
    val suggestionText: String? = null,

    val summary: String? = null,
    val tags: String? = null,
    val urgency: Long? = null,

    @SerialName("workbench_of")
    val workbenchOf: String? = null,

    @SerialName("working_dir")
    val workingDir: String? = null
)

@Serializable
data class IdleAction (
    val kind: String? = null,
    val label: String? = null,
    val ref: String? = null
)
