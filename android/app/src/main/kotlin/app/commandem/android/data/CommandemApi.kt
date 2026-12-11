package app.commandem.android.data

import app.commandem.android.contract.approval_decision_request.ApprovalDecisionRequest as WireApprovalDecisionRequest
import app.commandem.android.contract.approval_decision_response.ApprovalDecisionResponse as WireApprovalDecisionResponse
import app.commandem.android.contract.chat_turn_request.ChatTurnRequest as WireChatTurnRequest
import app.commandem.android.contract.health.Health as WireHealth
import app.commandem.android.model.AdmiralLane
import app.commandem.android.model.ApprovalsResponse
import app.commandem.android.model.ChatMessage
import app.commandem.android.model.OwnerStepActionResult
import app.commandem.android.model.OwnerStepsResponse
import app.commandem.android.model.ChatOptionsResponse
import app.commandem.android.model.ChatSessionTranscript
import app.commandem.android.model.ChatSessionsResponse
import app.commandem.android.model.InboxResponse
import app.commandem.android.model.PairDevicesResponse
import app.commandem.android.model.ProjectDetail
import app.commandem.android.model.QueueResponse
import app.commandem.android.model.BotsResponse
import app.commandem.android.model.BridgeResponse
import app.commandem.android.model.RunDiff
import app.commandem.android.model.RoadmapResponse
import app.commandem.android.model.StatusResponse
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URLEncoder
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.isActive
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject

/**
 * One NDJSON line from the live chat proxy (POST /api/chat): a delta,
 * the assistant's final text, a tool call/result, a confirm request, the
 * terminal result, etc. This IS the generated API-contract type
 * (app.commandem.android.contract.chat_event.ChatEvent) used directly as
 * this app's event type -- no separate domain wrapper, unlike the other
 * payloads in this file: it is a broad, purely-passthrough streaming event
 * with ~50 optional fields the composer reads selectively (event/text/
 * role/session_id/confirm_id/tool/...), and a 1:1 re-wrap would duplicate
 * every field name for no behavioral gain. See ChatDecoders.kt's doc
 * comment for the decoders that DO introduce a domain type (where a wire
 * string genuinely needs converting, e.g. to [java.time.Instant]).
 */
typealias ChatEvent = app.commandem.android.contract.chat_event.ChatEvent

/**
 * Thrown by every [CommandemApi] call. [statusCode] is null for a pure
 * network failure (no response at all -- host unreachable, timeout, TLS
 * failure); non-null for an HTTP error the server actually returned.
 * Callers distinguish 401 (bad/revoked token -- prompt re-auth) and 403
 * (a CONFIG state: dispatch disabled or this device is read-only-scoped,
 * never a reason to sign the user out) from everything else, mirroring
 * ios/Sources/CommandemAPI.swift's `APIError` cases.
 */
class ApiException(message: String, val statusCode: Int? = null) : IOException(message)

/**
 * The HTTP client for a configured `commandem web` server: the status
 * home, the unified inbox, the paged agent-run queue, one project's
 * detail, and dispatch (ack/snooze/...).
 *
 * This is a plain interface -- not because an alternate production
 * implementation is planned, but because it is the seam
 * docs/design-client-architecture.md's generated-Kotlin-types Mission
 * replaces wholesale, and the seam every screen's tests fake against
 * instead of standing up a real server.
 */
interface CommandemApi {
    /** Authenticated caller scope and server switch, separate from status data. */
    suspend fun mutationAccess(): MutationAccess = MutationAccess.Unknown

    suspend fun status(): StatusResponse
    suspend fun project(name: String): ProjectDetail
    suspend fun inbox(): InboxResponse
    suspend fun queue(limit: Int = QueueDefaults.DEFAULT_LIMIT): QueueResponse

    /**
     * POSTs an ack/snooze/open/run/stop/kill/enqueue dispatch (requires the
     * server to be started with `--allow-dispatch`, and -- for a
     * scope-paired device rather than the static token-file token -- a
     * `dispatch`-scoped pairing; see CLAUDE.md's "pair --scope" section).
     * Throws [ApiException] with the server's own explanatory message on
     * every rejection (403 config state, 400 bad request, a dispatch
     * command that itself failed). The authenticated health response must
     * explicitly allow this caller to mutate before a POST is sent. The
     * server still makes the final decision and its actual 403 reason is
     * preserved when authority changes after that probe.
     */
    suspend fun dispatch(action: String, project: String = "", flags: Map<String, String> = emptyMap())

    /** GET /api/sessions?project=X: a project's chat sessions (read-only). */
    suspend fun sessions(project: String, provider: String = "claude"): ChatSessionsResponse

    /**
     * GET /api/session?project=X&id=Y: one session's paged transcript.
     * [before]/[limit] are the additive paging params (null = the newest
     * page at the server's default size).
     */
    suspend fun sessionMessages(
        project: String,
        id: String,
        provider: String = "claude",
        before: Int? = null,
        limit: Int? = null,
    ): ChatSessionTranscript

    /** GET /api/chat/options: the discovered provider/model/effort catalog. */
    suspend fun chatOptions(project: String? = null): ChatOptionsResponse

    /**
     * POST /api/chat: resume [resume] (or start fresh when blank) and send
     * one turn, invoking [onEvent] for every streamed [ChatEvent] NDJSON
     * line as it arrives. [idempotencyKey] should be stable across a retry
     * of the SAME turn attempt (a dropped connection mid-turn) so the
     * server's idemGuard answers 409 instead of spending a second turn --
     * mint a fresh one per NEW message. One call = one turn, mirroring the
     * server's "one HTTP request = one turn" contract; this does not open
     * interactive tool-approval (`approve`) or steering, which are a later
     * pass (see android/README.md).
     */
    suspend fun sendChatTurn(
        project: String,
        resume: String,
        message: String,
        idempotencyKey: String,
        agent: String = "",
        mode: String = "",
        model: String = "",
        effort: String = "",
        approve: Boolean = false,
        steering: Boolean = false,
        onEvent: suspend (ChatEvent) -> Unit,
    )

    /**
     * POST /api/chat/decision: answer one `confirm` event of the running turn
     * [key] (the turn's idempotency key; the turn must have been sent with
     * approve = true). [scope] is "" for one time, or "project" / "global" to
     * remember an allow; the server binds the remembered pattern itself.
     */
    /**
     * POST /api/chat/steer: send one plain-text correction [text] into the
     * running turn [key] (sent with steering = true, and only once the
     * stream's hello event advertised `mobile_steer`). [id] is a client-made
     * id, reused on a retry of the SAME text so the server does not apply it
     * twice. Answers 202 on acceptance.
     */
    suspend fun chatSteer(key: String, id: String, text: String) {
        throw ApiException("This connection cannot steer a running chat.")
    }

    suspend fun chatDecision(key: String, confirmId: String, decision: String, scope: String = "") {
        throw ApiException("This connection cannot answer approvals.")
    }

    /** GET /api/approvals: the redacted, paired-device-safe pending-approval list. */
    suspend fun approvals(): ApprovalsResponse

    /**
     * POST /api/approvals/decision: allow or deny a pending approval.
     * [decision] is "allow" or "deny"; [scope] is "", "session", "project",
     * or "global" (allow-only, and only when the approval carries a
     * pattern -- see cmd/commandem/web_chat.go's handleApprovalDecision).
     * Requires --allow-dispatch like every other mutating call.
     */
    suspend fun approvalDecision(id: String, decision: String, reason: String = "", scope: String = "")

    /** GET /api/roadmap: the cross-project roadmap rollup + mission board + campaigns. */
    suspend fun roadmap(): RoadmapResponse

    /**
     * GET /api/run/diff?project&branch: the server-computed, redacted, capped
     * merge-base diff of one finished run's branch (same endpoint as iOS
     * `runDiff`). Read-only. Default throws so existing fakes keep compiling.
     */
    suspend fun runDiff(project: String, branch: String): RunDiff =
        throw ApiException("Diffs are not available here.")

    /** GET /api/bots: squadron templates and Loadout names. Read-only. */
    suspend fun bots(): BotsResponse =
        throw ApiException("Bots are not available here.")

    /** GET /api/bridge: tile counts and capped project cards (same as the web Bridge). Read-only. */
    suspend fun bridge(): BridgeResponse =
        throw ApiException("The Bridge is not available here.")

    /** GET /api/pair/devices: the read-only paired-device roster (never a token). */
    suspend fun pairDevices(): PairDevicesResponse

    /** GET /api/steps: the open owner steps (Your steps). Read-only. */
    suspend fun ownerSteps(): OwnerStepsResponse =
        throw ApiException("Your steps are not available here.")

    /**
     * POST /api/steps/answer: answer a decision by the 1-based [optionIndex]
     * into the step's own options, echoing the [optionsHash] it was shown
     * with. Never sends option text. Needs dispatch scope.
     */
    suspend fun answerOwnerStep(id: String, optionIndex: Int, optionsHash: String): OwnerStepActionResult =
        throw ApiException("Your steps are not available here.")

    /** POST /api/steps/done: mark a task step done. Needs dispatch scope. */
    suspend fun markOwnerStepDone(id: String): OwnerStepActionResult =
        throw ApiException("Your steps are not available here.")

    /** GET /api/admiral: where the Admiral chat stands (no transcript). */
    suspend fun admiral(): AdmiralLane =
        throw ApiException("The Admiral is not available here.")

    /**
     * POST /api/admiral/say: stage one note for the Admiral. The server frames
     * it as a paired-device note, never as the owner's own words. Returns the
     * staged note id.
     */
    suspend fun admiralSay(text: String): String =
        throw ApiException("The Admiral is not available here.")

    /**
     * The Admiral's thread, read through the ordinary session route using the
     * lane's `project` and `session_id` (GET /api/admiral names both). Empty
     * when either is unknown, such as an older server or a lane with no
     * session yet; nothing is requested in that case.
     */
    suspend fun admiralTranscript(lane: AdmiralLane): List<ChatMessage> {
        val project = lane.project
        val session = lane.sessionId
        if (project.isNullOrBlank() || session.isNullOrBlank()) return emptyList()
        return sessionMessages(project, session).messages
    }
}

/** `?limit=N` defaults/ceiling for GET /api/queue, mirroring the server's
 * own `webQueueDefaultLimit`/`webQueueMaxLimit` (cmd/commandem/web.go) so
 * the client never asks for something the server would silently clamp
 * anyway -- the "Load more" affordance in QueueScreen increments by this
 * default and [clampQueueLimit] keeps it inside the same ceiling.
 */
object QueueDefaults {
    const val DEFAULT_LIMIT = 50
    const val MAX_LIMIT = 500
}

/**
 * Clamps a requested `/api/queue` page size the same way the server's
 * `queueLimitFromRequest` does: non-positive falls back to the default,
 * anything above the ceiling is capped to it. Kept pure (no I/O) so
 * QueueScreen's "Load more" paging step is unit-testable without a
 * server -- see CommandemApiTest.
 */
internal fun clampQueueLimit(requested: Int): Int = when {
    requested <= 0 -> QueueDefaults.DEFAULT_LIMIT
    requested > QueueDefaults.MAX_LIMIT -> QueueDefaults.MAX_LIMIT
    else -> requested
}

/**
 * Trims whitespace and a trailing slash so path concatenation never
 * produces a doubled or missing `/`. Mirrors ios/Sources/CommandemAPI.
 * swift's private `normalizedBase`.
 */
internal fun normalizeBaseUrl(raw: String): String {
    var base = raw.trim()
    while (base.endsWith("/")) base = base.dropLast(1)
    return base
}

internal fun statusUrl(base: String): String = "${normalizeBaseUrl(base)}/api/status"
internal fun healthUrl(base: String): String = "${normalizeBaseUrl(base)}/api/health"
internal fun inboxUrl(base: String): String = "${normalizeBaseUrl(base)}/api/inbox"
internal fun queueUrl(base: String, limit: Int): String =
    "${normalizeBaseUrl(base)}/api/queue?limit=${clampQueueLimit(limit)}"
internal fun projectUrl(base: String, name: String): String {
    val encoded = URLEncoder.encode(name, "UTF-8")
    return "${normalizeBaseUrl(base)}/api/project?name=$encoded"
}
internal fun botsUrl(base: String): String = "${normalizeBaseUrl(base)}/api/bots"
internal fun bridgeUrl(base: String): String = "${normalizeBaseUrl(base)}/api/bridge"
internal fun runDiffUrl(base: String, project: String, branch: String): String {
    val p = URLEncoder.encode(project, "UTF-8")
    val b = URLEncoder.encode(branch, "UTF-8")
    return "${normalizeBaseUrl(base)}/api/run/diff?project=$p&branch=$b"
}
internal fun dispatchUrl(base: String): String = "${normalizeBaseUrl(base)}/api/dispatch"
internal fun sessionsUrl(base: String, project: String, provider: String): String {
    val p = URLEncoder.encode(project, "UTF-8")
    val pr = URLEncoder.encode(provider, "UTF-8")
    return "${normalizeBaseUrl(base)}/api/sessions?project=$p&provider=$pr"
}
internal fun sessionUrl(
    base: String,
    project: String,
    id: String,
    provider: String,
    before: Int?,
    limit: Int?,
): String {
    val sb = StringBuilder(normalizeBaseUrl(base))
        .append("/api/session?project=").append(URLEncoder.encode(project, "UTF-8"))
        .append("&id=").append(URLEncoder.encode(id, "UTF-8"))
        .append("&provider=").append(URLEncoder.encode(provider, "UTF-8"))
    if (before != null) sb.append("&before=").append(before)
    if (limit != null) sb.append("&limit=").append(limit)
    return sb.toString()
}
internal fun chatOptionsUrl(base: String, project: String?): String {
    val root = "${normalizeBaseUrl(base)}/api/chat/options"
    return if (project.isNullOrBlank()) root else "$root?project=${URLEncoder.encode(project, "UTF-8")}"
}
internal fun chatUrl(base: String): String = "${normalizeBaseUrl(base)}/api/chat"
internal fun chatDecisionUrl(base: String): String = "${normalizeBaseUrl(base)}/api/chat/decision"
internal fun chatSteerUrl(base: String): String = "${normalizeBaseUrl(base)}/api/chat/steer"
internal fun approvalsUrl(base: String): String = "${normalizeBaseUrl(base)}/api/approvals"
internal fun approvalDecisionUrl(base: String): String = "${normalizeBaseUrl(base)}/api/approvals/decision"
internal fun roadmapUrl(base: String): String = "${normalizeBaseUrl(base)}/api/roadmap"
internal fun pairDevicesUrl(base: String): String = "${normalizeBaseUrl(base)}/api/pair/devices"
internal fun stepsUrl(base: String): String = "${normalizeBaseUrl(base)}/api/steps"
internal fun stepAnswerUrl(base: String): String = "${normalizeBaseUrl(base)}/api/steps/answer"
internal fun stepDoneUrl(base: String): String = "${normalizeBaseUrl(base)}/api/steps/done"
internal fun admiralUrl(base: String): String = "${normalizeBaseUrl(base)}/api/admiral"
internal fun admiralSayUrl(base: String): String = "${normalizeBaseUrl(base)}/api/admiral/say"
internal fun pairUrl(base: String): String = "${normalizeBaseUrl(base)}/api/pair"

/**
 * Builds the POST /api/chat body off the GENERATED contract type
 * (app.commandem.android.contract.chat_turn_request.ChatTurnRequest).
 * Interactive approval/steering/privacy fields are left unset (null/
 * default) -- this is the plain read+converse turn, not yet the
 * approval-gated or steering surface (see android/README.md). Pure/
 * testable without a server.
 */
internal fun chatTurnRequestJson(
    project: String,
    agent: String,
    resume: String,
    message: String,
    mode: String,
    model: String,
    effort: String,
    idempotencyKey: String,
    approve: Boolean = false,
    steering: Boolean = false,
): String {
    val request = WireChatTurnRequest(
        project = project,
        agent = agent,
        resume = resume,
        message = message,
        mode = mode,
        model = model,
        effort = effort,
        idempotencyKey = idempotencyKey,
        approve = approve.takeIf { it },
        steering = steering.takeIf { it },
    )
    return lenientApiJson.encodeToString(WireChatTurnRequest.serializer(), request)
}

/**
 * Builds the POST /api/approvals/decision body off the GENERATED contract
 * type. A blank [reason]/[scope] is omitted (sent as JSON `null`, not an
 * empty string) so the server's own "" defaults apply, mirroring
 * [dispatchRequestJson]'s blank-project omission.
 */
internal fun approvalDecisionRequestJson(id: String, decision: String, reason: String, scope: String): String {
    val request = WireApprovalDecisionRequest(
        id = id,
        decision = decision,
        reason = reason.takeIf { it.isNotBlank() },
        scope = scope.takeIf { it.isNotBlank() },
        source = "mobile",
    )
    return lenientApiJson.encodeToString(WireApprovalDecisionRequest.serializer(), request)
}

/**
 * Builds the POST /api/dispatch body, mirroring `webDispatchRequest`'s
 * wire shape and ios/Sources/CommandemAPI.swift's `dispatch` (project
 * omitted entirely when blank -- kill-by-run/kill-all are the only
 * actions that dispatch without one; see `webDispatchArgv`). Pure/
 * testable without a server.
 */
internal fun dispatchRequestJson(action: String, project: String, flags: Map<String, String>): String {
    val request = WireDispatchRequest(
        action = action,
        project = project.takeIf { it.isNotBlank() },
        flags = flags.takeIf { it.isNotEmpty() }?.let { values -> buildJsonObject { values.forEach { (key, value) -> put(key, JsonPrimitive(value)) } } },
    )
    return lenientApiJson.encodeToString(WireDispatchRequest.serializer(), request)
}

/**
 * Reads the server's `{"error":"..."}` body (the shape every rejection
 * path in cmd/commandem/web.go writes) off either the success or error
 * stream, for a readable [ApiException] message instead of a bare status
 * code.
 */
private fun HttpURLConnection.readErrorMessage(): String? {
    val stream = errorStream ?: return null
    val body = stream.bufferedReader().use { it.readText() }
    return try {
        lenientApiJson.decodeFromString(WireDispatchResponse.serializer(), body).error
            ?.takeIf { it.isNotBlank() }
    } catch (_: Exception) {
        // A body that is not the server's own JSON error (a crash dump, a proxy
        // page, a path) is never shown; the caller falls back to plain words.
        null
    }
}

/** Real [CommandemApi] over a configured [Connection]. */
class HttpCommandemApi(internal val connection: Connection) : CommandemApi {
    override suspend fun mutationAccess(): MutationAccess = try {
        get(healthUrl(connection.baseUrl)) { raw ->
            val health = lenientApiJson.decodeFromString(WireHealth.serializer(), raw)
            when {
                health.deviceScope == "read" -> MutationAccess(
                    reason = "This device is read-only. Re-pair with dispatch scope to allow actions.",
                )
                health.deviceScope != "dispatch" -> MutationAccess(
                    reason = "The server has not confirmed this device's dispatch scope.",
                )
                health.allowDispatch == false -> MutationAccess(
                    reason = "Dispatch is disabled on the server (--allow-dispatch is off).",
                )
                health.ok != true || health.allowDispatch != true -> MutationAccess(
                    reason = "The server has not confirmed that dispatch is enabled.",
                )
                else -> MutationAccess(canMutate = true, reason = null)
            }
        }
    } catch (error: CancellationException) {
        throw error
    } catch (error: ApiException) {
        throw error
    } catch (_: Exception) {
        throw ApiException("Could not verify this device's permissions. No action was sent.")
    }

    // A successful old pairing or cached screen probe is insufficient: scope
    // can be revoked while a screen is open. Every POST checks current server
    // authority again, and an unverified result fails before opening the POST.
    private suspend fun requireMutationAccess() {
        val access = mutationAccess()
        if (!access.canMutate) {
            throw ApiException(access.reason ?: "This device cannot send actions.")
        }
    }

    override suspend fun status(): StatusResponse =
        get(statusUrl(connection.baseUrl), StatusDecoder::decode)

    override suspend fun project(name: String): ProjectDetail =
        get(projectUrl(connection.baseUrl, name), ProjectDetailDecoder::decode)

    override suspend fun bots(): BotsResponse =
        get(botsUrl(connection.baseUrl), BotsDecoder::decode)

    override suspend fun bridge(): BridgeResponse =
        get(bridgeUrl(connection.baseUrl), BridgeDecoder::decode)

    override suspend fun runDiff(project: String, branch: String): RunDiff =
        get(runDiffUrl(connection.baseUrl, project, branch), RunDiffDecoder::decode)

    override suspend fun inbox(): InboxResponse =
        get(inboxUrl(connection.baseUrl), InboxDecoder::decode)

    override suspend fun queue(limit: Int): QueueResponse =
        get(queueUrl(connection.baseUrl, limit), QueueDecoder::decode)

    override suspend fun dispatch(action: String, project: String, flags: Map<String, String>) {
        requireMutationAccess()
        val response = post(dispatchUrl(connection.baseUrl), dispatchRequestJson(action, project, flags))
        val decoded = try {
            lenientApiJson.decodeFromString(WireDispatchResponse.serializer(), response)
        } catch (_: Exception) {
            throw ApiException("Unexpected response from the server.")
        }
        if (decoded.ok != true) {
            throw ApiException(decoded.error?.takeIf { it.isNotBlank() } ?: "Dispatch failed.")
        }
    }

    override suspend fun sessions(project: String, provider: String): ChatSessionsResponse =
        get(sessionsUrl(connection.baseUrl, project, provider), SessionsDecoder::decode)

    override suspend fun sessionMessages(
        project: String,
        id: String,
        provider: String,
        before: Int?,
        limit: Int?,
    ): ChatSessionTranscript =
        get(sessionUrl(connection.baseUrl, project, id, provider, before, limit), SessionMessagesDecoder::decode)

    override suspend fun chatOptions(project: String?): ChatOptionsResponse =
        get(chatOptionsUrl(connection.baseUrl, project), ChatOptionsDecoder::decode)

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
    ) = withContext(Dispatchers.IO) {
        requireMutationAccess()
        withCommandemConnection(chatUrl(connection.baseUrl), connection.pin) { connectionAttempt ->
            connectionAttempt.requestMethod = "POST"
            connectionAttempt.doOutput = true
            connectionAttempt.connectTimeout = TIMEOUT_MS
            // A turn can run for minutes (an agent working through tool
            // calls); the ordinary 15s TIMEOUT_MS is for a single request/
            // response round trip, not a long-lived stream.
            connectionAttempt.readTimeout = CHAT_READ_TIMEOUT_MS
            connectionAttempt.setRequestProperty("Authorization", "Bearer ${connection.token}")
            connectionAttempt.setRequestProperty("Content-Type", "application/json")
            val body = chatTurnRequestJson(project, agent, resume, message, mode, model, effort, idempotencyKey, approve, steering)
            connectionAttempt.outputStream.use { it.write(body.toByteArray(Charsets.UTF_8)) }
            val code = connectionAttempt.responseCode
            if (code != HttpURLConnection.HTTP_OK) throw apiExceptionFor(connectionAttempt, code)
            val reader = connectionAttempt.inputStream.bufferedReader()
            while (isActive) {
                val line = reader.readLine() ?: break
                if (line.isBlank()) continue
                // A line this client doesn't recognize (a future event kind,
                // or a torn/partial line) is skipped rather than aborting the
                // whole turn -- the same forward-compatible, degrade-rather-
                // than-crash contract every other decoder in this app follows.
                val event = try {
                    lenientApiJson.decodeFromString(ChatEvent.serializer(), line)
                } catch (_: Exception) {
                    null
                }
                if (event != null) onEvent(event)
            }
        }
    }

    override suspend fun chatSteer(key: String, id: String, text: String) {
        requireMutationAccess()
        val body = buildJsonObject {
            put("key", JsonPrimitive(key))
            put("id", JsonPrimitive(id))
            put("text", JsonPrimitive(text))
        }.toString()
        post(chatSteerUrl(connection.baseUrl), body, alsoAccept = HttpURLConnection.HTTP_ACCEPTED)
    }

    override suspend fun chatDecision(key: String, confirmId: String, decision: String, scope: String) {
        requireMutationAccess()
        val body = buildJsonObject {
            put("key", JsonPrimitive(key))
            put("confirm_id", JsonPrimitive(confirmId))
            put("decision", JsonPrimitive(decision))
            if (scope.isNotBlank()) put("scope", JsonPrimitive(scope))
            put("source", JsonPrimitive("mobile"))
        }.toString()
        post(chatDecisionUrl(connection.baseUrl), body)
    }

    override suspend fun approvals(): ApprovalsResponse =
        get(approvalsUrl(connection.baseUrl), ApprovalsDecoder::decode)

    override suspend fun approvalDecision(id: String, decision: String, reason: String, scope: String) {
        requireMutationAccess()
        val response = post(approvalDecisionUrl(connection.baseUrl), approvalDecisionRequestJson(id, decision, reason, scope))
        val decoded = try {
            lenientApiJson.decodeFromString(WireApprovalDecisionResponse.serializer(), response)
        } catch (_: Exception) {
            throw ApiException("Unexpected response from the server.")
        }
        if (decoded.ok != true) throw ApiException("The decision was not accepted.")
        // Optional generated fields support older display payloads, but this
        // receipt must confirm the exact mutation before the UI reports it.
        if (decoded.id.isNullOrBlank() || decoded.decision.isNullOrBlank() ||
            decoded.id != id || decoded.decision != decision
        ) {
            throw ApiException("The server did not confirm the requested approval decision.")
        }
    }

    override suspend fun roadmap(): RoadmapResponse =
        get(roadmapUrl(connection.baseUrl), RoadmapDecoder::decode)

    override suspend fun pairDevices(): PairDevicesResponse =
        get(pairDevicesUrl(connection.baseUrl), PairDevicesDecoder::decode)

    override suspend fun ownerSteps(): OwnerStepsResponse =
        get(stepsUrl(connection.baseUrl), OwnerStepsDecoder::decode)

    override suspend fun answerOwnerStep(id: String, optionIndex: Int, optionsHash: String): OwnerStepActionResult {
        requireMutationAccess()
        val body = lenientApiJson.encodeToString(
            WireOwnerStepAnswerRequest.serializer(),
            WireOwnerStepAnswerRequest(id = id, option_index = optionIndex, options_hash = optionsHash),
        )
        return OwnerStepsDecoder.decodeAction(post(stepAnswerUrl(connection.baseUrl), body))
    }

    override suspend fun markOwnerStepDone(id: String): OwnerStepActionResult {
        requireMutationAccess()
        val body = lenientApiJson.encodeToString(WireOwnerStepDoneRequest.serializer(), WireOwnerStepDoneRequest(id))
        return OwnerStepsDecoder.decodeAction(post(stepDoneUrl(connection.baseUrl), body))
    }

    override suspend fun admiral(): AdmiralLane =
        get(admiralUrl(connection.baseUrl)) { raw ->
            try {
                AdmiralDecoder.decodeLane(raw)
            } catch (_: Exception) {
                throw ApiException("Unexpected response from the server.")
            }
        }

    override suspend fun admiralSay(text: String): String {
        val trimmed = text.trim()
        if (trimmed.isEmpty()) throw ApiException("Write a note first.")
        requireMutationAccess()
        val body = lenientApiJson.encodeToString(WireAdmiralSayRequest.serializer(), WireAdmiralSayRequest(trimmed))
        return AdmiralDecoder.decodeSay(post(admiralSayUrl(connection.baseUrl), body))
    }

    private suspend fun <T> get(address: String, decode: (String) -> T): T = withContext(Dispatchers.IO) {
        withCommandemConnection(address, connection.pin) { connectionAttempt ->
            connectionAttempt.requestMethod = "GET"
            connectionAttempt.connectTimeout = TIMEOUT_MS
            connectionAttempt.readTimeout = TIMEOUT_MS
            connectionAttempt.setRequestProperty("Authorization", "Bearer ${connection.token}")
            val code = connectionAttempt.responseCode
            if (code != HttpURLConnection.HTTP_OK) throw apiExceptionFor(connectionAttempt, code)
            val body = connectionAttempt.inputStream.bufferedReader().use { it.readText() }
            decode(body)
        }
    }

    private suspend fun post(address: String, body: String, alsoAccept: Int? = null): String = withContext(Dispatchers.IO) {
        withCommandemConnection(address, connection.pin) { connectionAttempt ->
            connectionAttempt.requestMethod = "POST"
            connectionAttempt.doOutput = true
            connectionAttempt.connectTimeout = TIMEOUT_MS
            connectionAttempt.readTimeout = TIMEOUT_MS
            connectionAttempt.setRequestProperty("Authorization", "Bearer ${connection.token}")
            connectionAttempt.setRequestProperty("Content-Type", "application/json")
            connectionAttempt.outputStream.use { it.write(body.toByteArray(Charsets.UTF_8)) }
            val code = connectionAttempt.responseCode
            // 200 is the ONLY success shape /api/dispatch writes (see
            // handleDispatch: it always responds 200, even for a dispatch
            // command that itself failed -- {"ok":false,"error":"..."} is
            // how that failure is distinguished, not the status code). A
            // non-200 here is therefore always a rejection (401/403/...).
            // /api/chat/steer alone answers 202 (submitted); [alsoAccept] admits it.
            if (code != HttpURLConnection.HTTP_OK && code != alsoAccept) throw apiExceptionFor(connectionAttempt, code)
            connectionAttempt.inputStream.bufferedReader().use { it.readText() }
        }
    }

    private fun apiExceptionFor(connectionAttempt: HttpURLConnection, code: Int): ApiException {
        val serverMessage = connectionAttempt.readErrorMessage()
        val message = when (code) {
            401 -> "Unauthorized. Sign in again."
            403 -> serverMessage
                ?: "This action is disabled on the server (start `commandem web` with --allow-dispatch)."
            else -> serverMessage ?: "Request failed ($code)."
        }
        return ApiException(message, code)
    }

    private companion object {
        const val TIMEOUT_MS = 15_000

        // A chat turn streams for as long as the agent takes to finish its
        // work (tool calls, a long response); 0 = no read timeout (block
        // until the server closes the stream or sends a `result` event).
        // Cancelling the enclosing coroutine (e.g. the screen leaving
        // composition) still stops delivery via the `isActive` check in
        // sendChatTurn's read loop, though the blocking readLine() call
        // itself only returns between lines, not mid-read.
        const val CHAT_READ_TIMEOUT_MS = 0
    }
}
