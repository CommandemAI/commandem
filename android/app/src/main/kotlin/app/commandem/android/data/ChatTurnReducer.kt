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
data class ChatTurnState(
    val assistantText: String = "",
    val sessionId: String? = null,
    val done: Boolean = false,
    val error: String? = null,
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
        "error" -> next.copy(
            done = true,
            error = event.message?.takeIf { it.isNotBlank() } ?: "The chat ended with an error.",
        )
        "result" -> next.copy(done = true)
        else -> next
    }
    return next
}
