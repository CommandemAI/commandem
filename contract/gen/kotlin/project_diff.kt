// To parse the JSON, install kotlin's serialization plugin and do:
//
// val json        = Json { allowStructuredMapKeys = true }
// val projectDiff = json.parse(ProjectDiff.serializer(), jsonString)

package app.commandem.android.contract.project_diff

import kotlinx.serialization.*
import kotlinx.serialization.json.*
import kotlinx.serialization.descriptors.*
import kotlinx.serialization.encoding.*

/**
 * Body of GET /api/project/diff: one project's uncommitted changes, redacted and capped, as
 * a per-file list (file list first, then that file's hunks). Generated from
 * internal/contract.ProjectDiffResponse by `go generate ./internal/contract/...`; do not
 * hand-edit.
 */
@Serializable
data class ProjectDiff (
    val dirty: Boolean? = null,
    val error: String? = null,
    val files: List<File>? = null,
    val project: String? = null,

    @SerialName("total_files")
    val totalFiles: Long? = null,

    val truncated: Boolean? = null,

    @SerialName("working_dir")
    val workingDir: String? = null
)

@Serializable
data class File (
    val additions: Long? = null,
    val binary: Boolean? = null,
    val deletions: Long? = null,

    @SerialName("old_path")
    val oldPath: String? = null,

    val patch: String? = null,
    val path: String? = null,
    val staged: Boolean? = null,
    val status: String? = null,
    val truncated: Boolean? = null
)
