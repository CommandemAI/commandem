// To parse the JSON, install kotlin's serialization plugin and do:
//
// val json        = Json { allowStructuredMapKeys = true }
// val streamError = json.parse(StreamError.serializer(), jsonString)

package app.commandem.android.contract.stream_error

import kotlinx.serialization.*
import kotlinx.serialization.json.*
import kotlinx.serialization.descriptors.*
import kotlinx.serialization.encoding.*

/**
 * NDJSON line reporting a source-level failure during a stream tick
 * (internal/stream.Encoder.Error). Generated from internal/contract.StreamErrorEvent; do
 * not hand-edit.
 */
@Serializable
data class StreamError (
    val event: String? = null,
    val message: String? = null,
    val ts: String? = null
)
