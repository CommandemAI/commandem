// To parse the JSON, install kotlin's serialization plugin and do:
//
// val json      = Json { allowStructuredMapKeys = true }
// val chatEvent = json.parse(ChatEvent.serializer(), jsonString)

package app.commandem.android.contract.chat_event

import kotlinx.serialization.*
import kotlinx.serialization.json.*
import kotlinx.serialization.descriptors.*
import kotlinx.serialization.encoding.*

/**
 * One commandem-framed line from the chat proxy (served live and by POST /api/chat):
 * delta/message/tool/tool_result/result/confirm/error/... Mirrors internal/agents.ChatEvent
 * (see chat.go's doc comment for why this is a mirror, not a type alias). Generated from
 * internal/contract.ChatEvent; do not hand-edit.
 */
@Serializable
data class ChatEvent (
    val account: String? = null,

    @SerialName("actual_model")
    val actualModel: String? = null,

    @SerialName("approval_reason")
    val approvalReason: String? = null,

    @SerialName("approval_source")
    val approvalSource: String? = null,

    val attempt: Long? = null,

    @SerialName("cached_tokens")
    val cachedTokens: Long? = null,

    val capabilities: List<String>? = null,
    val capacity: Boolean? = null,

    @SerialName("confirm_id")
    val confirmID: String? = null,

    @SerialName("context_window")
    val contextWindow: Long? = null,

    @SerialName("continuity_reason")
    val continuityReason: String? = null,

    @SerialName("cost_usd")
    val costUsd: Double? = null,

    val diff: String? = null,
    val earlierSteps: Long? = null,
    val elevated: Boolean? = null,

    @SerialName("elevated_note")
    val elevatedNote: String? = null,

    val elicitation: Elicitation? = null,

    @SerialName("error_class")
    val errorClass: String? = null,

    val event: String? = null,

    @SerialName("failure_kind")
    val failureKind: String? = null,

    @SerialName("file_path")
    val filePath: String? = null,

    val flagged: Boolean? = null,
    val floor: Boolean? = null,

    @SerialName("floor_note")
    val floorNote: String? = null,

    val historical: Boolean? = null,

    @SerialName("history_activity_kind")
    val historyActivityKind: String? = null,

    @SerialName("history_page")
    val historyPage: HistoryPage? = null,

    @SerialName("history_partial")
    val historyPartial: Boolean? = null,

    @SerialName("history_session")
    val historySession: String? = null,

    @SerialName("history_source")
    val historySource: String? = null,

    val id: String? = null,
    val images: List<Image>? = null,

    @SerialName("images_available")
    val imagesAvailable: Boolean? = null,

    val incognito: Boolean? = null,

    @SerialName("max_attempts")
    val maxAttempts: Long? = null,

    val message: String? = null,

    @SerialName("message_body_truncated")
    val messageBodyTruncated: Boolean? = null,

    val mode: String? = null,
    val model: String? = null,

    @SerialName("notice_category")
    val noticeCategory: String? = null,

    @SerialName("output_tokens")
    val outputTokens: Long? = null,

    val overage: Boolean? = null,
    val pattern: String? = null,
    val pending: Long? = null,
    val persona: String? = null,

    @SerialName("persona_enforcement")
    val personaEnforcement: String? = null,

    @SerialName("persona_label")
    val personaLabel: String? = null,

    @SerialName("policy_ask")
    val policyAsk: Boolean? = null,

    @SerialName("policy_ask_note")
    val policyAskNote: String? = null,

    @SerialName("post_tokens")
    val postTokens: Long? = null,

    val privacy: Privacy? = null,

    @SerialName("privacy_ack")
    val privacyACK: PrivacyACK? = null,

    @SerialName("privacy_label")
    val privacyLabel: PrivacyLabel? = null,

    @SerialName("privacy_override")
    val privacyOverride: PrivacyOverride? = null,

    @SerialName("privacy_recovery")
    val privacyRecovery: ChatEventPrivacyRecovery? = null,

    @SerialName("privacy_recovery_item")
    val privacyRecoveryItem: PrivacyRecoveryItem? = null,

    val project: String? = null,

    @SerialName("prompt_tokens")
    val promptTokens: Long? = null,

    val provider: String? = null,

    @SerialName("rate_status")
    val rateStatus: String? = null,

    @SerialName("rate_type")
    val rateType: String? = null,

    @SerialName("reconnect_generation")
    val reconnectGeneration: String? = null,

    @SerialName("record_revision")
    val recordRevision: String? = null,

    @SerialName("refusal_path")
    val refusalPath: String? = null,

    @SerialName("resets_at")
    val resetsAt: String? = null,

    val resumed: String? = null,

    @SerialName("retry_in_seconds")
    val retryInSeconds: Long? = null,

    val role: String? = null,

    @SerialName("schema_version")
    val schemaVersion: Long? = null,

    @SerialName("seed_injected")
    val seedInjected: Boolean? = null,

    @SerialName("session_id")
    val sessionID: String? = null,

    @SerialName("skipped_resume")
    val skippedResume: String? = null,

    @SerialName("slash_commands")
    val slashCommands: List<String>? = null,

    @SerialName("source_id")
    val sourceID: String? = null,

    val stepCount: Long? = null,

    @SerialName("stop_reason")
    val stopReason: String? = null,

    val text: String? = null,
    val tool: String? = null,

    @SerialName("tool_error")
    val toolError: Boolean? = null,

    @SerialName("tool_id")
    val toolID: String? = null,

    @SerialName("tool_input")
    val toolInput: String? = null,

    val transient: Boolean? = null,
    val ts: String? = null,

    @SerialName("turn_id")
    val turnID: String? = null,

    @SerialName("usage_reported")
    val usageReported: Boolean? = null,

    @SerialName("user_message_id")
    val userMessageID: String? = null
)

@Serializable
data class Elicitation (
    @SerialName("elicitation_id")
    val elicitationID: String? = null,

    val fields: List<Field>? = null,
    val message: String? = null,
    val mode: String? = null,

    @SerialName("server_name")
    val serverName: String? = null,

    @SerialName("unsupported_reason")
    val unsupportedReason: String? = null,

    val url: String? = null
)

@Serializable
data class Field (
    @SerialName("default_bool")
    val defaultBool: Boolean? = null,

    @SerialName("default_text")
    val defaultText: String? = null,

    val description: String? = null,
    val format: String? = null,

    @SerialName("max_items")
    val maxItems: Long? = null,

    @SerialName("max_length")
    val maxLength: Long? = null,

    val maximum: Double? = null,

    @SerialName("min_items")
    val minItems: Long? = null,

    @SerialName("min_length")
    val minLength: Long? = null,

    val minimum: Double? = null,
    val name: String? = null,

    @SerialName("option_labels")
    val optionLabels: List<String>? = null,

    val options: List<String>? = null,
    val required: Boolean? = null,
    val title: String? = null,
    val type: String? = null
)

@Serializable
data class HistoryPage (
    val account: String? = null,
    val accounting: Accounting? = null,

    @SerialName("body_preview_limited")
    val bodyPreviewLimited: Boolean? = null,

    @SerialName("has_more")
    val hasMore: Boolean? = null,

    val limits: List<Limit>? = null,

    @SerialName("next_cursor")
    val nextCursor: String? = null,

    val provider: String? = null,
    val representation: String? = null,
    val rows: List<Row>? = null,

    @SerialName("schema_version")
    val schemaVersion: Long? = null,

    val session: String? = null,

    @SerialName("source_current")
    val sourceCurrent: Boolean? = null
)

@Serializable
data class Accounting (
    @SerialName("decoded_records")
    val decodedRecords: Long? = null,

    @SerialName("discovery_bytes")
    val discoveryBytes: Long? = null,

    @SerialName("lookup_microseconds")
    val lookupMicroseconds: Long? = null,

    @SerialName("lookup_unbounded")
    val lookupUnbounded: Boolean? = null,

    @SerialName("metadata_bytes")
    val metadataBytes: Long? = null,

    @SerialName("source_bytes")
    val sourceBytes: Long? = null,

    @SerialName("witness_bytes")
    val witnessBytes: Long? = null
)

@Serializable
data class Limit (
    val code: String? = null,
    val offset: Long? = null
)

@Serializable
data class Row (
    val earlierSteps: Long? = null,
    val event: String? = null,

    @SerialName("file_path")
    val filePath: String? = null,

    val historical: Boolean? = null,

    @SerialName("history_activity_kind")
    val historyActivityKind: String? = null,

    @SerialName("history_partial")
    val historyPartial: Boolean? = null,

    @SerialName("message_body_truncated")
    val messageBodyTruncated: Boolean? = null,

    @SerialName("record_revision")
    val recordRevision: String? = null,

    val role: String? = null,

    @SerialName("source_id")
    val sourceID: String? = null,

    val stepCount: Long? = null,
    val text: String? = null,
    val tool: String? = null,

    @SerialName("tool_error")
    val toolError: Boolean? = null,

    @SerialName("tool_id")
    val toolID: String? = null,

    @SerialName("tool_input")
    val toolInput: String? = null,

    val ts: String? = null
)

@Serializable
data class Image (
    val id: String? = null,

    @SerialName("media_type")
    val mediaType: String? = null,

    val path: String? = null,

    @SerialName("size_bytes")
    val sizeBytes: Long? = null
)

@Serializable
data class Privacy (
    val ackable: Boolean? = null,

    @SerialName("audit_failed")
    val auditFailed: Boolean? = null,

    val authorship: String? = null,
    val categories: List<String>? = null,
    val cause: String? = null,
    val kind: String? = null,

    @SerialName("occurrence_id")
    val occurrenceID: String? = null,

    val phase: String? = null,

    @SerialName("rule_id")
    val ruleID: String? = null,

    @SerialName("rule_source")
    val ruleSource: String? = null
)

@Serializable
data class PrivacyACK (
    val accepted: Boolean? = null,

    @SerialName("occurrence_id")
    val occurrenceID: String? = null,

    val reason: String? = null
)

@Serializable
data class PrivacyLabel (
    val authorship: String? = null,
    val categories: List<String>? = null,
    val covered: Boolean? = null,

    @SerialName("inserted_content")
    val insertedContent: Boolean? = null,

    @SerialName("message_id")
    val messageID: String? = null,

    @SerialName("rule_id")
    val ruleID: String? = null,

    @SerialName("rule_source")
    val ruleSource: String? = null
)

@Serializable
data class PrivacyOverride (
    val classification: String? = null,

    @SerialName("message_ids")
    val messageIDS: List<String>? = null,

    @SerialName("occurrence_id")
    val occurrenceID: String? = null,

    val phase: String? = null,
    val route: String? = null
)

@Serializable
data class ChatEventPrivacyRecovery (
    val descriptor: PurpleDescriptor? = null,
    val publication: String? = null,
    val reason: String? = null,

    @SerialName("review_state")
    val reviewState: String? = null,

    @SerialName("reviewed_at")
    val reviewedAt: String? = null
)

@Serializable
data class PurpleDescriptor (
    @SerialName("audit_failed")
    val auditFailed: Boolean? = null,

    @SerialName("created_at")
    val createdAt: String? = null,

    val id: String? = null,
    val kind: String? = null,
    val project: String? = null,
    val retention: String? = null,

    @SerialName("schema_version")
    val schemaVersion: Long? = null,

    val scope: String? = null
)

@Serializable
data class PrivacyRecoveryItem (
    val action: String? = null,
    val created: String? = null,
    val detail: String? = null,
    val episode: String? = null,
    val kind: String? = null,
    val notify: Boolean? = null,

    @SerialName("privacy_recovery")
    val privacyRecovery: PrivacyRecoveryItemPrivacyRecovery? = null,

    val project: String? = null,
    val ref: String? = null,
    val title: String? = null,
    val urgency: Long? = null,
    val url: String? = null
)

@Serializable
data class PrivacyRecoveryItemPrivacyRecovery (
    val descriptor: FluffyDescriptor? = null,
    val publication: String? = null,
    val reason: String? = null,

    @SerialName("review_state")
    val reviewState: String? = null,

    @SerialName("reviewed_at")
    val reviewedAt: String? = null
)

@Serializable
data class FluffyDescriptor (
    @SerialName("audit_failed")
    val auditFailed: Boolean? = null,

    @SerialName("created_at")
    val createdAt: String? = null,

    val id: String? = null,
    val kind: String? = null,
    val project: String? = null,
    val retention: String? = null,

    @SerialName("schema_version")
    val schemaVersion: Long? = null,

    val scope: String? = null
)
