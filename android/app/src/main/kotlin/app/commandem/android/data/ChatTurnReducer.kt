package app.commandem.android.data

/**
 * The live-turn accumulation state [app.commandem.android.ui.ChatScreenHost]
 * folds streamed [ChatEvent] NDJSON lines into: the growing assistant reply
 * text, the (possibly new) session id to resume next, and a terminal
 * done/error flag. Pure (no I/O, no Compose) so the streaming assembly
 * logic is unit-testable without a server -- see ChatTurnReducerTest.
 *
 * SCOPE NOTE: this reads the small, display-relevant slice of ChatEvent's
 * ~50-field vocabulary (delta/assistant text, session id, a terminal error
 * or result) -- tool-call previews, thinking blocks, interactive confirm/
 * approval, and mid-turn steering are a later pass (see android/README.md
 * for what P2 shipped vs deferred). An event [fold] doesn't recognize is
 * ignored, never an error: the same forward-compatible contract every
 * other decoder in this app follows.
 */
/** One tool request the running turn is waiting on: Allow or Deny it. */
data class PendingApproval(val confirmId: String, val tool: String, val detail: String)

/** One button on the in-chat approval card: what it says and what it sends. */
data class ApprovalChoice(val label: String, val decision: String, val scope: String)

/** The card's buttons, one tap each: once, remember for this project or all projects, or deny. */
fun approvalChoices(): List<ApprovalChoice> = listOf(
    ApprovalChoice("Allow once", "allow", ""),
    ApprovalChoice("Allow for this project", "allow", "project"),
    ApprovalChoice("Allow for all projects", "allow", "global"),
    ApprovalChoice("Deny", "deny", ""),
)

data class ChatTurnState(
    val assistantText: String = "",
    val sessionId: String? = null,
    val done: Boolean = false,
    val error: String? = null,
    val pendingApproval: PendingApproval? = null,
    /** True once the server advertised `mobile_steer`: a correction can be sent mid-turn. */
    val canSteer: Boolean = false,
    /** The reason the last correction was refused, or null. */
    val steerError: String? = null,
)

fun ChatTurnState.fold(event: ChatEvent): ChatTurnState {
    var next = this
    if (!event.sessionID.isNullOrBlank()) {
        next = next.copy(sessionId = event.sessionID)
    }
    next = when (event.event) {
        "delta" -> next.copy(assistantText = next.assistantText + event.text.orEmpty())
        // A FULL assistant message (not an incremental fragment): replace
        // rather than append, mirroring the proxy's "a complete turn of
        // text, not a delta" semantics for this event kind.
        "assistant" -> if (!event.text.isNullOrEmpty()) next.copy(assistantText = event.text) else next
        "hello" -> next.copy(canSteer = event.capabilities.orEmpty().contains("mobile_steer"))
        "steer_failed" -> next.copy(
            steerError = event.message?.takeIf { it.isNotBlank() } ?: "The agent could not take that correction.",
        )
        "confirm" -> if (!event.confirmID.isNullOrBlank()) {
            next.copy(
                pendingApproval = PendingApproval(
                    confirmId = event.confirmID!!,
                    tool = event.tool.orEmpty(),
                    detail = event.toolInput.orEmpty(),
                ),
            )
        } else next
        "confirm_resolved" ->
            if (next.pendingApproval?.confirmId == event.confirmID) next.copy(pendingApproval = null) else next
        "error" -> next.copy(
            pendingApproval = null,
            canSteer = false,
            done = true,
            error = event.message?.takeIf { it.isNotBlank() } ?: "The chat ended with an error.",
        )
        "result" -> next.copy(done = true, pendingApproval = null, canSteer = false)
        else -> next
    }
    return next
}
