package app.commandem.android.ui

import app.commandem.android.model.ChatSession

/** One row of the Chats tab: a session plus the project it belongs to. */
internal data class ChatRow(val project: String, val session: ChatSession) {
    val key get() = "$project/${session.id}"
}

internal const val MAX_CHAT_ROWS = 50

/**
 * Flatten each project's sessions into one recent-first list. A session folded
 * in from a workbench lane keeps its own project (effectiveProject) so tapping
 * it opens the right transcript. Sessions without a timestamp sort last, the
 * list is capped, and a session seen twice appears once.
 */
/** What the Chats tab shows: the rows plus a warning when some projects could not be read. */
internal data class ChatsLoad(val state: LoadState<List<ChatRow>>, val partial: String?)

/**
 * Combines the per-project reads without turning a failed one into "no chats".
 * Every project failing is an error; some failing keeps the rows that loaded
 * and says how many projects are missing.
 */
internal fun chatsLoad(perProject: List<Pair<String, Result<List<ChatSession>>>>): ChatsLoad {
    val failed = perProject.filter { it.second.isFailure }
    if (perProject.isNotEmpty() && failed.size == perProject.size) {
        val cause = failed.first().second.exceptionOrNull()!!
        return ChatsLoad(LoadState.Error(ReadFailure.reason(cause, "Could not load chats.")), null)
    }
    val rows = chatRows(perProject.map { (name, result) -> name to result.getOrDefault(emptyList()) })
    val partial = if (failed.isEmpty()) null
    else "Could not read chats for ${failed.size} project" + (if (failed.size == 1) "" else "s") + "."
    return ChatsLoad(LoadState.Loaded(rows), partial)
}

internal fun chatRows(perProject: List<Pair<String, List<ChatSession>>>): List<ChatRow> =
    perProject.flatMap { (project, sessions) -> sessions.map { ChatRow(it.effectiveProject(project), it) } }
        .distinctBy { it.key }
        .sortedWith(compareByDescending<ChatRow> { it.session.lastActivity != null }.thenByDescending { it.session.lastActivity })
        .take(MAX_CHAT_ROWS)
