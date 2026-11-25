package app.commandem.android.data

import app.commandem.android.model.Approval
import app.commandem.android.model.ApprovalsResponse
import app.commandem.android.model.ChatMessage
import app.commandem.android.model.ChatOptionsResponse
import app.commandem.android.model.ChatSession
import app.commandem.android.model.ChatSessionTranscript
import app.commandem.android.model.ChatSessionsResponse
import app.commandem.android.model.InboxItem
import app.commandem.android.model.InboxResponse
import app.commandem.android.model.PairDevicesResponse
import app.commandem.android.model.ProjectCheck
import app.commandem.android.model.ProjectDetail
import app.commandem.android.model.QueueResponse
import app.commandem.android.model.RoadmapMission
import app.commandem.android.model.RoadmapProjectRollup
import app.commandem.android.model.RoadmapResponse
import app.commandem.android.model.Run
import app.commandem.android.model.StatusResponse

/** A read-only version of the real screens using only bundled and in-memory sample data. */
internal class DemoCommandemApi(private val loadStatus: suspend () -> StatusResponse) : CommandemApi {
    private val demoProject = "aurora-api"
    private val demoSession = "sample-session"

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
        items = listOf(
            InboxItem(
                kind = "approval", urgency = 1, project = demoProject,
                title = "Review the sample integration run", detail = "The check is waiting for a decision.",
                ref = "sample-approval", action = "", url = null, age = "Just now",
                created = null, node = null, risk = null, riskWhy = null,
            ),
        ),
        total = 1, byKind = mapOf("approval" to 1),
    )

    override suspend fun queue(limit: Int) = QueueResponse(
        runs = listOf(
            Run(
                runId = "sample-run", project = demoProject, task = "Verify the status endpoint",
                phase = "awaiting-approval", kind = null, account = null, err = null, outTokens = 0,
                startedAt = null, live = null, node = null, swarmId = null, swarmWorker = null,
            ),
        ),
        total = 1, counts = mapOf("awaiting-approval" to 1),
    )

    override suspend fun approvals() = ApprovalsResponse(
        approvals = listOf(
            Approval(
                id = "sample-approval", project = demoProject, tool = "Run tests",
                preview = "Run the sample integration suite", diff = null, pattern = null,
                kind = null, runId = "sample-run", createdAt = null,
            ),
        ),
        count = 1,
    )

    override suspend fun roadmap() = RoadmapResponse(
        projects = listOf(RoadmapProjectRollup(demoProject, "Verify status endpoint", 0, 1)),
        active = 1, missionsDone = 0, missionsTotal = 1,
        missions = listOf(RoadmapMission(demoProject, "sample-mission", 1, "Verify status endpoint",
            "now", "Review the sample integration check.", null, 1, 2)),
        campaigns = emptyList(),
    )

    override suspend fun sessions(project: String, provider: String) = ChatSessionsResponse(
        project, provider,
        listOf(ChatSession(demoSession, provider, "Investigate the status endpoint", null, 2, null, null)),
    )

    override suspend fun sessionMessages(
        project: String, id: String, provider: String, before: Int?, limit: Int?,
    ) = ChatSessionTranscript(
        project, provider, id, null, null,
        listOf(
            ChatMessage("user", "What did the status check find?", null, emptyList()),
            ChatMessage("assistant", "The endpoint responded. The integration check is waiting for review.", null, emptyList()),
        ),
        hasMore = false, nextBefore = null, truncated = false,
    )

    override suspend fun chatOptions(project: String?) = ChatOptionsResponse(emptyList())
    override suspend fun pairDevices() = PairDevicesResponse(1, emptyList())
    override suspend fun dispatch(action: String, project: String, flags: Map<String, String>) = readOnly()
    override suspend fun approvalDecision(id: String, decision: String, reason: String, scope: String) = readOnly()
    override suspend fun sendChatTurn(
        project: String, resume: String, message: String, idempotencyKey: String,
        agent: String, mode: String, model: String, effort: String, onEvent: suspend (ChatEvent) -> Unit,
    ) = readOnly()

    private fun readOnly(): Nothing = throw ApiException("Demo data is read-only.", 403)
}

internal fun commandemApiFor(
    demo: CommandemApi?,
    connection: Connection?,
    liveFactory: (Connection) -> CommandemApi,
): CommandemApi? = demo ?: connection?.let(liveFactory)
