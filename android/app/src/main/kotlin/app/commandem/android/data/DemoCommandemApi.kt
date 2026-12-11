package app.commandem.android.data

import app.commandem.android.model.ApprovalsResponse
import app.commandem.android.model.BotLoadout
import app.commandem.android.model.BotTemplate
import app.commandem.android.model.BotsResponse
import app.commandem.android.model.BridgeResponse
import app.commandem.android.model.BridgeTile
import app.commandem.android.model.ChatOptionsResponse
import app.commandem.android.model.ChatSession
import app.commandem.android.model.ChatSessionTranscript
import app.commandem.android.model.ChatSessionsResponse
import app.commandem.android.model.InboxResponse
import app.commandem.android.model.PairDevicesResponse
import app.commandem.android.model.ProjectCheck
import app.commandem.android.model.ProjectDetail
import app.commandem.android.model.QueueResponse
import app.commandem.android.model.RoadmapResponse
import app.commandem.android.model.StatusResponse

/** A read-only version of the real screens using only bundled and in-memory sample data. */
internal class DemoCommandemApi(private val loadStatus: suspend () -> StatusResponse) : CommandemApi {
    override suspend fun mutationAccess() = MutationAccess(reason = "Demo data is read-only.")
    override suspend fun status() = loadStatus()

    override suspend fun project(name: String): ProjectDetail {
        val fleet = loadStatus()
        val project = (fleet.attention + fleet.active + fleet.idle).firstOrNull { it.name == name }
            ?: throw ApiException("Sample project is unavailable.", 404)
        return ProjectDetail(
            project.name, project.workingDir, project.bucket, project.summary, project.suggest,
            project.gitBranch, project.gitDirty, project.gitAhead, project.gitBehind,
            listOf(ProjectCheck("Build", true), ProjectCheck("Integration tests", false)),
        )
    }

    override suspend fun inbox() = InboxResponse(
        items = DemoData.inbox,
        total = DemoData.inbox.size,
        byKind = DemoData.inbox.groupingBy { it.kind }.eachCount(),
    )

    override suspend fun queue(limit: Int) = QueueResponse(
        runs = DemoData.runs,
        total = DemoData.runs.size,
        counts = DemoData.runs.groupingBy { it.phase }.eachCount(),
    )

    override suspend fun bots() = BotsResponse(
        templates = listOf(
            BotTemplate("review-pair", "Two reviewers read the same change.", 1, builtin = true, shadowsBuiltin = false),
            BotTemplate("nightly-sweep", "Tidy the roadmap and report.", 3, builtin = false, shadowsBuiltin = false),
            BotTemplate("audit", "", 2, builtin = false, shadowsBuiltin = true),
        ),
        loadouts = listOf(BotLoadout("careful", "Careful", false, "claude"), BotLoadout("fast", "Fast", true, "")),
        loadoutsError = null,
    )

    override suspend fun bridge() = BridgeResponse(
        generatedAt = "",
        tiles = listOf(
            BridgeTile("waiting", "Decisions", "ok", DemoData.inbox.count { it.kind == "approval" || it.kind == "plan" }, "Sample data", "Sample counts.", null),
            BridgeTile("running", "Running", "ok", DemoData.runs.count { it.phase == "executing" }, "Sample data", "Sample counts.", null),
            BridgeTile("queued", "Queued", "ok", DemoData.runs.count { it.phase == "queued" }, "Sample data", "Sample counts.", null),
            BridgeTile("failed", "Failed, last 24h", "ok", 0, "Sample data", "Sample counts.", null),
        ),
        cards = emptyList(), cardsTotal = 0, cardCap = 6, rowCap = 3, sources = emptyMap(), stale = false,
    )

    override suspend fun approvals() = ApprovalsResponse(DemoData.approvals, DemoData.approvals.size)

    override suspend fun roadmap() = RoadmapResponse(
        projects = DemoData.rollups,
        active = DemoData.missions.count { it.status == "now" },
        missionsDone = DemoData.rollups.sumOf { it.done },
        missionsTotal = DemoData.rollups.sumOf { it.total },
        missions = DemoData.missions,
        campaigns = emptyList(),
    )

    override suspend fun sessions(project: String, provider: String) = ChatSessionsResponse(
        project, provider,
        listOf(
            ChatSession(DemoData.SESSION, provider, "Fix the flaky integration check", null, DemoData.chat.size, null, null),
            ChatSession("sample-session-2", provider, "Add request logging to the status handler", null, 6, null, null),
        ),
    )

    override suspend fun sessionMessages(
        project: String, id: String, provider: String, before: Int?, limit: Int?,
    ) = ChatSessionTranscript(
        project, provider, id, null, null, DemoData.chat,
        hasMore = false, nextBefore = null, truncated = false,
    )

    override suspend fun chatOptions(project: String?) = ChatOptionsResponse(emptyList())
    override suspend fun pairDevices() = PairDevicesResponse(1, emptyList())
    override suspend fun dispatch(action: String, project: String, flags: Map<String, String>) = readOnly()
    override suspend fun approvalDecision(id: String, decision: String, reason: String, scope: String) = readOnly()
    override suspend fun sendChatTurn(
        project: String, resume: String, message: String, idempotencyKey: String,
        agent: String, mode: String, model: String, effort: String, approve: Boolean, steering: Boolean, onEvent: suspend (ChatEvent) -> Unit,
    ) = readOnly()

    private fun readOnly(): Nothing = throw ApiException("Demo data is read-only.", 403)
}

internal fun commandemApiFor(
    demo: CommandemApi?,
    connection: Connection?,
    liveFactory: (Connection) -> CommandemApi,
): CommandemApi? = demo ?: connection?.let(liveFactory)
