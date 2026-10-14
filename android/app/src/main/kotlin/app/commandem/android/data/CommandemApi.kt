package app.commandem.android.data

import app.commandem.android.model.InboxResponse
import app.commandem.android.model.ProjectDetail
import app.commandem.android.model.QueueResponse
import app.commandem.android.model.StatusResponse
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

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
     * command that itself failed) -- this client NEVER re-derives whether
     * an action is allowed, it attempts it and surfaces exactly what the
     * server says, the same "shell owns no business logic" contract
     * [CommandemApi]'s read calls follow.
     */
    suspend fun dispatch(action: String, project: String = "", flags: Map<String, String> = emptyMap())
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
internal fun inboxUrl(base: String): String = "${normalizeBaseUrl(base)}/api/inbox"
internal fun queueUrl(base: String, limit: Int): String =
    "${normalizeBaseUrl(base)}/api/queue?limit=${clampQueueLimit(limit)}"
internal fun projectUrl(base: String, name: String): String {
    val encoded = URLEncoder.encode(name, "UTF-8")
    return "${normalizeBaseUrl(base)}/api/project?name=$encoded"
}
internal fun dispatchUrl(base: String): String = "${normalizeBaseUrl(base)}/api/dispatch"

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
        flags = flags.takeIf { it.isNotEmpty() },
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
        body.takeIf { it.isNotBlank() }
    }
}

/** Real [CommandemApi] over a configured [Connection]. */
class HttpCommandemApi(private val connection: Connection) : CommandemApi {
    override suspend fun status(): StatusResponse =
        get(statusUrl(connection.baseUrl), StatusDecoder::decode)

    override suspend fun project(name: String): ProjectDetail =
        get(projectUrl(connection.baseUrl, name), ProjectDetailDecoder::decode)

    override suspend fun inbox(): InboxResponse =
        get(inboxUrl(connection.baseUrl), InboxDecoder::decode)

    override suspend fun queue(limit: Int): QueueResponse =
        get(queueUrl(connection.baseUrl, limit), QueueDecoder::decode)

    override suspend fun dispatch(action: String, project: String, flags: Map<String, String>) {
        val response = post(dispatchUrl(connection.baseUrl), dispatchRequestJson(action, project, flags))
        val decoded = try {
            lenientApiJson.decodeFromString(WireDispatchResponse.serializer(), response)
        } catch (_: Exception) {
            throw ApiException("Unexpected response from the server.")
        }
        if (!decoded.ok) {
            throw ApiException(decoded.error?.takeIf { it.isNotBlank() } ?: "Dispatch failed.")
        }
    }

    private suspend fun <T> get(address: String, decode: (String) -> T): T = withContext(Dispatchers.IO) {
        val connectionAttempt = (URL(address).openConnection() as HttpURLConnection)
        try {
            connectionAttempt.requestMethod = "GET"
            connectionAttempt.connectTimeout = TIMEOUT_MS
            connectionAttempt.readTimeout = TIMEOUT_MS
            connectionAttempt.setRequestProperty("Authorization", "Bearer ${connection.token}")
            val code = connectionAttempt.responseCode
            if (code != HttpURLConnection.HTTP_OK) throw apiExceptionFor(connectionAttempt, code)
            val body = connectionAttempt.inputStream.bufferedReader().use { it.readText() }
            decode(body)
        } finally {
            connectionAttempt.disconnect()
        }
    }

    private suspend fun post(address: String, body: String): String = withContext(Dispatchers.IO) {
        val connectionAttempt = (URL(address).openConnection() as HttpURLConnection)
        try {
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
            if (code != HttpURLConnection.HTTP_OK) throw apiExceptionFor(connectionAttempt, code)
            connectionAttempt.inputStream.bufferedReader().use { it.readText() }
        } finally {
            connectionAttempt.disconnect()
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
    }
}
