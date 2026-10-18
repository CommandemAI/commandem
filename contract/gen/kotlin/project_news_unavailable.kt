// To parse the JSON, install kotlin's serialization plugin and do:
//
// val json                   = Json { allowStructuredMapKeys = true }
// val projectNewsUnavailable = json.parse(ProjectNewsUnavailable.serializer(), jsonString)

package app.commandem.android.contract.project_news_unavailable

import kotlinx.serialization.*
import kotlinx.serialization.json.*
import kotlinx.serialization.descriptors.*
import kotlinx.serialization.encoding.*

/**
 * Project-news handler error body; no partial events or successful snapshot. Generated from
 * internal/contract.ProjectNewsUnavailable; do not hand-edit.
 */
@Serializable
data class ProjectNewsUnavailable (
    @SerialName("checked_at")
    val checkedAt: String? = null,

    val error: String? = null,
    val project: String? = null,

    @SerialName("reason_code")
    val reasonCode: String? = null
)
