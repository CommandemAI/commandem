// To parse the JSON, install kotlin's serialization plugin and do:
//
// val json         = Json { allowStructuredMapKeys = true }
// val agentCatalog = json.parse(AgentCatalog.serializer(), jsonString)

package app.commandem.android.contract.agent_catalog

import kotlinx.serialization.*
import kotlinx.serialization.json.*
import kotlinx.serialization.descriptors.*
import kotlinx.serialization.encoding.*

/**
 * Static built-in agent declarations with ordered model hints and discovery argv; not
 * runtime capability or installation status. Generated from
 * internal/contract.AgentCatalogResponse; do not hand-edit.
 */
@Serializable
data class AgentCatalog (
    val catalog: List<Catalog>? = null,

    @SerialName("schema_version")
    val schemaVersion: Long? = null
)

@Serializable
data class Catalog (
    val id: String? = null,
    val label: String? = null,
    val models: Models? = null,
    val summary: String? = null
)

@Serializable
data class Models (
    @SerialName("discover_cmd")
    val discoverCmd: List<String>? = null,

    @SerialName("effort_levels")
    val effortLevels: List<String>? = null,

    val static: List<Static>? = null
)

@Serializable
data class Static (
    val id: String? = null,
    val label: String? = null
)
