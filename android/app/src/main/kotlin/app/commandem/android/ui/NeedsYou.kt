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

/** Approve is one tap: exactly one decision call, no scope, no extra gate. */
internal suspend fun approveOnce(api: CommandemApi, gate: OwnerGate, id: String): OwnerAuthResult =
    decideApproval(api, gate, id, "allow")

internal suspend fun denyOnce(api: CommandemApi, gate: OwnerGate, id: String): OwnerAuthResult =
    decideApproval(api, gate, id, "deny")

internal suspend fun runProjectAction(api: CommandemApi, action: ProjectAction, project: String) {
    api.dispatch(action = action.verb, project = project)
}
