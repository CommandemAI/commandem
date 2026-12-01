package app.commandem.android.model

/** One finished-run receipt from GET /api/queue; [branch] is the run's persisted branch, if any. */
data class RunReceipt(val project: String, val branch: String?, val task: String)

/** GET /api/run/diff: the server's redacted, capped merge-base diff of one run branch. */
data class RunDiff(
    val project: String,
    val branch: String,
    val stat: String,
    val diff: String,
    val truncated: Boolean,
)

/** One file of a unified diff, split client-side for display only. */
data class DiffFile(
    val path: String,
    val patch: String,
    val additions: Int,
    val deletions: Int,
    val hunks: Int,
)
