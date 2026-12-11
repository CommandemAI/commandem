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
    /** Open tool requests, oldest first; a second confirm queues behind the first. */
    val pendingApprovals: List<PendingApproval> = emptyList(),
    /** True once the server advertised `mobile_steer`: a correction can be sent mid-turn. */
    val canSteer: Boolean = false,
    /** The reason the last correction was refused, or null. */
    val steerError: String? = null,
)

/** The oldest open request. */
val ChatTurnState.pendingApproval: PendingApproval? get() = pendingApprovals.firstOrNull()

/**
 * The request the card should show: the oldest open one the owner has not
 * already answered. [answered] holds ids answered but whose confirm_resolved
 * event has not arrived yet, so a later stream event cannot bring the card back.
 */
fun ChatTurnState.visibleApproval(answered: Set<String>): PendingApproval? =
    pendingApprovals.firstOrNull { it.confirmId !in answered }

/** What a turn asks the server for. The server refuses steering unless approve is on. */
data class ChatTurnFlags(val approve: Boolean, val steering: Boolean)

/**
 * Mirrors the server's rule (cmd/commandem/web_chat.go): approval only in Ask
 * (default) mode; steering only with approval on a Claude or Codex chat. A blank
 * agent means Claude.
 */
fun chatTurnFlags(agent: String, mode: String): ChatTurnFlags {
    val approve = mode == AccessModes.ASK
    val name = agent.trim().lowercase().ifEmpty { "claude" }
    return ChatTurnFlags(approve = approve, steering = approve && (name == "claude" || name == "codex"))
}

/**
 * Keeps one correction id per distinct text so a retry of the SAME text after a
 * failure reuses its id (the server then does not apply it twice); a different
 * text, or a success, gets a fresh id.
 */
class SteerIdMemory(private val mint: () -> String = { java.util.UUID.randomUUID().toString() }) {
    private var text: String? = null
    private var id: String? = null

    fun idFor(correction: String): String {
        if (correction == text) return id!!
        return mint().also { text = correction; id = it }
    }

    fun succeeded() {
        text = null
        id = null
    }
}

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
        "confirm" -> if (!event.confirmID.isNullOrBlank() && next.pendingApprovals.none { it.confirmId == event.confirmID }) {
            next.copy(
                pendingApprovals = next.pendingApprovals + PendingApproval(
                    confirmId = event.confirmID!!,
                    tool = event.tool.orEmpty(),
                    detail = event.toolInput.orEmpty(),
                ),
            )
        } else next
        "confirm_resolved" -> next.copy(pendingApprovals = next.pendingApprovals.filter { it.confirmId != event.confirmID })
        "error" -> next.copy(
            pendingApprovals = emptyList(),
            canSteer = false,
            done = true,
            error = event.message?.takeIf { it.isNotBlank() } ?: "The chat ended with an error.",
        )
        "result" -> next.copy(done = true, pendingApprovals = emptyList(), canSteer = false)
        else -> next
    }
    return next
}
