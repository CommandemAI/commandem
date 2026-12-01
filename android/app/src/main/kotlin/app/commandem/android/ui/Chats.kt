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
internal fun chatRows(perProject: List<Pair<String, List<ChatSession>>>): List<ChatRow> =
    perProject.flatMap { (project, sessions) -> sessions.map { ChatRow(it.effectiveProject(project), it) } }
        .distinctBy { it.key }
        .sortedWith(compareByDescending<ChatRow> { it.session.lastActivity != null }.thenByDescending { it.session.lastActivity })
        .take(MAX_CHAT_ROWS)
