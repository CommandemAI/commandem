package app.commandem.android.data

import app.commandem.android.contract.chat_options.ChatOptions as WireChatOptions
import app.commandem.android.contract.chat_options.Provider as WireChatProvider
import app.commandem.android.contract.chat_session_messages.Detail as WireChatDetail
import app.commandem.android.contract.chat_session_messages.Message as WireChatTranscriptMessage
import app.commandem.android.contract.chat_session_messages.ChatSessionMessages as WireSessionTranscript
import app.commandem.android.contract.chat_sessions.Session as WireChatSessionEntry
import app.commandem.android.contract.chat_sessions.ChatSessions as WireSessionsList
import app.commandem.android.model.ChatMessage
import app.commandem.android.model.ChatMessageDetail
import app.commandem.android.model.ChatOptionsResponse
import app.commandem.android.model.ChatProviderOption
import app.commandem.android.model.ChatSession
import app.commandem.android.model.ChatSessionTranscript
import app.commandem.android.model.ChatSessionsResponse
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull

/**
 * Decodes GET /api/sessions, GET /api/session, and GET /api/chat/options
 * through the GENERATED API-contract Kotlin types
 * (app.commandem.android.contract.{chat_sessions,chat_session_messages,chat_options},
 * `make generate-contract-kotlin` over the checked-in contract/schema/
 * JSON files -- see docs/design-api-contract.md) rather than
 * a hand-written wire DTO, like [StatusDecoder]/[ApiDecoders] did for P1's
 * payloads: the versioned API contract Mission's point is that a NEW
 * payload gets its wire shape from the Go-reflected schema, never a THIRD
 * hand-maintained copy (the Go struct, the generated schema, and a
 * hand-written Kotlin mirror). Each decoder below maps the generated type
 * into this app's existing domain shape (model/ChatModels.kt) -- RFC3339
 * strings to [java.time.Instant] via [parseGoInstant], the free-form
 * `efforts_by_model` JSON object into a plain Kotlin map -- the same
 * wire/domain split every P1 decoder already follows.
 */
object SessionsDecoder {
    fun decode(raw: String): ChatSessionsResponse {
        val wire = lenientApiJson.decodeFromString(WireSessionsList.serializer(), raw)
        return ChatSessionsResponse(
            project = wire.project.orEmpty(),
            provider = wire.provider.orEmpty(),
            sessions = (wire.sessions ?: emptyList()).map { it.toDomain() },
        )
    }

    private fun WireChatSessionEntry.toDomain() = ChatSession(
        id = id.orEmpty(),
        provider = provider.orEmpty(),
        title = title,
        lastActivity = parseGoInstant(lastActivity),
        messages = messages?.toInt() ?: 0,
        sourceProject = sourceProject,
        workbenchAgent = workbenchAgent,
    )
}

object SessionMessagesDecoder {
    fun decode(raw: String): ChatSessionTranscript {
        val wire = lenientApiJson.decodeFromString(WireSessionTranscript.serializer(), raw)
        return ChatSessionTranscript(
            project = wire.project.orEmpty(),
            provider = wire.provider.orEmpty(),
            id = wire.id.orEmpty(),
            model = wire.model?.takeIf { it.isNotBlank() },
            effort = wire.effort?.takeIf { it.isNotBlank() },
            messages = (wire.messages ?: emptyList()).map { it.toDomain() },
            hasMore = wire.hasMore ?: false,
            nextBefore = wire.nextBefore?.toInt(),
            truncated = wire.truncated ?: false,
        )
    }

    private fun WireChatTranscriptMessage.toDomain() = ChatMessage(
        role = role.orEmpty(),
        text = text.orEmpty(),
        ts = parseGoInstant(ts),
        details = (details ?: emptyList()).map { it.toDomain() },
    )

    private fun WireChatDetail.toDomain() = ChatMessageDetail(
        kind = kind.orEmpty(),
        title = title.orEmpty(),
        text = text.orEmpty(),
        output = output,
        filePath = filePath,
        failed = failed ?: false,
    )
}

object ChatOptionsDecoder {
    fun decode(raw: String): ChatOptionsResponse {
        val wire = lenientApiJson.decodeFromString(WireChatOptions.serializer(), raw)
        return ChatOptionsResponse(providers = (wire.providers ?: emptyList()).map { it.toDomain() })
    }

    private fun WireChatProvider.toDomain() = ChatProviderOption(
        id = id.orEmpty(),
        label = label.orEmpty(),
        models = models ?: emptyList(),
        efforts = efforts ?: emptyList(),
        effortsByModel = effortsByModel?.toStringListMap() ?: emptyMap(),
        defaultModel = defaultModel.orEmpty(),
        defaultEffort = defaultEffort.orEmpty(),
        isDefault = isDefault ?: false,
    )
}

/**
 * Converts a kotlinx.serialization [JsonObject] of string-array values (the
 * wire shape `efforts_by_model` takes: a Go `map[string][]string`, which
 * the JSON Schema generator can only describe as a generic, untyped
 * object) into a plain Kotlin map. A malformed entry (not a JSON array, or
 * an array element that isn't a string) is skipped rather than thrown: this
 * is a per-model effort-list DISPLAY nicety, not data the composer breaks
 * without.
 */
internal fun JsonObject.toStringListMap(): Map<String, List<String>> =
    entries.mapNotNull { (key, value) ->
        val arr = value as? JsonArray ?: return@mapNotNull null
        val values = arr.mapNotNull { (it as? JsonPrimitive)?.contentOrNull }
        key to values
    }.toMap()
