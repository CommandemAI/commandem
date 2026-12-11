package app.commandem.android.ui

import app.commandem.android.data.ApiException
import app.commandem.android.data.ChatEvent
import app.commandem.android.data.CommandemApi
import app.commandem.android.data.MutationAccess
import app.commandem.android.model.ApprovalsResponse
import app.commandem.android.model.ChatOptionsResponse
import app.commandem.android.model.ChatSessionTranscript
import app.commandem.android.model.ChatSessionsResponse
import app.commandem.android.model.InboxResponse
import app.commandem.android.model.PairDevicesResponse
import app.commandem.android.model.ProjectDetail
import app.commandem.android.model.QueueResponse
import app.commandem.android.model.RoadmapResponse
import app.commandem.android.model.StatusResponse

/**
 * A minimal in-memory [CommandemApi] for instrumented UI tests that need
 * a real adaptive-layout host (e.g. [HomeAdaptiveHost]) wired to
 * something, without a server. [statusToReturn]/[projectsByName] are the
 * only two call shapes [HomeAdaptiveHostStateRestorationTest] actually
 * exercises; every other method throws [NotImplementedError] on purpose
 * -- a test that reaches one of them is exercising a path this fake does
 * not cover and should fail loudly rather than silently return a made-up
 * value.
 */
internal class FakeCommandemApi(
    private val statusToReturn: StatusResponse,
    private val projectsByName: Map<String, ProjectDetail>,
) : CommandemApi {
    override suspend fun mutationAccess(): MutationAccess = MutationAccess(canMutate = false, reason = "fake: read-only in this test")
    override suspend fun status(): StatusResponse = statusToReturn
    override suspend fun project(name: String): ProjectDetail =
        projectsByName[name] ?: throw ApiException("fake: no such project $name")
    override suspend fun inbox(): InboxResponse = throw NotImplementedError("not exercised by this test")
    override suspend fun queue(limit: Int): QueueResponse = throw NotImplementedError("not exercised by this test")
    override suspend fun dispatch(action: String, project: String, flags: Map<String, String>) =
        throw NotImplementedError("not exercised by this test")
    override suspend fun sessions(project: String, provider: String): ChatSessionsResponse =
        throw NotImplementedError("not exercised by this test")
    override suspend fun sessionMessages(
        project: String,
        id: String,
        provider: String,
        before: Int?,
        limit: Int?,
    ): ChatSessionTranscript = throw NotImplementedError("not exercised by this test")
    override suspend fun chatOptions(project: String?): ChatOptionsResponse =
        throw NotImplementedError("not exercised by this test")
    override suspend fun sendChatTurn(
        project: String,
        resume: String,
        message: String,
        idempotencyKey: String,
        agent: String,
        mode: String,
        model: String,
        effort: String,
        approve: Boolean,
        steering: Boolean,
        onEvent: suspend (ChatEvent) -> Unit,
    ) = throw NotImplementedError("not exercised by this test")
    override suspend fun approvals(): ApprovalsResponse = throw NotImplementedError("not exercised by this test")
    override suspend fun approvalDecision(id: String, decision: String, reason: String, scope: String) =
        throw NotImplementedError("not exercised by this test")
    override suspend fun roadmap(): RoadmapResponse = throw NotImplementedError("not exercised by this test")
    override suspend fun pairDevices(): PairDevicesResponse = throw NotImplementedError("not exercised by this test")
}
