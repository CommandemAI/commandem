// To parse the JSON, install kotlin's serialization plugin and do:
//
// val json                 = Json { allowStructuredMapKeys = true }
// val streamAttentionEnter = json.parse(StreamAttentionEnter.serializer(), jsonString)

package app.commandem.android.contract.stream_attention_enter

import kotlinx.serialization.*
import kotlinx.serialization.json.*
import kotlinx.serialization.descriptors.*
import kotlinx.serialization.encoding.*

/**
 * NDJSON line emitted when a project enters the attention bucket
 * (internal/stream.Encoder.AttentionEnter). Generated from
 * internal/contract.StreamAttentionEnterEvent; do not hand-edit.
 */
@Serializable
data class StreamAttentionEnter (
    val event: String? = null,
    val project: String? = null,
    val ts: String? = null
)
