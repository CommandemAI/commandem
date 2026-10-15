package app.commandem.android.ui

/**
 * Human-readable labels for the raw wire strings the Go core sends over
 * `/api/queue` and `/api/inbox`. Kept as pure functions (no Composable,
 * no I/O) so they're unit-testable without Compose/Robolectric -- see
 * LabelsTest.
 *
 * Both mappings fall back to a title-cased render of the raw value rather
 * than a fixed "Unknown" string: a future server value (a new agents.Phase,
 * a new inbox kind) should still read as *something* sensible instead of
 * looking broken, the same forward-compatible spirit as [app.commandem.
 * android.model.Bucket.UNKNOWN].
 */
object Labels {
    /** Mirrors `internal/agents`' `Phase` wire values (agents.go). */
    fun phaseLabel(phase: String): String = when (phase) {
        "queued" -> "Queued"
        "planning" -> "Planning"
        "awaiting-approval" -> "Awaiting approval"
        "awaiting_context_review" -> "Needs a context decision"
        "executing" -> "Executing"
        "waiting_quota" -> "Waiting on quota"
        "done" -> "Done"
        "failed" -> "Failed"
        "killed" -> "Killed"
        // Legacy ask/approve-mode phases (agents.go's `Running`/`Planned`/
        // `Executed`), kept distinct from the queued-run set above.
        "running" -> "Running"
        "planned" -> "Planned"
        "executed" -> "Executed"
        else -> titleCase(phase)
    }

    /** Mirrors `internal/roadmap`'s Mission `status` wire values (roadmap.go). */
    fun roadmapStatusLabel(status: String): String = when (status) {
        "now" -> "Now"
        "next" -> "Next"
        "later" -> "Later"
        "done" -> "Done"
        else -> titleCase(status)
    }

    /** Mirrors `cmd/commandem/inbox.go`'s `inboxItem.Kind` wire values. */
    fun inboxKindLabel(kind: String): String = when (kind) {
        "approval" -> "Approval"
        "plan" -> "Plan"
        "killed" -> "Killed run"
        "run" -> "Run"
        "blocked" -> "Blocked"
        "conflict" -> "Conflict"
        "review" -> "Review"
        else -> titleCase(kind)
    }

    private fun titleCase(raw: String): String {
        if (raw.isBlank()) return "Unknown"
        return raw.replace('_', ' ').replace('-', ' ')
            .split(' ')
            .filter { it.isNotBlank() }
            .joinToString(" ") { word -> word.replaceFirstChar { it.uppercase() } }
    }
}
