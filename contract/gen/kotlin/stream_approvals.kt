// To parse the JSON, install kotlin's serialization plugin and do:
//
// val json            = Json { allowStructuredMapKeys = true }
// val streamApprovals = json.parse(StreamApprovals.serializer(), jsonString)

package app.commandem.android.contract.stream_approvals

import kotlinx.serialization.*
import kotlinx.serialization.json.*
import kotlinx.serialization.descriptors.*
import kotlinx.serialization.encoding.*

/**
 * NDJSON line carrying the full pending tool-approval list
 * (internal/stream.Encoder.Approvals). Generated from
 * internal/contract.StreamApprovalsEvent; do not hand-edit.
 */
@Serializable
data class StreamApprovals (
    val event: String? = null,
    val items: List<Item>? = null,
    val ts: String? = null
)

@Serializable
data class Item (
    @SerialName("approval_reason")
    val approvalReason: String? = null,

    @SerialName("approval_source")
    val approvalSource: String? = null,

    @SerialName("args_hash")
    val argsHash: String? = null,

    @SerialName("argv_hash")
    val argvHash: String? = null,

    @SerialName("created_at")
    val createdAt: String? = null,

    val diff: String? = null,

    @SerialName("expires_at")
    val expiresAt: String? = null,

    val id: String? = null,
    val incognito: Boolean? = null,
    val kind: String? = null,
    val nonce: String? = null,

    @SerialName("owner_pid")
    val ownerPID: Long? = null,

    val pattern: String? = null,

    @SerialName("preference_key")
    val preferenceKey: String? = null,

    val preview: String? = null,

    @SerialName("proc_started")
    val procStarted: String? = null,

    val project: String? = null,

    @SerialName("run_id")
    val runID: String? = null,

    val socket: String? = null,
    val tool: String? = null
)
