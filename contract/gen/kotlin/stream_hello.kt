// To parse the JSON, install kotlin's serialization plugin and do:
//
// val json        = Json { allowStructuredMapKeys = true }
// val streamHello = json.parse(StreamHello.serializer(), jsonString)

package app.commandem.android.contract.stream_hello

import kotlinx.serialization.*
import kotlinx.serialization.json.*
import kotlinx.serialization.descriptors.*
import kotlinx.serialization.encoding.*

/**
 * First NDJSON line on every `commandem stream` connection (internal/stream.Encoder.Hello).
 * Generated from internal/contract.StreamHelloEvent; do not hand-edit.
 */
@Serializable
data class StreamHello (
    val event: String? = null,

    @SerialName("schema_version")
    val schemaVersion: Long? = null,

    val ts: String? = null
)
