// To parse the JSON, install kotlin's serialization plugin and do:
//
// val json           = Json { allowStructuredMapKeys = true }
// val streamSnapshot = json.parse(StreamSnapshot.serializer(), jsonString)

package app.commandem.android.contract.stream_snapshot

import kotlinx.serialization.*
import kotlinx.serialization.json.*
import kotlinx.serialization.descriptors.*
import kotlinx.serialization.encoding.*

/**
 * NDJSON line carrying the full attention-bucketed project list
 * (internal/stream.Encoder.SnapshotFull/SnapshotStale). Generated from
 * internal/contract.StreamSnapshotEvent; do not hand-edit.
 */
@Serializable
data class StreamSnapshot (
    @SerialName("as_of")
    val asOf: String? = null,

    val event: String? = null,

    @SerialName("fleet_attention")
    val fleetAttention: List<FleetAttention>? = null,

    val offline: Boolean? = null,
    val projects: List<Project>? = null,

    @SerialName("review_total")
    val reviewTotal: Long? = null,

    @SerialName("smart_groups")
    val smartGroups: List<SmartGroup>? = null,

    @SerialName("source_availability")
    val sourceAvailability: SourceAvailability? = null,

    val stale: Boolean? = null,
    val ts: String? = null
)

@Serializable
data class FleetAttention (
    val err: String? = null,
    val node: String? = null,
    val phase: String? = null,
    val project: String? = null,
    val reason: String? = null,
    val run: String? = null,
    val task: String? = null
)

@Serializable
data class Project (
    @SerialName("acknowledged_checks")
    val acknowledgedChecks: List<String>? = null,

    @SerialName("acknowledged_count")
    val acknowledgedCount: Long? = null,

    val action: Action? = null,
    val agent: Agent? = null,

    @SerialName("agent_activity")
    val agentActivity: String? = null,

    @SerialName("agent_cli")
    val agentCLI: String? = null,

    @SerialName("attention_excluded")
    val attentionExcluded: Boolean? = null,

    @SerialName("attention_excluded_tag")
    val attentionExcludedTag: String? = null,

    @SerialName("attention_rules")
    val attentionRules: AttentionRules? = null,

    @SerialName("board_unread")
    val boardUnread: Long? = null,

    val bucket: String? = null,

    @SerialName("chat_waiting_agent")
    val chatWaitingAgent: String? = null,

    @SerialName("chat_waiting_input")
    val chatWaitingInput: Boolean? = null,

    @SerialName("check_ok")
    val checkOk: Boolean? = null,

    @SerialName("check_results")
    val checkResults: List<CheckResult>? = null,

    val claude: Claude? = null,
    val codescan: Codescan? = null,

    @SerialName("dir_missing")
    val dirMissing: Boolean? = null,

    val error: String? = null,
    val gh: Gh? = null,
    val git: Git? = null,
    val group: String? = null,

    @SerialName("icon_color")
    val iconColor: String? = null,

    @SerialName("icon_emoji")
    val iconEmoji: String? = null,

    @SerialName("icon_image")
    val iconImage: String? = null,

    @SerialName("instruction_alerts")
    val instructionAlerts: Long? = null,

    @SerialName("is_periodic")
    val isPeriodic: Boolean? = null,

    @SerialName("last_action")
    val lastAction: String? = null,

    @SerialName("last_action_summary")
    val lastActionSummary: String? = null,

    @SerialName("last_action_time")
    val lastActionTime: String? = null,

    @SerialName("last_completion")
    val lastCompletion: String? = null,

    @SerialName("last_completion_at")
    val lastCompletionAt: String? = null,

    val links: Links? = null,

    @SerialName("log_glob")
    val logGlob: String? = null,

    val monitor: Monitor? = null,
    val monogram: String? = null,
    val name: String? = null,

    @SerialName("pending_approvals")
    val pendingApprovals: Long? = null,

    @SerialName("progress_done")
    val progressDone: Long? = null,

    @SerialName("progress_total")
    val progressTotal: Long? = null,

    @SerialName("running_elapsed")
    val runningElapsed: String? = null,

    @SerialName("running_pid")
    val runningPID: Long? = null,

    @SerialName("smart_groups")
    val smartGroups: List<String>? = null,

    val stalled: Boolean? = null,
    val suggest: String? = null,

    @SerialName("suggestion_text")
    val suggestionText: String? = null,

    val tags: List<String>? = null,

    @SerialName("token_budget")
    val tokenBudget: TokenBudget? = null,

    @SerialName("unlanded_workbenches")
    val unlandedWorkbenches: List<String>? = null,

    val urgency: Long? = null,

    @SerialName("vscode_open")
    val vscodeOpen: Boolean? = null,

    val vuln: Vuln? = null,

    @SerialName("workbench_count")
    val workbenchCount: Long? = null,

    @SerialName("workbench_of")
    val workbenchOf: String? = null,

    @SerialName("working_dir")
    val workingDir: String? = null
)

@Serializable
data class Action (
    val kind: String? = null,
    val label: String? = null,
    val ref: String? = null
)

@Serializable
data class Agent (
    val phase: String? = null,

    @SerialName("run_id")
    val runID: String? = null,

    val task: String? = null,

    @SerialName("updated_at")
    val updatedAt: String? = null
)

@Serializable
data class AttentionRules (
    @SerialName("max_uncommitted_files")
    val maxUncommittedFiles: Long? = null,

    @SerialName("require_recent_commit")
    val requireRecentCommit: String? = null,

    @SerialName("stale_branch_days")
    val staleBranchDays: Long? = null
)

@Serializable
data class CheckResult (
    val acknowledged: Boolean? = null,
    val msg: String? = null,
    val name: String? = null,
    val ok: Boolean? = null
)

@Serializable
data class Claude (
    @SerialName("ended_early")
    val endedEarly: Boolean? = null,

    @SerialName("last_activity")
    val lastActivity: String? = null,

    @SerialName("last_assistant_tail")
    val lastAssistantTail: String? = null,

    @SerialName("last_model")
    val lastModel: String? = null,

    @SerialName("last_role")
    val lastRole: String? = null,

    @SerialName("last_turn_at")
    val lastTurnAt: String? = null,

    @SerialName("owned_session")
    val ownedSession: String? = null,

    @SerialName("session_count")
    val sessionCount: Long? = null,

    @SerialName("standing_goal")
    val standingGoal: String? = null,

    @SerialName("waiting_input")
    val waitingInput: Boolean? = null,

    @SerialName("waiting_since")
    val waitingSince: String? = null
)

@Serializable
data class Codescan (
    val critical: Long? = null,
    val high: Long? = null,
    val low: Long? = null,
    val medium: Long? = null,

    @SerialName("scanned_at")
    val scannedAt: String? = null,

    @SerialName("skip_reason")
    val skipReason: String? = null,

    val skipped: Boolean? = null,
    val total: Long? = null
)

@Serializable
data class Gh (
    @SerialName("awaiting_my_review")
    val awaitingMyReview: Long? = null,

    @SerialName("fetched_at")
    val fetchedAt: String? = null,

    @SerialName("my_open_prs")
    val myOpenPrs: Long? = null,

    @SerialName("open_prs")
    val openPrs: Long? = null
)

@Serializable
data class Git (
    val ahead: Long? = null,
    val behind: Long? = null,
    val branch: String? = null,
    val dirty: Boolean? = null,

    @SerialName("dirty_file_count")
    val dirtyFileCount: Long? = null,

    @SerialName("fetched_at")
    val fetchedAt: String? = null,

    @SerialName("last_commit_subject")
    val lastCommitSubject: String? = null,

    @SerialName("last_commit_time")
    val lastCommitTime: String? = null
)

@Serializable
data class Links (
    @SerialName("broken_count")
    val brokenCount: Long? = null,

    val errored: Boolean? = null,

    @SerialName("last_checked")
    val lastChecked: String? = null,

    val ok: Boolean? = null
)

@Serializable
data class Monitor (
    @SerialName("consecutive_down")
    val consecutiveDown: Long? = null,

    val environment: String? = null,

    @SerialName("last_checked")
    val lastChecked: String? = null,

    @SerialName("latency_ms")
    val latencyMS: Long? = null,

    val status: String? = null,
    val url: String? = null
)

@Serializable
data class TokenBudget (
    val limit: Long? = null,

    @SerialName("measured_at")
    val measuredAt: String? = null,

    val partial: Boolean? = null,
    val percent: Long? = null,
    val scope: String? = null,

    @SerialName("unreported_runs")
    val unreportedRuns: Long? = null,

    val used: Long? = null,
    val window: String? = null
)

@Serializable
data class Vuln (
    val critical: Long? = null,
    val high: Long? = null,
    val low: Long? = null,
    val medium: Long? = null,

    @SerialName("scanned_at")
    val scannedAt: String? = null,

    @SerialName("skip_reason")
    val skipReason: String? = null,

    val skipped: Boolean? = null,
    val total: Long? = null,
    val unknown: Long? = null
)

@Serializable
data class SmartGroup (
    val expr: String? = null,
    val matches: List<String>? = null,
    val name: String? = null
)

@Serializable
data class SourceAvailability (
    val reason: String? = null,
    val source: String? = null,
    val state: String? = null
)
