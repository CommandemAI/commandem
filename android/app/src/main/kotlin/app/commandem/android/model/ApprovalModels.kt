package app.commandem.android.model

import java.time.Instant

/**
 * One pending interactive tool approval as a paired device sees it (GET
 * /api/approvals -- the redacted projection: socket, nonce, owner PID, and
 * process start time stay server-only). Mirrors
 * ios/Sources/ChatModels.swift's `RemoteApproval`.
 */
data class Approval(
    val id: String,
    val project: String,
    val tool: String,
    val preview: String,
    val diff: String?,
    val pattern: String?,
    val kind: String?,
    val runId: String?,
    val createdAt: Instant?,
)

/** Domain-level decode of a GET /api/approvals response. */
data class ApprovalsResponse(val approvals: List<Approval>, val count: Int)
