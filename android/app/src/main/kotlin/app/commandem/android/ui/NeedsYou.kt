package app.commandem.android.ui

import app.commandem.android.data.CommandemApi
import app.commandem.android.data.OwnerAuthResult
import app.commandem.android.data.OwnerGate
import app.commandem.android.data.decideApproval
import app.commandem.android.model.Approval
import app.commandem.android.model.InboxItem
import app.commandem.android.model.Project

/** One row of the Needs you tab. The shell renders; Go decided what needs attention. */
internal sealed interface NeedsYouRow {
    val key: String

    data class ToolApproval(val approval: Approval) : NeedsYouRow {
        override val key get() = "approval:${approval.id}"
    }

    data class AttentionProject(val project: Project) : NeedsYouRow {
        override val key get() = "project:${project.name}"
    }

    data class InboxEntry(val item: InboxItem) : NeedsYouRow {
        override val key get() = "inbox:${item.kind}:${item.project}:${item.ref}"
    }
}

/** Dispatch verbs a project row offers; each maps to one existing /api/dispatch action. */
internal enum class ProjectAction(val verb: String) { ACK("ack"), SNOOZE("snooze"), STOP("stop"), OPEN("open") }

/**
 * Merge the three existing feeds into one list without re-ranking any of them.
 * Pending tool approvals come first (a live agent is blocked on them), then the
 * status endpoint's attention projects in the order Go gave them, then inbox
 * items in Go's order. Inbox "approval" items are dropped because the same
 * approval is already a [NeedsYouRow.ToolApproval] with inline Allow/Deny.
 */
internal fun needsYouRows(
    approvals: List<Approval>,
    attention: List<Project>,
    inbox: List<InboxItem>,
): List<NeedsYouRow> =
    (approvals.map { NeedsYouRow.ToolApproval(it) } +
        attention.map { NeedsYouRow.AttentionProject(it) } +
        inbox.filter { it.kind != "approval" }.map { NeedsYouRow.InboxEntry(it) })
        .distinctBy { it.key }

/** What the Needs you tab shows: the list state plus a warning when a feed could not be read. */
internal data class NeedsYouLoad(val state: LoadState<List<NeedsYouRow>>, val partial: String?)

/**
 * Combines the three reads without letting a failed one look like "nothing".
 * All three failing is an error; one or two failing keeps what loaded and
 * says which feed is missing, so an empty list is never a false all-clear.
 */
internal fun needsYouLoad(
    approvals: Result<List<Approval>>,
    attention: Result<List<Project>>,
    inbox: Result<List<InboxItem>>,
): NeedsYouLoad {
    val failures = listOf("approvals" to approvals, "projects" to attention, "inbox" to inbox).filter { it.second.isFailure }
    if (failures.size == 3) {
        val cause = failures.first().second.exceptionOrNull()!!
        return NeedsYouLoad(LoadState.Error(ReadFailure.reason(cause, "Could not load what needs you.")), null)
    }
    val rows = needsYouRows(approvals.getOrDefault(emptyList()), attention.getOrDefault(emptyList()), inbox.getOrDefault(emptyList()))
    val partial = if (failures.isEmpty()) null
    else "Could not read your ${failures.joinToString(", ") { it.first }}. This list may be incomplete."
    return NeedsYouLoad(LoadState.Loaded(rows), partial)
}

/** Approve is one tap: exactly one decision call, no scope, no extra gate. */
internal suspend fun approveOnce(api: CommandemApi, gate: OwnerGate, id: String): OwnerAuthResult =
    decideApproval(api, gate, id, "allow")

internal suspend fun denyOnce(api: CommandemApi, gate: OwnerGate, id: String): OwnerAuthResult =
    decideApproval(api, gate, id, "deny")

internal suspend fun runProjectAction(api: CommandemApi, action: ProjectAction, project: String) {
    api.dispatch(action = action.verb, project = project)
}
