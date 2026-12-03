package app.commandem.android.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.compositionLocalOf
import app.commandem.android.data.ApiException
import java.net.ConnectException
import java.net.NoRouteToHostException
import java.net.SocketTimeoutException
import java.net.UnknownHostException

/**
 * Plain words for a failed read: one block on web, iOS and Android (title,
 * reason, Try again). Kinds, words and labels mirror contract/vocab.json
 * read_failure_*; ReadFailureTest fails if either side drifts.
 */
object ReadFailure {
    enum class Kind(val id: String) {
        OFFLINE("offline"), REFUSED("refused"), TIMEOUT("timeout"),
        UNAUTHORIZED("unauthorized"), SERVER("server"), UNKNOWN("unknown"),
    }

    const val TITLE = "Could not load this"
    const val RETRY = "Try again"

    fun words(kind: Kind): String = when (kind) {
        Kind.OFFLINE -> "Cannot reach Commandem. Check your network connection."
        Kind.REFUSED -> "Commandem refused the connection. Check that it is running."
        Kind.TIMEOUT -> "Commandem took too long to answer."
        Kind.UNAUTHORIZED -> "This device is not signed in. Pair it again."
        Kind.SERVER -> "Commandem hit an error while answering."
        Kind.UNKNOWN -> "Something went wrong."
    }

    fun kind(error: Throwable): Kind {
        if (error is ApiException) {
            val code = error.statusCode ?: return Kind.UNKNOWN
            return when {
                code == 401 -> Kind.UNAUTHORIZED
                code == 408 || code == 504 -> Kind.TIMEOUT
                code >= 500 -> Kind.SERVER
                else -> Kind.UNKNOWN
            }
        }
        return when (error) {
            is UnknownHostException, is NoRouteToHostException -> Kind.OFFLINE
            is ConnectException -> Kind.REFUSED
            is SocketTimeoutException -> Kind.TIMEOUT
            else -> Kind.UNKNOWN
        }
    }

    /**
     * The reason shown to the owner. A message the app itself wrote (an
     * [ApiException] with no mapped kind) is kept because it is specific;
     * every other failure uses the shared plain words, and an exception with
     * no usable message falls back to [fallback].
     */
    fun reason(error: Throwable, fallback: String, pairing: Boolean = false): String {
        val kind = kind(error)
        // A bad pairing code is a 401 too; there the server's own text is the useful one.
        if (pairing && error is ApiException && error.statusCode == 401 && !error.message.isNullOrBlank()) return error.message!!
        if (kind != Kind.UNKNOWN) return words(kind)
        val message = error.message?.takeIf { it.isNotBlank() }
        return if (error is ApiException && message != null) message else fallback
    }
}

/** The retry the nearest screen host offers; null when a screen cannot reload. */
val LocalReadRetry = compositionLocalOf<(() -> Unit)?> { null }

@Composable
fun ProvideReadRetry(onRetry: () -> Unit, content: @Composable () -> Unit) {
    CompositionLocalProvider(LocalReadRetry provides onRetry, content = content)
}

/** Runs a read and returns its outcome; cancellation still propagates. */
internal suspend fun <T> readResult(block: suspend () -> T): Result<T> =
    try {
        Result.success(block())
    } catch (e: kotlinx.coroutines.CancellationException) {
        throw e
    } catch (e: Exception) {
        Result.failure(e)
    }
