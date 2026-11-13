// To parse the JSON, install kotlin's serialization plugin and do:
//
// val json  = Json { allowStructuredMapKeys = true }
// val inbox = json.parse(Inbox.serializer(), jsonString)

package app.commandem.android.contract.inbox

import kotlinx.serialization.*
import kotlinx.serialization.json.*
import kotlinx.serialization.descriptors.*
import kotlinx.serialization.encoding.*

/**
 * Body of GET /api/inbox: the unified, urgency-ranked review inbox. Generated from
 * internal/contract.InboxResponse by `go generate ./internal/contract/...`; do not
 * hand-edit.
 */
@Serializable
data class Inbox (
    @SerialName("by_kind")
    val byKind: JsonObject? = null,

    val complete: Boolean? = null,
    val items: List<Item>? = null,

    @SerialName("source_health")
    val sourceHealth: JsonObject? = null,

    val total: Long? = null
)

@Serializable
data class Item (
    val action: String? = null,
    val age: String? = null,
    val count: Long? = null,
    val created: String? = null,
    val detail: String? = null,
    val episode: String? = null,
    val failure: Failure? = null,

    @SerialName("failure_signature")
    val failureSignature: String? = null,

    @SerialName("group_id")
    val groupID: String? = null,

    val kind: String? = null,
    val node: String? = null,
    val notify: Boolean? = null,

    @SerialName("privacy_recovery")
    val privacyRecovery: PrivacyRecovery? = null,

    val project: String? = null,
    val ref: String? = null,
    val risk: Long? = null,

    @SerialName("risk_why")
    val riskWhy: String? = null,

    @SerialName("run_ids")
    val runIDS: List<String>? = null,

    @SerialName("swarm_id")
    val swarmID: String? = null,

    val title: String? = null,
    val urgency: Long? = null,
    val url: String? = null
)

@Serializable
data class Failure (
    val action: String? = null,
    val file: String? = null,
    val kind: String? = null,
    val line: Long? = null,
    val message: String? = null
)

@Serializable
data class PrivacyRecovery (
    val descriptor: Descriptor? = null,
    val publication: String? = null,
    val reason: String? = null,

    @SerialName("review_state")
    val reviewState: String? = null,

    @SerialName("reviewed_at")
    val reviewedAt: String? = null
)

@Serializable
data class Descriptor (
    @SerialName("audit_failed")
    val auditFailed: Boolean? = null,

    @SerialName("created_at")
    val createdAt: String? = null,

    val id: String? = null,
    val kind: String? = null,
    val project: String? = null,
    val retention: String? = null,

    @SerialName("schema_version")
    val schemaVersion: Long? = null,

    val scope: String? = null
)
