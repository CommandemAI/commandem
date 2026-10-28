// To parse the JSON, install kotlin's serialization plugin and do:
//
// val json       = Json { allowStructuredMapKeys = true }
// val aCPPresets = json.parse(ACPPresets.serializer(), jsonString)

package app.commandem.android.contract.acp_presets

import kotlinx.serialization.*
import kotlinx.serialization.json.*
import kotlinx.serialization.descriptors.*
import kotlinx.serialization.encoding.*

/**
 * Passive custom-ACP launch recipes, not built-in dispatch or native qualification.
 * Generated from internal/contract.ACPPresetsResponse; do not hand-edit.
 */
@Serializable
data class ACPPresets (
    val presets: List<Preset>? = null,

    @SerialName("schema_version")
    val schemaVersion: Long? = null
)

@Serializable
data class Preset (
    val args: List<String>? = null,
    val command: String? = null,

    @SerialName("documentation_url")
    val documentationURL: String? = null,

    val id: String? = null,
    val label: String? = null,

    @SerialName("native_qualification")
    val nativeQualification: String? = null
)
