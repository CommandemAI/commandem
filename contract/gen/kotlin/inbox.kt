// To parse the JSON, install kotlin's serialization plugin and do:
//
// val json  = Json { allowStructuredMapKeys = true }
// val inbox = json.parse(Inbox.serializer(), jsonString)

package app.commandem.contract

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

    val items: List<Item>? = null,
    val total: Long
)

@Serializable
data class Item (
    val action: String,
    val age: String? = null,
    val created: String? = null,
    val detail: String? = null,
    val episode: String? = null,
    val kind: String,
    val node: String? = null,
    val notify: Boolean,
    val project: String,
    val ref: String,
    val risk: Long? = null,

    @SerialName("risk_why")
    val riskWhy: String? = null,

    @SerialName("swarm_id")
    val swarmID: String? = null,

    val title: String,
    val urgency: Long,
    val url: String? = null
)
