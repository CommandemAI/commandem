// To parse the JSON, install kotlin's serialization plugin and do:
//
// val json                 = Json { allowStructuredMapKeys = true }
// val streamAttentionLeave = json.parse(StreamAttentionLeave.serializer(), jsonString)

package app.commandem.android.contract.stream_attention_leave

import kotlinx.serialization.*
import kotlinx.serialization.json.*
import kotlinx.serialization.descriptors.*
import kotlinx.serialization.encoding.*

/**
 * NDJSON line emitted when a project leaves the attention bucket
 * (internal/stream.Encoder.AttentionLeave). Generated from
 * internal/contract.StreamAttentionLeaveEvent; do not hand-edit.
 */
@Serializable
data class StreamAttentionLeave (
    val event: String? = null,
    val project: String? = null,
    val ts: String? = null
)
