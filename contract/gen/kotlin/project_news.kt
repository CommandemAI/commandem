// To parse the JSON, install kotlin's serialization plugin and do:
//
// val json        = Json { allowStructuredMapKeys = true }
// val projectNews = json.parse(ProjectNews.serializer(), jsonString)

package app.commandem.android.contract.project_news

import kotlinx.serialization.*
import kotlinx.serialization.json.*
import kotlinx.serialization.descriptors.*
import kotlinx.serialization.encoding.*

/**
 * Authenticated exact-project recent retained activity snapshot; older paging is not
 * supported. Generated from internal/contract.ProjectNewsResponse; do not hand-edit.
 */
@Serializable
data class ProjectNews (
    val count: Long? = null,
    val coverage: String? = null,
    val events: List<Event>? = null,

    @SerialName("git_commit_limit")
    val gitCommitLimit: Long? = null,

    val limit: Long? = null,

    @SerialName("observed_at")
    val observedAt: String? = null,

    @SerialName("observed_from")
    val observedFrom: String? = null,

    val older: String? = null,
    val project: String? = null,

    @SerialName("refresh_ms")
    val refreshMS: Long? = null,

    @SerialName("snapshot_id")
    val snapshotID: String? = null,

    @SerialName("stale_runs_dropped")
    val staleRunsDropped: Long? = null
)

@Serializable
data class Event (
    @SerialName("group_count")
    val groupCount: Long? = null,

    @SerialName("group_oldest_ts")
    val groupOldestTs: String? = null,

    val id: String? = null,
    val kind: String? = null,
    val ok: Boolean? = null,
    val project: String? = null,
    val significance: String? = null,
    val title: String? = null,
    val ts: String? = null,
    val url: String? = null
)
