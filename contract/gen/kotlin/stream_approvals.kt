// To parse the JSON, install kotlin's serialization plugin and do:
//
// val json            = Json { allowStructuredMapKeys = true }
// val streamApprovals = json.parse(StreamApprovals.serializer(), jsonString)

package app.commandem.contract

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
    val event: String,
    val items: List<Item>? = null,
    val ts: String
)

@Serializable
data class Item (
    @SerialName("args_hash")
    val argsHash: String? = null,

    @SerialName("argv_hash")
    val argvHash: String? = null,

    @SerialName("created_at")
    val createdAt: String,

    val diff: String? = null,

    @SerialName("expires_at")
    val expiresAt: String? = null,

    val id: String,
    val incognito: Boolean? = null,
    val kind: String? = null,
    val nonce: String? = null,

    @SerialName("owner_pid")
    val ownerPID: Long,

    val pattern: String? = null,
    val preview: String,

    @SerialName("proc_started")
    val procStarted: String? = null,

    val project: String,

    @SerialName("run_id")
    val runID: String? = null,

    val socket: String,
    val tool: String
)
