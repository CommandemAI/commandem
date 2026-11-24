package app.commandem.android.data

import app.commandem.android.model.PairResult
import java.net.HttpURLConnection
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject

/**
 * Exchanges a one-time pairing code (from a scanned QR, via [PairingPayload],
 * or typed in manually) for a per-device revocable token: `POST {baseUrl}/
 * api/pair {code, name}`. A STANDALONE function, not a [CommandemApi]
 * method, because pairing happens BEFORE this device has a token -- there
 * is no [Connection] to build a [CommandemApi] from yet (mirrors
 * ios/Sources/CommandemAPI+Chat.swift's `pair(url:code:name:)`, which is
 * likewise a bare method on the API client rather than something requiring
 * an authenticated session).
 *
 * `/api/pair` is unauthenticated BY DESIGN on the server (the one-time
 * code IS the credential; cmd/commandem/web.go's routing dispatches it
 * before the bearer-auth gate) -- this call sends no Authorization header.
 *
 * [pin] is the certificate pin from the pairing payload (`sha256/<base64>`),
 * or null for an older pairing that carried none. The connection goes
 * through the transport gate (Transport.kt), so the code is never sent to a
 * plain http address outside Tailscale or to a server that fails the pin.
 */
suspend fun pairDevice(baseUrl: String, code: String, name: String, pin: String? = null): PairResult = withContext(Dispatchers.IO) {
    withCommandemConnection(pairUrl(baseUrl), pin) { connectionAttempt ->
        connectionAttempt.requestMethod = "POST"
        connectionAttempt.doOutput = true
        connectionAttempt.connectTimeout = PAIR_TIMEOUT_MS
        connectionAttempt.readTimeout = PAIR_TIMEOUT_MS
        connectionAttempt.setRequestProperty("Content-Type", "application/json")
        val body = buildJsonObject {
            put("code", JsonPrimitive(code))
            put("name", JsonPrimitive(name))
        }
        connectionAttempt.outputStream.use { it.write(body.toString().toByteArray(Charsets.UTF_8)) }
        val responseCode = connectionAttempt.responseCode
        if (responseCode != HttpURLConnection.HTTP_OK) {
            val serverMessage = connectionAttempt.readPairErrorMessage()
            val message = when (responseCode) {
                HttpURLConnection.HTTP_FORBIDDEN -> serverMessage ?: "Pairing failed. Create a new code on your Mac and try again."
                HttpURLConnection.HTTP_BAD_REQUEST -> serverMessage ?: "That pairing code isn't valid."
                else -> serverMessage ?: "Request failed ($responseCode)."
            }
            throw ApiException(message, responseCode)
        }
        val responseBody = connectionAttempt.inputStream.bufferedReader().use { it.readText() }
        try {
            PairResponseDecoder.decode(responseBody)
        } catch (_: Exception) {
            throw ApiException("Unexpected response from the server.")
        }
    }
}

/**
 * Mirrors [HttpCommandemApi]'s private readErrorMessage for the one call
 * site outside that class: every /api/pair rejection body is
 * `{"error":"..."}` (cmd/commandem/web_chat.go's handlePair), the same
 * shape [WireDispatchResponse] already decodes.
 */
private fun HttpURLConnection.readPairErrorMessage(): String? {
    val stream = errorStream ?: return null
    val body = stream.bufferedReader().use { it.readText() }
    return try {
        lenientApiJson.decodeFromString(WireDispatchResponse.serializer(), body).error?.takeIf { it.isNotBlank() }
    } catch (_: Exception) {
        body.takeIf { it.isNotBlank() }
    }
}

private const val PAIR_TIMEOUT_MS = 15_000
