package app.commandem.android.model

import java.time.Instant

/**
 * One chat session as the Sessions list renders it (GET /api/sessions,
 * mirroring ios/Sources/ChatModels.swift's `ChatSession`).
 *
 * [sourceProject]/[workbenchAgent] are present only when this session
 * actually lives under a workbench LANE's own working dir rather than the
 * requested (base) project's -- see cmd/commandem/web_chat.go's
 * workbenchLanesOf. [effectiveProject] is what must be passed to
 * GET /api/session and POST /api/chat to read or continue it: the lane's
 * own project name, never the base project's.
 */
data class ChatSession(
    val id: String,
    val provider: String,
    val title: String?,
    val lastActivity: Instant?,
    val messages: Int,
    val sourceProject: String?,
    val workbenchAgent: String?,
) {
    fun effectiveProject(fallback: String): String =
        sourceProject?.takeIf { it.isNotBlank() } ?: fallback
}

/** Domain-level decode of a GET /api/sessions response. */
data class ChatSessionsResponse(
    val project: String,
    val provider: String,
    val sessions: List<ChatSession>,
)

/** One thinking/tool activity entry attached to a [ChatMessage]. */
data class ChatMessageDetail(
    val kind: String, // thinking | tool
    val title: String,
    val text: String,
    val output: String?,
    val filePath: String?,
    val failed: Boolean,
)

/** One user/assistant turn in a session transcript (GET /api/session). */
data class ChatMessage(
    val role: String, // user | assistant
    val text: String,
    val ts: Instant?,
    val details: List<ChatMessageDetail>,
)

/**
 * Domain-level decode of a GET /api/session response: one session's paged
 * transcript. [hasMore]/[nextBefore] back a future "load older messages"
 * affordance (not wired to a gesture yet, same deferred state as iOS's own
 * `ChatSessionSnapshot` -- see android/README.md).
 */
data class ChatSessionTranscript(
    val project: String,
    val provider: String,
    val id: String,
    val model: String?,
    val effort: String?,
    val messages: List<ChatMessage>,
    val hasMore: Boolean,
    val nextBefore: Int?,
    val truncated: Boolean,
)

/** One provider entry in GET /api/chat/options' catalog (the composer's model/effort picker). */
data class ChatProviderOption(
    val id: String,
    val label: String,
    val models: List<String>,
    val efforts: List<String>,
    val effortsByModel: Map<String, List<String>>,
    val defaultModel: String,
    val defaultEffort: String,
    val isDefault: Boolean,
)

/** Domain-level decode of a GET /api/chat/options response. */
data class ChatOptionsResponse(val providers: List<ChatProviderOption>)
